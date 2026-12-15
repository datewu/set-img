# set-img

`set-img` is a small Kubernetes dashboard and HTTP API for managing container
images. It lists the Deployments and StatefulSets owned by the signed-in user,
lets you update an image or its environment variables in place, scale the
workload, create new workloads, and stream pod logs — all from one page, with a
token-authenticated endpoint for CI/CD.

The frontend is server-rendered Go `html/template` with [htmx 4.0.2](https://htmx.org)
loaded from jsDelivr by default and bundled in `front/static/` as a fallback, so
the UI works without a Node.js build step. Plus Jakarta Sans also loads from
Google Fonts by default with a self-hosted woff2 fallback when Google is
unreachable.

## Features

- Browse Deployments and StatefulSets across one namespace, several
  comma-separated namespaces, or all namespaces.
- Update a container image or its environment variables in place.
- Scale a Deployment or StatefulSet from the READY cell's desired-replicas
  field (shown as `ready/desired`, matching `kubectl get deploy/sts`).
- Create a Deployment or StatefulSet with optional Service, Ingress, PVCs,
  resource limits and environment variables.
- Stream live pod logs (native `EventSource` / SSE) with a pod selector.
- Trigger a CDN origin refresh from the landing page, or through the API after
  an image update (`?site=`) (optional `R23_URL` integration).
- GitHub OAuth login for the dashboard and GitHub-token authentication for the
  CI API.
- Hot reload of templates and the browser in development.

## How ownership works

The dashboard never shows every workload in the cluster. Resources are matched
by labels:

| Label | Used for |
| --- | --- |
| `image-user=<github login>` | Deployments/StatefulSets visible in the UI; scale, image and env updates also require it |
| `ingress-user=<github login>` | Ingresses offered in the CDN refresh selector; added by the create form only when **Managed CDN** is checked |

Workloads created from the dashboard are labelled automatically. Workloads
created elsewhere must carry `image-user=<login>` to appear. Namespaces are
addressed with `?ns=wu`, `?ns=wu,db`, or `?ns=all`; the default is `wu`.

## Requirements

- Go **1.27.5** (the version in `go.mod` and the Dockerfile).
- A kubeconfig with access to the target cluster. The service account used in
  `deploy/deployment.yaml` needs read/write on pods, services, PVCs,
  namespaces, Deployments, StatefulSets and Ingresses.
- A GitHub OAuth app for production login (`GITHUB-APP-CID`,
  `GITHUB-APP-SECRET`).
- Optional: `R23_URL`, the base URL of the CDN origin-refresh service.

## Run locally

```bash
make run/main
# or, explicitly:
go run ./cmd -port 8080 -env development
```

Development mode is deliberately convenient:

- the authenticated user is fixed to `datewu` and GitHub OAuth is bypassed;
- the kubeconfig is always read from `~/.kube/config` (the `-kubeconfig` flag
  is ignored);
- writing any file under `front/` or `front/static/` reloads the templates and
  tells connected browsers to reload.

Open <http://localhost:8080>.

### Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-port` | `8080` | HTTP listen port |
| `-env` | `development` | `development`, `staging` or `production`; only `development` bypasses auth and enables hot reload |
| `-kubeconfig` | `in-cluster` | Kubeconfig path for non-development runs, or `in-cluster` to use the pod's service account |

### Environment variables

| Variable | Required | Description |
| --- | --- | --- |
| `GITHUB-APP-CID` | production | GitHub OAuth app client ID |
| `GITHUB-APP-SECRET` | production | GitHub OAuth app client secret |
| `R23_URL` | optional | Base URL of the CDN service; `POST {R23_URL}/auto-origin` is called after CDN refreshes |

## Pages

| Path | Purpose |
| --- | --- |
| `/` | Landing page: API curl example and the CDN refresh form |
| `/my/deploys?ns=…` | Deployments table |
| `/my/sts?ns=…` | StatefulSets table |
| `/my/create?kind=deploy\|sts&ns=…` | Create a workload |
| `/my/profile` | Signed-in user and logout |
| `/my/logs?ns=…&kind=…&name=…&container=…&pod=…` | SSE pod-log stream used by the log viewer |
| `/version` | Build version (JSON, or an HTML fragment for htmx) |

## HTTP API

The API is intended for CI. It is mounted under `/api/v1`:

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/auth/list/:ns/:kind` | List workloads (`kind` = `deploy` or `sts`) |
| `GET` | `/api/v1/auth/get/:ns/:kind/:name` | Get one workload's containers, images and env |
| `POST` | `/api/v1/auth/setimg` | Update one container image |

Authentication requires the GitHub login in `?user=<login>` plus a GitHub
token, supplied as the raw `Authorization` header (no `Bearer` prefix),
`?token=`, or a `token` cookie. In development mode authentication is bypassed.

Example — the same call the release workflow makes after pushing a new image:

```bash
curl "https://set-img.example.com/api/v1/auth/setimg?user=datewu" \
  -X POST \
  -H "Authorization: $GITHUB_TOKEN" \
  --data-binary '{
    "namespace": "wu",
    "kind": "deploy",
    "name": "my-app",
    "container_name": "app",
    "img": "ghcr.io/datewu/my-app:v1.2.3"
  }'
