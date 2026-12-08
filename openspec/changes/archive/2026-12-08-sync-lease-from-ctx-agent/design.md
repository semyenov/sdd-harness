# Design: `sync-lease-from-ctx-agent`

## Architecture

1. **`internal/ctxclient/lease_sync.go`**:
   - Функция `SyncWorktreeLeaseState(ctx context.Context, cl *Client, worktreeDir string, opts LeaseSyncOptions)` (best-effort, возвращает `error`, но вызывающие CLI-команды не падают при недоступном control-plane).
   - Собирает актуальное состояние целевого `worktreeDir`:
     - `worktree_key` и `branch` через `gitops` (как в `BuildBrief` / `harnessd`).
     - `phase` и `spec_slug` из `.ctx/session.json`.
     - `tasks_done` и `tasks_total` из `openspec/changes/<change>/tasks.md`.
     - `task_id` из `.task-id` или `opts.TaskID`.
     - `state` (`opts.State`, например `"waiting"` для чекпоинта) и `waiting_page_id` (`opts.WaitingPageID`).
   - Отправляет heartbeat в control-plane (`cl.HeartbeatAgentLease(...)`), чтобы `/agents` и бейдж топбара `#tg-nav-agents` мгновенно отображали актуальный прогресс и ожидание ответа.

2. **Точки вызова:**
   - `AgentTaskDoneCmd.Run` -> `SyncWorktreeLeaseState(..., ActivitySummary: "ctx agent task done")`
   - `WorktreePhaseCmd.Run` -> `SyncWorktreeLeaseState(..., ActivitySummary: "ctx agent phase " + c.Phase)`
   - `AgentCheckpointCreateCmd.Run` -> `SyncWorktreeLeaseState(..., State: "waiting", WaitingPageID: page.ID, ActivitySummary: "waiting on checkpoint")`

## Verification Strategy

- `go test -race -count=1 ./internal/ctxclient/...`
- `go test -count=1 ./cmd/ctx/...`
- `go build ./... && go vet ./...`
- `ctx agent spec validate --dir <wt> --change sync-lease-from-ctx-agent`
