# Ready Replicas Cell (2026-12-15)

## 1. Context

The workload table showed a single editable **Replicas** number (the desired
count), which did not match how operators read `kubectl get deploy/sts`. That
output reports readiness as a fraction, `ready/desired`, such as `1/1` or
`0/1`. The table now uses the same **READY** column, with the available
quantity on the left and the editable desired count on the right.

## 2. Backend / view model

- `front/table.tpl.go`:
  - `Resource` gains `ReadyReplicas int`.
  - `newDeployResource` reads `d.Status.ReadyReplicas`.
  - `newStsResource` reads `s.Status.ReadyReplicas`.
  - This matches kubectl's READY numerator for Deployments and StatefulSets.
  - The desired count still comes from `spec.replicas` (`Resource.Replicas`).

## 3. Frontend

- `front/table.html`:
  - Column header **Replicas** renamed to **Ready**.
  - The `.cell-replicas` cell now contains a `.replicas-group` with a
    non-editable `.replicas-ready` span, a `/` separator, and the existing
    `replicas-input` number input. Only the right-hand desired count is an
    input, so it is the only part the user can change.
  - The hidden `ns`/`kind`/`name` fields and `hx-put="/my/scale"` attributes
    are unchanged; the scale request still submits `replicas` plus identity.
  - Added `aria-label="Desired replicas"` and updated the input title.
- `front/static/page.css`:
  - `.replicas-group` renders the ready count, slash, and input as one compact
    bordered group with a focus ring on `:focus-within`.
  - `.replicas-ready` and `.replicas-sep` style the read-only numerator and
    separator; `.replicas-input` is narrower and borderless inside the group.
  - Existing `.flash-success` / `.flash-error` feedback still targets the
    input.

## 4. Behaviour notes

- The ready count is rendered from workload status when the table is loaded.
  Scaling updates the desired input immediately (and rolls it back on error),
  but the left-hand ready count refreshes on the next table load rather than
  live; it reflects the cluster's current readiness, not the requested count.
- Scaling to `0` remains allowed, matching the existing scale endpoint.

## 5. Files changed

| File | Change |
| --- | --- |
| `front/table.tpl.go` | add `ReadyReplicas` and populate from deployment/statefulset status |
| `front/table.html` | READY header and read-only ready count + editable desired input group |
| `front/static/page.css` | grouped READY cell styling |
| `front/table_test.go` | assert READY markup and status.readyReplicas mapping |
| `README.md` | describe scaling from the READY cell |
| `CHANGELOG.md` | record the change |

## 6. Verification

- `gofmt -w front/table.tpl.go front/table_test.go`
- `go test ./...` — all packages pass, including `TestTableViewRender` and
  `TestTableResourcesUseReadyReplicas`.
- `go vet ./...` — clean.
- Playwright headless Chromium at 1440 px against a rendered sample table:
  header reads **READY**; rows render `1/1`, `1/3`, and `0/1`; the ready span
  is not an input and only the desired input is editable.
