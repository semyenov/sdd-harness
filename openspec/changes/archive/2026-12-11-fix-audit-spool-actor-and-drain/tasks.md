# Tasks: fix-audit-spool-actor-and-drain

- [x] 1. Обновить `internal/harness/audit_spool.go`: добавить `quarantineDir`, `QuarantinedCount()`, `FlushOnceForActor(...)` с нормализацией placeholder `actor_id` и пересчетом канонического RFC 8785 `payload_hash`, изоляцией битых JSON и записей чужих реальных акторов в `quarantine/` и fail-closed удержанием при отзыве `producer_id`.
- [x] 2. Обновить `internal/harness/daemon.go` и `internal/harness/engine_sessions.go`: ранний резолв `ActorID` до `auditLoop`, быстрый drain бэклога (`maxBatch=100`, пауза `50ms` пока очередь не пуста) и защита `s.ActorID` от затирания заглушкой в `refreshSessionFromDisk`.
- [x] 3. Обновить `cmd/ctx/human_cmd.go` и `cmd/ctx/worktree_audit_cmd.go`: резолвить реальный `actor_id` оператора в `UnlockCmd` и `AuditReconcileCmd` (через `/api/v1/me` / `config.yaml`) и показывать счетчик карантина в `AuditStatusCmd`.
- [x] 4. Написать герметичные тесты в `internal/harness/audit_spool_drain_test.go`, выполнить `go test -race`, `go vet`, `golangci-lint`, `spec validate`, `arch check` и провести ревью.
