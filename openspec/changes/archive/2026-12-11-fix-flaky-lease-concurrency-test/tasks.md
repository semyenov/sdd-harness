# Tasks: fix-flaky-lease-concurrency-test

## 1. Синхронизация состояния Engine и монотонность времени при захвате lease

- [x] 1.1 В `internal/harness/engine.go` синхронизировать чтение `e.cb.AuditSpool` в `Engine.Handle` под `e.mu.Lock()` (согласованно с `Engine.SetAuditSpool`), а в `Engine.SessionsSnapshot()` выполнять безопасное независимое клонирование Engine-owned map/slice полей (`LastHubSpecs`, `LastHubProposals`, `PendingNotices`, `PendingPageDecisions`, `AgentWrittenHashes`, `ObservedFileHashes`, `AgentWriteSeqs`) через helper `cloneSessionBindingSnapshot`.
- [x] 1.2 В `internal/harness/leases.go` перенести вычисление `now := time.Now().UTC()` внутрь критической секции `e.mu.Lock()` в `CheckAndClaimWorktreeLease` и обновлять `sess.LastActiveAt` монотонно (не откатывая время назад).
- [x] 1.3 В `internal/harness/engine_presence.go` и `internal/harness/engine.go` перенести вычисление `now := time.Now().UTC()` внутрь `e.mu.Lock()` в `updateSessionActivityAndPresence` и применять монотонное обновление `sess.LastActiveAt`.

## 2. Герметичные конкурентные тесты захвата lease (`internal/harness/leases_test.go`)

- [x] 2.1 Усилить `TestConcurrentMutatingPreToolAutoClaimNoRace` в `internal/harness/leases_test.go`: запускать серию барьерных раундов в изолированных `t.TempDir()`, проверять на каждом раунде `allows == 1`, `conflicts == 1`, отсутствие пути ФС хоста в `Reason`, вызов `OnLeaseDirty`, совпадение владельца в `SessionsSnapshot` с победителем, разрешение повторной правки победителя и отказ `lease_conflict` для повторной правки проигравшего.
- [x] 2.2 Добавить `TestConcurrentLeaseClaimMultiContenderAndClaimReadyCLI` в `internal/harness/leases_test.go` (8 параллельных претендентов на свободном worktree и на claim-ready `ctx-cli-*` / generic `agent` takeover lease; ровно 1 `DecisionAllow` и 7 `lease_conflict`).
- [x] 2.3 Добавить `TestConcurrentLeaseClaimNegativePaths` в `internal/harness/leases_test.go` (пустой `SessionID` не захватывает lease и отклоняется fail-closed; активный удаленный lease другого актора блокирует всех 8 локальных претендентов с `allows == 0`).
- [x] 2.4 Добавить `TestConcurrentLeaseClaimWithSnapshotSpoolAndRemoteSyncNoRace` в `internal/harness/leases_test.go` (параллельные `Handle(PreTool)`, `SessionsSnapshot`, `SetAuditSpool`, `SyncRemoteLeases`, `HandleRemoteLeaseEvent` и атомарное обновление `.ctx/session.json` под `-race`).

## 3. Верификация

- [x] 3.1 Выполнить целевые прогоны с детектором гонок: `go test -race -count=15 -run "TestConcurrentMutatingPreToolAutoClaimNoRace|TestConcurrentLeaseClaim" ./internal/harness/...` и `go test -race -count=5 ./internal/harness/...`.
- [x] 3.2 Выполнить полную проверку репозитория и архитектуры: `go vet ./internal/harness/...`, `go test -race ./internal/harness/...`, `ctx agent spec validate --dir . --change fix-flaky-lease-concurrency-test` и `ctx agent arch check --dir .`.

## Scenario -> Test Mapping

| Scenario | Test Function | File |
| --- | --- | --- |
| Конкурентный захват свободного worktree пропускает ровно одного победителя и фиксирует владельца | `TestConcurrentMutatingPreToolAutoClaimNoRace`, `TestConcurrentLeaseClaimMultiContenderAndClaimReadyCLI` | `internal/harness/leases_test.go` |
| Конкурентный захват claim-ready CLI lease пропускает ровно одну реальную IDE-сессию | `TestConcurrentLeaseClaimMultiContenderAndClaimReadyCLI` | `internal/harness/leases_test.go` |
| Параллельные Handle, SessionsSnapshot, SetAuditSpool, SyncRemoteLeases и HandleRemoteLeaseEvent выполняются без data race | `TestConcurrentLeaseClaimWithSnapshotSpoolAndRemoteSyncNoRace` | `internal/harness/leases_test.go` |
| Конкурентный запрос с пустым SessionID не захватывает lease и отклоняется fail-closed (negative) | `TestConcurrentLeaseClaimNegativePaths` | `internal/harness/leases_test.go` |
| Активный удаленный lease другого актора блокирует всех локальных конкурентов (negative) | `TestConcurrentLeaseClaimNegativePaths` | `internal/harness/leases_test.go` |
| Многократный прогон TestConcurrentMutatingPreToolAutoClaimNoRace под -race стабильно проходит без гонок | `TestConcurrentMutatingPreToolAutoClaimNoRace` | `internal/harness/leases_test.go` |
| Повторный мутирующий вызов проигравшего конкурента отклоняется после завершения гонки (negative) | `TestConcurrentMutatingPreToolAutoClaimNoRace` | `internal/harness/leases_test.go` |
