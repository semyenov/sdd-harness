# Design: ui-error-pages

## Architecture

1. **Template (`internal/api/views/error_page.templ`)**:
   - `ErrorPage(data ErrorPageData)` renders through `BaseLayout`, inheriting `themeBootScript`, compiled `styles.css`, and optional `TopNav` + `UIFooter` when `data.Shell != nil`.
   - When `data.Shell == nil` (unauthenticated or 5xx), renders a standalone centered card matching `LoginPage` styling with the `CTX` brand mark.
   - Displays the numeric HTTP status code, Russian title and brief explanation, optional sanitized request path, and navigation links to `/inbox` («Во входящие») and `/tasks` («К задачам»).
   - Uses only Tailwind CSS utility classes (no inline `style="..."`, no `http://` links).

2. **Content Negotiation & Renderer (`internal/api/error_pages.go`)**:
   - `wantsJSONResponse(req *http.Request) bool` returns `true` for `/api/`, `/mcp`, `/schemas/`, `/openapi`, `/docs` paths, or when `Accept` contains `application/json` / `application/problem+json` without `text/html`.
   - `renderErrorPage(w, req, deps, status, customMessage)`:
     - Writes `application/problem+json` with `status`, `title`, `detail` when `wantsJSONResponse(req)` is `true`.
     - Otherwise resolves optional `views.NavShell` only for `status < 500` when an active cookie session exists, and renders `views.ErrorPage` via `renderTempl` (which sets `Content-Security-Policy`, `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, `Cache-Control: no-store`).

3. **Router & SSR Handler Integration**:
   - `NewRouter` registers `r.NotFound` and `r.MethodNotAllowed` using `renderErrorPage`.
   - HTML SSR handlers replace plain-text `http.NotFound` / `http.Error` calls with `renderErrorPage`.

## Code Map

- `internal/api/views/error_page.templ` (+ generated `error_page_templ.go`) -- templ error page component and `ErrorPageData` struct.
- `internal/api/error_pages.go` -- `wantsJSONResponse`, `renderErrorPage`, status metadata mapping.
- `internal/api/server.go` -- `r.NotFound` and `r.MethodNotAllowed` registration.
- `internal/api/{thread_page,decision_actions,specs_page,action_pages_ssr,review_page,tasks_page,inbox_page,team_page,events_page,architecture_page,agents_page}.go` -- use `renderErrorPage` for HTML error responses.
- `internal/api/error_pages_test.go` -- automated tests for 404/403/405/500 HTML pages, JSON preservation on `/api/...`, CSP/no-inline-style/no-http checks.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- Automated unit and integration tests in `internal/api/error_pages_test.go` covering every OpenSpec scenario.
- `go vet ./...`, `go test -race ./...`, `ctx agent spec validate`, `ctx agent arch check`.
