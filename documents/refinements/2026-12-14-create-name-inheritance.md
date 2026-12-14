# Create Form: Advanced Options Inherit the Workload Name (2026-12-14)

## 1. Context

The create form's advanced options (Service name, Ingress domain, container
name) started empty even though the server falls back to the workload name
for the service and container, and the Ingress domain is required. Users had
to retype the same name two or three times, and an untouched domain blocked
the Ingress subcard with a required-field error.

## 2. Behaviour

Typing in the **Name** field now fills, live:

| Field | Inherited value |
| --- | --- |
| Service name (`svc_name`) | the name |
| Container name (`cname`) | the name |
| Ingress domain (`ingress_domain`) | `<name>.deoops.com` |

Rules:

- Inheritance is a one-way convenience: the fields are real input values, so
  they submit as before and the server-side defaults still apply when a field
  is emptied.
- Editing a field by hand marks it `data-autofill="manual"` and stops further
  inheritance for that field only; the other fields keep following the name.
- Clearing a field back to empty removes the manual mark, so the next name
  change fills it again.
- Enabling Ingress re-applies inheritance, covering the case where the name
  was typed while the domain field was still disabled.
- Fields inside the collapsed advanced panel are filled too; they are only
  disabled (not submitted) while their subcard is off.

## 3. Implementation

`front/create.html`:

- `inheritCreateName(rawName)` derives the three values and writes them
  through `applyCreateAutoFill(id, value)`, which skips fields marked manual.
- The Name input calls it from `oninput`; the three targets call
  `markCreateAutoFillManual(this)` from `oninput`.
- `toggleIngressFields(true)` calls `inheritCreateName` instead of only
  updating the domain placeholder.
- Programmatic value writes do not fire `input`, so inheritance never marks a
  field as manually edited.

## 4. Verification

- Headless Chromium against the local app: typing `my-app` fills Service name
  and container name with `my-app` and the domain with `my-app.deoops.com`;
  editing the container name to `sidecar` survives later renames while the
  service name and domain keep updating; clearing it resumes inheritance;
  a hand-edited domain survives renames; the submitted `FormData` carries
  `svc_name=my-app`, `cname=my-app`, `ingress_domain=my-app.deoops.com`.
  The same behaviour holds on `/my/create?kind=sts`.
- `go vet ./...` and `go test ./...` pass; `front/create_test.go` asserts the
  new `oninput` hook is rendered.

## 5. Files changed

- `front/create.html`
- `front/create_test.go`
