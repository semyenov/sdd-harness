# Tasks: strict-sse-and-ui-repo-isolation

## 1. ActiveScope, Path Extraction, and Proposal Attribution
- [x] Implement universal `ActiveScope` parsing and matching in `internal/api/repo_scope.go` supporting `<org>/<repo>`, single-segment `<repo>`, and `project:<namespace>` without any hardcoded names.
- [x] Fix `extractRepoFromPath` to preserve two-segment `<org>/<repo>` identifiers and avoid truncating on the first slash after `repos/`.
- [x] Remove fragile substring matching on `ProposalRecord.Title` in `ProposalRepo`; attribute proposals strictly via task-repo links, explicit `repo_name` / `project_id` metadata, and canonical `SpecID` path extraction.
- [x] Add unit tests in `internal/api/repo_scope_test.go` covering `org/repo`, `project:<ns>`, `extractRepoFromPath`, and `ProposalRepo` non-substring isolation.

## 2. SSE Server & Browser BroadcastChannel Isolation
- [x] Filter events in `GET /api/v1/events` (`internal/api/reliability_recovery.go`) by active `ctx_repo` / `?repo=` scope while preserving `recovery.v1` cursor advancement, epoch checks, and unfiltered daemon behavior when no scope is set.
- [x] Expose `data-active-scope` on the SSR `<main>` element and update `internal/api/templates/ui/30_sse_refresh.js` to pass `?repo=` on SSE connections and partition Web Locks and `BroadcastChannel` by active scope.
- [x] Add HTTP/SSE integration tests verifying that events from another repo/project are not emitted on a scoped `/api/v1/events` stream and that `30_sse_refresh.js` scopes its `BroadcastChannel` and lock names.

## 3. UI Search, Notifications, and Decision Queue Isolation
- [x] Apply `ActiveScope` (`?repo=` > `ctx_repo`) filtering in `GET /api/v1/ui/search` (`internal/api/ui_search.go`) across `next_inbox_item` and all search result groups.
- [x] Apply `ActiveScope` (`?repo=` > `ctx_repo`) filtering in `GET /api/v1/ui/notifications` and `POST /api/v1/ui/notifications/read-all` (`internal/api/ui_notifications.go`).
- [x] Pass `ActiveScope` into `resolveDecisionQueue` (`internal/api/decision_queue.go`) from `/pages/{id}` (`internal/api/action_pages_ssr.go`) and `/reviews/{id}` (`internal/api/review_page.go`).
- [x] Add automated tests for scoped `/api/v1/ui/search`, `/api/v1/ui/notifications`, and `resolveDecisionQueue`.

## 4. Verification
- [x] Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`.
