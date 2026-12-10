# Design: API Inbox Service Extraction and Legacy html/template Removal

## Architecture

- **Web UI SSR (`internal/api/views/inbox.templ` + `internal/api/inbox_page.go`)**:
  - Replace `var inboxPreviewTmpl = template.Must(...)` with `views.InboxPreview(props views.InboxPreviewProps)`.
  - `views.InboxPreview` renders sanitized `BodyHTML` via `@templ.Raw(props.BodyHTML)` (matching existing `templ` pages that render goldmark-sanitized HTML).
  - `internal/api/inbox_page.go` maps its preview struct to `views.InboxPreviewProps` and renders directly via `views.InboxPreview(props).Render(ctx, &buf)`.
- **Service Layer (`internal/service/inbox_service.go`)**:
  - Define a narrow `InboxStore` interface containing only the `store.Repository` methods needed for inbox assembly, so `internal/service` does not depend on the 91-method `store.Repository` god-interface.
  - Decompose `buildUnifiedInbox` into clear stages:
    1. `resolveViewerContext` (actor/agent subscriptions and active leases)
    2. `loadTasksAndWorkflows` (batch task & workflow loading without N+1)
    3. `collectTaskItems` / `collectActionPageItems` / `collectProposalItems` / `collectMailItems`
    4. `filterAndSortInboxItems` (scope, gate priority, search query, limit)
  - `internal/api/task_mail_inbox.go` delegates `buildUnifiedInbox` to `service.NewInboxService(repo).BuildUnifiedInbox(...)`.
- **C3 Boundaries**:
  - `internal/api` -> `internal/service`, `internal/api/views` (already permitted in `openspec/architecture.yaml`).
  - `internal/service` -> `internal/contracts`, `internal/store` (already permitted).

## Code Map

- `internal/api/views/inbox.templ` (and generated `inbox_templ.go`): add `InboxPreviewProps`, `InboxPreviewOption`, `InboxPreviewMessage`, and `InboxPreview` templ component.
- `internal/api/inbox_page.go`: remove `inboxPreviewTmpl` and call `views.InboxPreview`.
- `internal/service/inbox_service.go`: narrow `InboxStore` interface and modular `InboxService.BuildUnifiedInbox`.
- `internal/service/inbox_service_test.go`: unit tests for decomposed stages and filtering/sorting behavior.
- `internal/api/task_mail_inbox.go`: thin wrapper delegating to `internal/service.InboxService`.

## Verification Strategy

- Run `templ generate` to regenerate `internal/api/views/inbox_templ.go`.
- Run `go test -race ./internal/service/... ./internal/api/...`.
- Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
- Run `ctx agent arch check --dir .` to verify C3 boundaries remain clean (0 violations).
- Verify `grep -rn "template.New\|template.Must" internal/api/ --include='*.go'` returns 0 matches.

## Spec Change Log

## Review Triage Log
