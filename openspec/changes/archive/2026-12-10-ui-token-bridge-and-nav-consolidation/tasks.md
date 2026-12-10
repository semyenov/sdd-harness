# Tasks: UI Token Bridge and Navigation Consolidation

- [x] 1. Create OpenSpec change files in `openspec/changes/ui-token-bridge-and-nav-consolidation/`.
- [x] 2. Add `templUI` semantic token bridge to `@theme` in `internal/api/ui/input.css` and rebuild `internal/api/templates/styles.css`.
- [x] 3. Remove duplicate Inbox/Agents pills and manual Refresh button from `ContentHeader` in `internal/api/views/nav.templ` and regenerate `internal/api/views/nav_templ.go`.
- [x] 4. Switch `softRefreshList` to `morph:outerHTML` and fix `syncNavCountersFromHTML` in `internal/api/templates/ui/30_sse_refresh.js` to update visible sidebar badge text.
- [x] 5. Update and add tests in `internal/api/` and verify with `go vet ./internal/api/...` and `go test -race ./internal/api/...`.
