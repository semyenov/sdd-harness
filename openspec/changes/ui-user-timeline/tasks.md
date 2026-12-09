# Tasks: ui-user-timeline

## Phase 1: Implementation

- [x] **1.1 Add navigation entry and route for /timeline**
  - Add "Таймлайн" (`/timeline`) with `icon.Activity` and shortcut `g l` to `internal/api/views/nav.templ`, `internal/api/views/icons.templ`, and `internal/api/templates/ui_enhance.js`.
  - Register `GET /timeline` in `internal/api/inbox_page.go`.
- [x] **1.2 Implement /timeline SSR handler and Templ view**
  - Implement `internal/api/timeline_page.go` with auth + ACL checks, time grouping (`Сейчас`, `Последний час`, `Сегодня`, `Вчера`, `Ранее`), 5-color node tones (`ok`, `warn`, `accent`, `danger`, `neutral`), `Важное | Всё` filter, consecutive system event collapsing, and canonical 1-click links.
  - Implement `internal/api/views/timeline.templ` and regenerate `templ` and `tailwindcss` assets.
- [x] **1.3 Add automated tests and verify**
  - Add `internal/api/timeline_page_test.go` covering SSR 200, auth isolation, time grouping, `important` vs `all` filtering and collapsing, canonical links, strict CSP (no inline `style=` or `http://`), and navigation link.
  - Run `go vet ./...`, `go test -race ./internal/api/...`, `ctx agent spec validate`, and `ctx agent arch check`.
