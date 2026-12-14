# htmx 2 → 4 Upgrade (2026-12-14)

## 1. Context

The dashboard bundled htmx 2.0.9 plus the htmx 2 SSE extension. htmx 4 is a
ground-up rewrite: events are renamed and now carry a single request context
(`ctx`), attribute inheritance is explicit, all non-204/304 responses swap by
default, and browser history is restored by re-fetching the URL instead of
replaying a localStorage snapshot. This change moves the frontend to htmx
4.0.2 (the latest 4.x patch; the shipped `htmx-upgrade-from-htmx2` guide was
used as the worklist and `npx htmx.org@4.0.2 upgrade-check` as the checker).

## 2. Vendored asset and SSE extension

- `front/static/htmx.4.0.2.min.js` replaces `htmx.2.0.9.min.js` (pinned from
  the `htmx.org@4.0.2` npm package, served locally like the old file).
- `htmx.2.0.9.sse.js` was removed, not ported. No template ever used
  `hx-ext="sse"` or `sse-*` attributes; logs (`/my/logs`) and the dev reload
  channel use native `EventSource`, so htmx 4's rewritten SSE extension is not
  needed.

## 3. Attribute migration

- Inheritance is now explicit:
  - `body`: `hx-boost="true"` → `hx-boost:inherited="true"` and
    `hx-indicator="#in-spinner"` → `hx-indicator:inherited="#in-spinner"`.
  - `nav.nav-links`: `hx-target="#content"` → `hx-target:inherited="#content"`.
  - These were the only attributes descendants relied on; `hx-swap`,
    `hx-include`, `hx-confirm` and `hx-headers` are always declared on the
    requesting element itself and need no change.
