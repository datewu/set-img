# Managed CDN: Opt-In `ingress-user` Label (2026-12-14)

## 1. Context

Ingresses created from the dashboard always carried
`ingress-user=<current user>`. The landing page lists every ingress with that
label in the **Update CDN** selector, so creating a workload silently added
its domain to a menu the user never asked for — and offered a CDN refresh
for ingresses that are not CDN-managed.

## 2. Behaviour

- Ingresses created from the create form are labelled `app=<name>` only.
- The Ingress section has a new **Managed CDN** checkbox, unchecked by
  default and disabled until **Add Ingress** is enabled.
- When checked, the created Ingress also gets `ingress-user=<current user>`,
  which makes the domain appear in the landing page's Update CDN selector.
- The checkbox carries a hint in the same style as the Domain hint: it names
  the label it adds and the effect it has.
- The Ingress subcard description changed from "public class, letsencrypt
  TLS, ingress-user=…" to "public class, letsencrypt TLS, optional Managed
  CDN label", since the label is no longer automatic.

## 3. Implementation

- `internal/k8s/create.go`: `IngressSpec.ManagedCDN`; `buildIngress` adds
  `ingress-user` only when it is set.
- `cmd/api/my_handlers.go`: `parseCreateWorkloadForm` reads the
  `ingress_managed_cdn` checkbox with the existing `isFormChecked` helper.
- `front/create.html`: checkbox `#ingress-managed-cdn`
  (`name="ingress_managed_cdn"`) inside `#ingress-fields`, plus the updated
  subcard description.
- `front/static/page.css`: `.check-field` / `.check-field-text` /
  `.check-field-title` for an inline checkbox with a title and hint; reuses
  the existing `.advance-checkbox` and `.field-hint` styles.

## 4. Verification

- Headless Chromium: the checkbox is disabled and unchecked on load, enabled
  with the fields when Ingress is added; checking it submits
  `ingress_managed_cdn=true`, unchecking removes it from the form data, and
  turning Ingress off disables it again.
- `internal/k8s/create_test.go`: the existing full-featured test sets
  `ManagedCDN: true` and still asserts `ingress-user=datewu`; a new test
  creates an Ingress without it and asserts the label is absent while
  `app` remains.
- `cmd/api/my_handlers_test.go`: form parsing maps the checkbox into
  `spec.Ingress.ManagedCDN`.
- `go vet ./...` and `go test ./...` pass.

## 5. Files changed

- `internal/k8s/create.go`
- `internal/k8s/create_test.go`
- `cmd/api/my_handlers.go`
- `cmd/api/my_handlers_test.go`
- `front/create.html`
- `front/create_test.go`
- `front/static/page.css`
- `README.md`
- `CHANGELOG.md`
- `documents/features/manual-cdn-update.md`
