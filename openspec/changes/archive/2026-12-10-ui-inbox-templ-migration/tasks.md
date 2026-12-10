# Tasks: UI Inbox Templ Migration

- [x] Create OpenSpec change `ui-inbox-templ-migration` with delta spec for `web-ui-and-design-system`.
- [x] Implement `internal/api/views/inbox.templ` using `BaseLayout`, `views/ui/card`, `views/ui/badge`, and `views/ui/button`.
- [x] Run `go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate -path internal/api/views` to generate `internal/api/views/inbox_templ.go`.
- [x] Switch `handleGetInboxHTML` in `internal/api/inbox_page.go` to render `views.InboxPage`.
- [x] Verify with `go vet ./internal/api/...` and `go test -race ./internal/api/...`.
