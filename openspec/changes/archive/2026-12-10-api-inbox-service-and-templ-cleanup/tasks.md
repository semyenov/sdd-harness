# Tasks: API Inbox Service Extraction and Legacy html/template Removal

- [x] 1. Add `InboxPreview` templ component and view structs to `internal/api/views/inbox.templ` and run `templ generate`.
- [x] 2. Replace `inboxPreviewTmpl` in `internal/api/inbox_page.go` with `views.InboxPreview` and verify zero `template.New`/`template.Must` calls remain in `internal/api/`.
- [x] 3. Add `internal/service/inbox_service.go` with a narrow `InboxStore` interface and decomposed `InboxService.BuildUnifiedInbox` stages.
- [x] 4. Delegate `buildUnifiedInbox` in `internal/api/task_mail_inbox.go` to `internal/service.InboxService` while preserving all existing API behavior.
- [x] 5. Add unit tests in `internal/service/inbox_service_test.go` covering viewer resolution, gate filtering, and empty/inactive actor handling.
- [x] 6. Run full verification: `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`.