```

The JSON body accepts `namespace`, `kind` (`deploy`/`sts`), `name`,
`container_name`, `img`, plus optional `env` (`[{"name": "...", "value": "..."}]`)
and `update_env`. Add `?site=app.example.com` to refresh that site's CDN origin
30 seconds after a successful update. Responses are JSON envelopes; failures use
4xx/5xx with an `error` field.

## Build and test

```bash
go test ./...          # unit and handler tests
make run/test          # go test -race -count=1 ./...
make audit             # tidy, verify, fmt, vet, race tests
go build ./cmd         # build the binary
```

`make run/main` runs the app; `make build/main` builds `./bin/cmd` and the
Linux/amd64 binary with linker-injected version metadata.

## Deploy

The checked-in manifests create a service account, cluster role, Deployment,
Service and Ingress:

```bash
docker build -f deploy/Dockerfile -t ghcr.io/datewu/set-img:dev .
kubectl apply -f deploy/deployment.yaml
```

Before applying, set `GITHUB-APP-CID` and `GITHUB-APP-SECRET` in
`deploy/deployment.yaml` (and `R23_URL` if CDN refreshes are wanted) and adjust
the namespace, host and image tag. The Dockerfile copies `front/` into the
image, so templates and `front/static/` (including the htmx and font fallback
assets) ship with the binary.

Tagging a release (`v*.*.*`) triggers `.github/workflows/docker.yml`, which
builds and pushes the image to GHCR and then POSTs the new tag to the app's
`SET_IMG_URL` API to roll the deployment's image.

## Project layout

| Path | Contents |
| --- | --- |
| `cmd/` | `main.go`, flags and Kubernetes client setup |
| `cmd/api/` | Routes, handlers, middleware, SSE log and reload handlers |
| `internal/k8s/` | Kubernetes clients: list/get, image/env updates, scaling, create, logs, ingresses |
| `internal/auth/` | GitHub token validation |
| `front/` | `html/template` views, static CSS/SVG, bundled htmx and font fallback assets |
| `deploy/` | Dockerfiles and Kubernetes manifests |
| `documents/` | Feature, refinement and issue records |

## Contributing

Changes are documented under `documents/` (`features/`, `refinements/`,
`issues/`) with a `CHANGELOG.md` entry. See
[documents/refinements/2026-12-14-htmx4-upgrade.md](documents/refinements/2026-12-14-htmx4-upgrade.md)
for the most recent frontend migration.

## License

[MIT](LICENSE) © 2021 taohua
