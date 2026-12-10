# Proposal: API Inbox Service Extraction and Legacy html/template Removal

## Why

1. `internal/api/inbox_page.go` still contains the last remaining `html/template` execution (`inboxPreviewTmpl`) in the SSR Web UI, while all other pages have already migrated to `templ`.
2. `internal/api/task_mail_inbox.go` contains a 654-line monolithic `buildUnifiedInbox` function that mixes HTTP-layer code with domain aggregation (tasks, action pages, proposals, mail messages, agent leases, and gate filtering), while `internal/service/` currently holds only `proposal_service.go`.

## What Changes

1. **Migrate `inboxPreviewTmpl` to `templ` (`internal/api/views/inbox.templ`)**:
   - Add a `templ` component `InboxPreview(props InboxPreviewProps)` that renders the exact same DOM structure, data attributes (`data-preview-content`, `data-preview-type`, `data-preview-id`, `data-triage-action`), HTMX attributes, and CSRF/SHA-256 hidden inputs as `inboxPreviewTmpl`.
   - Remove `inboxPreviewTmpl` and `html/template` template parsing from `internal/api/inbox_page.go`.
2. **Decompose `buildUnifiedInbox` into `internal/service/`**:
   - Introduce `internal/service/inbox_service.go` (with a narrow `InboxStore` interface subset of `store.Repository`) and split the 654-line aggregation into focused, testable stages (viewer/context resolution, task/workflow loading, item collectors for pages/proposals/mail, filtering/sorting).
   - Keep `internal/api/task_mail_inbox.go` as a thin adapter delegating to `internal/service` with zero HTTP/OpenAPI contract changes.

## Boundaries & Constraints

- **Always:**
  - Preserve 100% HTTP API, HTMX, and DOM attribute compatibility (`data-preview-content`, `data-triage-action`, `#inbox-region`, CSRF/SHA-256 hidden fields).
  - Keep pure Go 1.26+ stack (`templ`, no JS/Node/Python runtimes).
  - Pass `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`.
- **Ask First:**
  - Any change to `api/openapi.json`, HTTP status codes, or `store.Repository` method signatures.
- **Never:**
  - Weaken, skip, or delete existing inbox/UI tests.
  - Introduce new `html/template` `template.Must` / `template.New` calls in `internal/api/`.

## Non-Goals

- Removing `MemoryStore` (tracked separately in `store-memorystore-pg17-migration` Wave 2).
- Refactoring `thread_page_view.go`, `action_pages_respond.go`, or `ui_search.go` (tracked in subsequent Wave 2 changes).
