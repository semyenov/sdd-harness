# Design: fix-done-task-lease-cleanup-and-proposals

## Architecture

1. **Автоматическое освобождение `agent_leases` при завершении задачи:**
   - В `MemoryStore.UpdateTask`: после обновления `t.Status` в `done` или `archived` пройти по `m.agentLeases` с `l.TaskID == normID && l.State != AgentLeaseStateReleased`, перевести в `released`, обнулить `WaitingPageID`/`ActivitySummary`/`TaskProgress`, сдвинуть `ExpiresAt = now`, и перевести связанную `agent_sessions` в `idle` при отсутствии других активных lease.
   - В `PGStore.UpdateTask`: внутри той же транзакции при `curStatus == "done" || curStatus == "archived"` выполнить `UPDATE agent_leases SET state = 'released', waiting_page_id = NULL, activity_summary = '', task_progress = '', expires_at = LEAST(expires_at, $2), updated_at = $2 WHERE task_id = $1::uuid AND state <> 'released' RETURNING session_id`, затем обновить `agent_sessions` в `idle` для освобожденных сессий без других активных lease.
2. **Защита UI `/tasks`:**
   - В `internal/api/tasks_page.go`: при формировании `taskCardView` не заполнять `LiveAgent` для задач со статусом `done` или `archived`.
3. **Индикация зависших `publishing`-предложений:**
   - В `internal/api/decision_actions.go`: функция `proposalStatusLabelAt(status, createdAt, now)` возвращает `"Публикация прервана"`, если `status == ProposalPublishing && !createdAt.IsZero() && now.Sub(createdAt) > 5*time.Minute`, и `"Публикуется"` иначе.

## Code Map

- `internal/store/tasks_sessions_memory.go`, `internal/store/tasks_sessions_postgres.go` -- авто-освобождение `agent_leases` при `done`/`archived`.
- `internal/api/tasks_page.go` -- скрытие `LiveAgent` на завершенных/архивных задачах.
- `internal/api/decision_actions.go` -- отображение `Публикация прервана` для `publishing` старше 5 минут.
- `internal/store/tasks_sessions_test.go`, `internal/api/editorial_ui_test.go` -- автотесты.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->

## Verification Strategy

- `go vet ./...`
- `go test -race -count=1 ./internal/store/... ./internal/api/...`
- `ctx agent spec validate --dir <wt> --change fix-done-task-lease-cleanup-and-proposals`
