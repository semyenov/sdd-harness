---
wave: 1
depends_on: []
owned_paths:
  - internal/ctxclient/
  - cmd/ctx/
---

# Proposal: Синхронизация lease worktree из `ctx agent task done`, `phase` и `checkpoint create` (`sync-lease-from-ctx-agent`)

## Why

Когда один агент ведет несколько параллельных worktree через `--dir .worktrees/<wt>` (вызывая `ctx agent task done`, `ctx agent phase review`, `ctx agent checkpoint create`), на странице `/agents` в `control-plane` карточки этих worktree продолжают показывать устаревшие `0/3`, `Реализация`, `Работает` и `Ждут ответа 0` — потому что `harnessd` обновляет lease только при хуках внутри самого worktree, а перечисленные CLI-команды не отправляют heartbeat/обновление lease целевого worktree.

## What Changes

1. Добавить в `internal/ctxclient/lease_sync.go` best-effort helper `SyncWorktreeLeaseState(ctx, client, worktreeDir, opts)`:
   - Определяет `worktree_key`, `branch`, `phase`, `change_name`, `tasks_done`/`tasks_total` из `openspec/changes/<change>/tasks.md`, `task_id` и `actor_id` / `session_id` для указанного `worktreeDir`.
   - При наличии `WaitingPageID` устанавливает `state = "waiting"` и `waiting_page_id`, иначе сохраняет/обновляет `phase`, `tasks_done`, `tasks_total`, `activity_summary` через существующий `HeartbeatAgentLease` (или `POST /api/v1/leases/heartbeat`).
2. Вызывать `SyncWorktreeLeaseState` (best-effort, не ломая CLI при недоступном control-plane) в:
   - `ctx agent task done` (`cmd/ctx/agent_cmd.go`)
   - `ctx agent phase` (`cmd/ctx/worktree_cmd.go` / `SetWorktreePhase`)
   - `ctx agent checkpoint create` (`cmd/ctx/checkpoint_cmd.go` — с `State = "waiting"` и `WaitingPageID = page.ID`)
3. Добавить модульные тесты в `internal/ctxclient/lease_sync_test.go`, проверяющие отправку актуальных `phase`, `tasks_done`/`tasks_total`, `state=waiting` и `waiting_page_id`.

## Impact

- `internal/ctxclient/lease_sync.go`
- `internal/ctxclient/lease_sync_test.go`
- `cmd/ctx/agent_cmd.go`, `cmd/ctx/checkpoint_cmd.go`, `cmd/ctx/worktree_cmd.go` (или `internal/ctxclient/`)
