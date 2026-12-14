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

### Changed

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

### Removed

- The unused htmx 2 SSE extension (`front/static/htmx.2.0.9.sse.js`).
- The unreferenced `front/test.html` scratch page.