- `front/create.html`: `hx-disabled-elt="#create-submit-btn"` →
  `hx-disable="#create-submit-btn"` (htmx 4's "disable during request").
  No htmx 2 `hx-disable` (stop processing) existed, so no `hx-ignore` rename
  was needed.
- `hx-get`/`hx-post`/`hx-put`/`hx-delete`, `hx-push-url`, `hx-trigger`,
  `hx-include="this"`, `hx-swap="none"` and `hx-on:click` remain valid.
  The namespace filter form still submits its own input for `hx-get` (the
  changed GET/DELETE form-data rule in htmx 4 applies to enclosing forms, not
  to the form element itself), and `/my/logout`'s `hx-delete` sends no form
  data.

## 4. Event API: `afterRequest` → `after:request`

`front/layout.html`'s global `htmx:afterRequest` listener now listens for
`htmx:after:request` and reads `evt.detail.ctx`:

| htmx 2 | htmx 4 |
| --- | --- |
| `detail.pathInfo.requestPath` | `ctx.request.action` |
| `detail.requestConfig.verb` (`'post'`) | `ctx.request.method` (`'POST'`) |
| `detail.successful` | `ctx.response.status < 400` |
| `detail.xhr.responseText` | `ctx.text` |
| `detail.target` | `ctx.target` |
| `detail.elt` | `ctx.sourceElement` |

`front/index.html`'s inline CDN handler moved from
`hx-on::after-request` with `event.detail.successful` / `xhr.responseText` to
`hx-on::after:request` with `event.detail.ctx.response.status` / `ctx.text`.

`htmx:after:request` fires before the swap and after the response text is
read, which is fine here: the create success toast does not inspect swapped
DOM, and the scale/image/env handlers use `hx-swap="none"`.

## 5. Config: error-response swapping and timeout

htmx 4 swaps every response except 204/304 by default, but this app returns
JSON error envelopes with 4xx/5xx (e.g. the `409` duplicate-deployment create
and `400` invalid scale). `front/layout.html` now declares:

```html
<meta name="htmx-config" content='{"noSwap":[204,304,"4xx","5xx"],"defaultTimeout":0}' />
```

`noSwap` restores htmx 2's no-swap-on-error behavior; `defaultTimeout: 0`
keeps htmx 2's no-timeout default instead of htmx 4's 60 s.

## 6. History restore re-fetches

htmx 4 no longer saves an HTML snapshot in localStorage. On `popstate` it
re-fetches the URL with `HX-History-Restore-Request: true` (and, for
`htmx.ajax`, without `HX-Request`) and swaps `body`. Handlers that previously
returned a fragment whenever `HX-Request` was present therefore returned a
fragment for history restores too, which would have replaced the page with a
partial.

`cmd/api/my_handlers.go` adds `isFullPageRequest` (`HX-Request` absent **or**
`HX-History-Restore-Request: true`) and uses it in `profile`,
`renderTableView` and `createForm`. A test covers the full-page response for a
history-restore request.

## 7. Script re-execution after swaps

`front/table.html` defines `activeLogStreams` as a top-level `const`. htmx
re-executes swapped `<script>` blocks, so every table navigation threw
`Identifier 'activeLogStreams' has already been declared` and left the log
viewer dead. It is now `var activeLogStreams = window.activeLogStreams || …`,
a single map shared across executions.

The layout's htmx hook block and the development `EventSource` are guarded
with `window.setImgHtmxHooksInstalled` / `window.setImgDevReloadStarted` so a
body swap (history restore uses htmx's `outerSync`, which keeps the same
`body` node) or script re-execution does not stack duplicate listeners or open
a second reload stream.

## 8. Files changed

| File | Change |
| --- | --- |
| `front/static/htmx.4.0.2.min.js` | added; pinned htmx 4.0.2 dist |
| `front/static/htmx.2.0.9.min.js` | removed |
| `front/static/htmx.2.0.9.sse.js` | removed, not replaced (unused) |
| `front/layout.html` | asset, `htmx-config`, `:inherited` modifiers, `after:request`/`ctx`, script guards |
| `front/create.html` | `hx-disabled-elt` → `hx-disable` |
| `front/index.html` | inline CDN handler → `hx-on::after:request` + `ctx` |
| `front/table.html` | `activeLogStreams` shared across script re-executions |
| `front/test.html` | removed; unreferenced htmx 1.9.5 scratch page |
| `cmd/api/my_handlers.go` | `isFullPageRequest` for `HX-History-Restore-Request` |
| `cmd/api/my_handlers_test.go` | history-restore full-page tests |
| `README.md` | project documentation added |
| `CHANGELOG.md` | changelog introduced with this change |

The repository previously had no `CHANGELOG.md`; this change introduces one
and records the upgrade there.

## 9. Verification

- `npx --yes htmx.org@4.0.2 upgrade-check -- ./front` — the single remaining
  hit (`create.html: hx-disable → hx-ignore`) is a false positive: the
  checker assumes an htmx 2 `hx-disable`, but this attribute is the migrated
  `hx-disabled-elt` and htmx 4 source (`#disableElements`) confirms
  `hx-disable` is "disable during request".
- `go vet ./...` and `go test ./...` — 46 tests in 8 packages pass.
- Headless Chromium (Playwright 1.66 / Chromium 160) against the real
  microk8s cluster, `-env development`:
  - `window.htmx.version` is `4.0.2`; config loads `noSwap` and
    `defaultTimeout: 0`.
  - boosted nav swaps `#content` only; header/footer survive; browser
    back re-fetches the full page and the `after:request` hook still toasts
    after the body swap.
  - namespace presets and the filter form push URLs and render the right
    scope; history back restores the previous scope.
  - create: submit button disabled and spinner active during the request;
    duplicate create returns `409` and the page is **not** replaced (still on
    the form, no JSON in `#content`) with the error toast; successful create
    pushes `/my/deploys?ns=…`, renders the table, and toasts.
  - scale, image update and env update toast/flash; env and image values
    verified through `kubectl`; records removed afterwards.
  - log row populates the pod `<select>` via `hx-get` and streams
    `EventSource` lines (27 lines, `Live`), Close stops the stream; no
    `activeLogStreams` redeclaration error.
  - inline `hx-on:click` (`toggleCurlDetails`) and the CDN handler (success
    and 403 paths, with the external purge intercepted) still work.

Residual (not verified): WebGPU is unavailable in headless Chromium, but
nothing here uses it; browser automation ran as the development user, so the
logged-out OAuth link (`hx-boost="false"`) was checked in source only.

## 10. Reported, not changed

- Chrome 160 rejects the `pattern="[a-z0-9]([-a-z0-9]*[a-z0-9])?"` attributes
  in `create.html` (`v`-flag regex: `-` in a character class must be escaped),
  so those client-side checks are ignored. Pre-existing and unrelated to
  htmx; the server still validates names.
