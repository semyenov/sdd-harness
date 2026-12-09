# Tasks: ui-error-pages

## Phase 1: Implementation

- [x] **1.1 Add templ ErrorPage component and regenerate templ/CSS assets**
  - Create `internal/api/views/error_page.templ` with `BaseLayout`, light/dark theme support, optional `topNavShell`, Russian status titles/descriptions, and `/inbox` + `/tasks` links.
  - Run `templ generate` and rebuild Tailwind CSS if needed.
- [x] **1.2 Implement renderErrorPage helper and router NotFound/MethodNotAllowed handlers**
  - Create `internal/api/error_pages.go` with `wantsJSONResponse` and `renderErrorPage`.
  - Wire `r.NotFound` and `r.MethodNotAllowed` in `internal/api/server.go`.
- [x] **1.3 Update HTML SSR handlers to use renderErrorPage**
  - Replace plain-text `http.NotFound` and `http.Error` calls in browser SSR handlers with `renderErrorPage`.
- [x] **1.4 Add automated tests and verify**
  - Add `internal/api/error_pages_test.go` covering 404, 403, 405, 500 HTML pages, JSON preservation on `/api/...` and `Accept: application/json`, strict CSP (no inline `style=`, no `http://`), and verify `TestLegacyShortRoutesReturn404`.
  - Run `go vet ./...`, `go test -race ./...`, `ctx agent spec validate`, and `ctx agent arch check`.
