# Dashboard UI Refinement (2026-12-14)

## 1. Context

The components added since `ab91ed1` (create form, table create button,
namespace grouping) worked but did not match the existing dashboard visual
language: the create form was a flat stack of fields, the table used emoji
buttons and always-on image inputs, and the advanced panel was dense. This
pass aligns them with the existing dark theme without changing behavior:
field names, htmx attributes, element ids and routes are untouched.

## 2. Create form

- Split the form into "Workload type", "Basics" and "Environment variables"
  blocks, each with a title and one-line description.
- Workload type is now two radio cards ("Deployment — stateless pods with
  rolling updates", "StatefulSet — stable identity and persistent storage").
- "Advanced options" is a full-width toggle with icon, title, hint and
  chevron; its subcards (Service, Ingress, persistent volumes, container &
  resources) use icon headers and consistent header/body spacing.
- Styled custom checkboxes and select chevrons, disabled-field states, focus
  rings, and placeholder color.
- Env and volume rows are boxed and highlight on focus-within; empty
  containers show a dashed hint. Volume rows use a five-column grid that
  reflows to three columns below 720 px and stacks below 640 px.
- Shortened the "Defaults to workload name" placeholders to "Defaults to
  name" so they are no longer clipped.

## 3. Workload table

- Container names render as chips; Env/Logs actions use inline SVG icons
  instead of emoji.
- Image tag inputs stay quiet (transparent) until the row is hovered or the
  field is focused.
- Widened the image column from 320 px to 420 px so the longest tags
  (`ghcr.io/datewu/narration:align-v0.4.1-align`, 331 px at the current font)
  fit at 1440 px.
- Namespace group header actions (Filter / + New) are quieter and highlight
  on hover; the group header row has a left accent bar.
- The log viewer title no longer uses an emoji.

## 4. Landing page

- The CDN form now has labeled Namespace/Site fields in a centered row and
  stacks full-width below 640 px; the explanatory note uses a shared
  `.api-card-note` style.

## 5. Validation fix

`pattern="[a-z0-9]([-a-z0-9]*[a-z0-9])?"` is invalid under the RegExp `v`
flag that Chrome now uses for `pattern` attributes. Chrome logged a console
error and silently skipped validation, so namespace/name were only checked
server-side. Escaping the hyphen (`[a-z0-9]([a-z0-9\-]*[a-z0-9])?`) makes
the pattern valid again and restores client-side validation.

## 6. Responsive rules

- Below 880 px the nav and container padding condense.
- Below 720 px the logo text/user name hide and volume rows reflow.
- Below 640 px form grids and the workload-type cards stack, env pairs
  become two-row cells, actions go full width, and the table keeps its
  horizontal scroll inside the card.

## Verification

- Playwright/Chromium: create flow (kind toggle, advanced panel, service/
  ingress coupling, env add/visibility/remove, volume add/mode/remove,
  submit), table flow (image update, scale, env update, logs open/close),
  CDN form, and 1440/820/390 px layouts.
- The workload created through the form carried `image-user=datewu` and was
  deleted after the checks.
- `go vet ./...` and `go test ./...` pass.

## Files modified

- `front/create.html`
- `front/index.html`
- `front/table.html`
- `front/static/page.css`
