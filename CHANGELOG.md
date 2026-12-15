# Changelog

All notable changes to this project are documented in this file. Entries use
the date the change landed (`## YYYY-MM-DD`), not a release version.

## 2026-12-14

### Added

- `README.md` covering local development, configuration, the dashboard, the
  CI API and deployment.
- `CHANGELOG.md` (this file).
- History-restore handling: requests carrying
  `HX-History-Restore-Request` now receive the full layout, with tests in
  `cmd/api/my_handlers_test.go`.
- Migration record `documents/refinements/2026-12-14-htmx4-upgrade.md`.
- UI refinement record `documents/refinements/2026-12-14-ui-refinement.md`.
- Create-form name inheritance record
  `documents/refinements/2026-12-14-create-name-inheritance.md`.
- Managed CDN opt-in record
  `documents/refinements/2026-12-14-managed-cdn-label.md`.

### Changed

- Create form: the advanced Service name, Ingress domain and container name
  now inherit the workload Name as it is typed (`<name>.deoops.com` for the
  domain) until each field is edited by hand.
- Create form: Ingresses are no longer labelled `ingress-user` by default.
  The new **Managed CDN** option in the Ingress section (unchecked by
  default) adds the label that lists the domain in the landing page's
  Update CDN selector.
- Refined the dashboard UI so the create form, workload table and CDN form
  match the existing dark theme: sectioned create form with descriptive
  workload-type cards, icon-led advanced options, boxed env/volume rows,
  container chips, icon action buttons and quiet inline image fields.
- Widened the table's image-tag column and shortened field placeholders so
  image references and hints are fully readable.
- Upgraded the frontend from htmx 2.0.9 to htmx 4.0.2, vendored at
  `front/static/htmx.4.0.2.min.js`.
- Migrated `htmx:afterRequest` listeners and inline handlers to
  `htmx:after:request`, reading the request context (`detail.ctx`) instead of
  the removed `xhr`/`successful` detail fields.
- Made htmx attribute inheritance explicit (`hx-boost:inherited`,
  `hx-indicator:inherited`, `hx-target:inherited`).
- Renamed `hx-disabled-elt` to `hx-disable` on the create form.
- Configured `noSwap: [204, 304, "4xx", "5xx"]` and `defaultTimeout: 0` to
  keep htmx 2's error-response and timeout behavior.
- Made the table script tolerant of htmx re-executing swapped `<script>`
  blocks (shared `activeLogStreams` map), and guarded the layout's htmx hook
  and dev reload stream against duplicate registration.

### Fixed

- Landing page: the curl details now expand directly under the Webhook
  Endpoint card and push the Update CDN card down, instead of opening below
  the CDN card.
- Restored the spacing between advanced-option subcard headers and their
  fields on the create form.
- Escaped the hyphen in the DNS-label `pattern` attributes; Chrome's `v`-flag
  regex had rejected them, which disabled client-side namespace/name
  validation.

### Removed

- The unused htmx 2 SSE extension (`front/static/htmx.2.0.9.sse.js`).
- The unreferenced `front/test.html` scratch page.

## 2026-12-15

### Changed

- Workload table: renamed the **Replicas** column to **READY** and rendered
  it like `kubectl get deploy/sts` as `ready/desired` (e.g. `1/1` or `0/1`).
  The ready count comes from `status.readyReplicas` and is read-only; only the
  right-hand desired-replicas input can be edited to scale the workload.
- Refinement record `documents/refinements/2026-12-15-ready-replicas-cell.md`.
- Fonts: Google Fonts remains the default for Plus Jakarta Sans, with a
  bundled `front/static/fonts/plus-jakarta-sans-latin.woff2` served through a
  local `@font-face` fallback when Google Fonts is unreachable.
- htmx 4.0.2 now loads from jsDelivr by default and falls back to the bundled
  `front/static/htmx.4.0.2.min.js` if the CDN script fails to load.
