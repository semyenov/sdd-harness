# Tasks: ui-next-action-thread-and-agents

## Phase 1: Implementation

- [x] **1.1 Add unified next-action resolver**
  - Create `internal/api/next_action_status.go` with `nextActionInput`, `nextActionView`, and `resolveNextAction` covering open checkpoint/review, open handoff, and file conflict states.
- [x] **1.2 Render next-action banner on task thread page**
  - Update `internal/api/thread_page.go` and `internal/api/templates/thread.html` to compute and render `#task-next-action` without modifying `page_templates.go`.
- [x] **1.3 Separate stale heartbeat and render next-action on agents page**
  - Update `internal/api/agents_page.go` and `internal/api/views/agents.templ` to exclude `IsStaleHeartbeat` from `working`, add `StaleCount` and `?filter=stale`, display `Связь не подтверждена` on stale cards, render unified next-action links on cards, and regenerate `internal/api/views/agents_templ.go`.
- [x] **1.4 Add automated tests and verify**
  - Add `internal/api/ui_next_action_test.go` covering every OpenSpec scenario and run `go vet ./...`, `go test -race -count=1 ./internal/api/...`, `ctx agent arch check`, and `ctx agent spec validate`.
