# Design: fix-flaky-lease-concurrency-test

## Architecture

Изменение полностью локализовано внутри C3-компонента `harness` (`internal/harness`) согласно `openspec/architecture.yaml`. Новые межпакетные зависимости не вводятся, внешние wire/HTTP/MCP-контракты не изменяются. Граница OpenViking AGPL-3.0 (немодифицированный контейнер, доступ только по HTTP/MCP, запись в `viking://resources/` только через governance-слой `ctx-serve`) сохраняется в неизменном виде.

### Владение данными и модель синхронизации `Engine`

Единый мьютекс `Engine.mu` (`sync.Mutex`) является владельцем всего разделяемого изменяемого состояния движка хуков:
- `e.sessions` и всех изменяемых полей структур `*SessionBinding` (включая `LastAgentKind`, `LastHookSessionID`, `LastActiveAt`, `IsBusy`, `LeaseReleased`, `LastActivitySummary`, `LastDiskOwnerSig`, а также ссылочных полей `LastHubSpecs`, `LastHubProposals`, `PendingNotices`, `PendingPageDecisions`, `AgentWrittenHashes`, `ObservedFileHashes`, `AgentWriteSeqs`);
- `e.remoteLeases`;
- `e.peerPresence` и `e.peerPendingNotices`;
- `e.cb.AuditSpool` (обновляемого через `Engine.SetAuditSpool`).

Любой код за пределами критической секции `e.mu.Lock()` MUST работать исключительно со скалярным снимком по значению (`sessionSnapshot` или очищенной копией без ссылочных алиасов).

### 1. Синхронизированное чтение `AuditSpool` в `Engine.Handle`

Проблема: `Engine.SetAuditSpool` (`internal/harness/engine.go:184-188`) записывает `e.cb.AuditSpool` под `e.mu.Lock()`, тогда как `Engine.Handle` (`internal/harness/engine.go:491`) читает `spool := e.cb.AuditSpool` без блокировки.

Решение:
- В `internal/harness/engine.go` считывать `spool` под `e.mu.Lock()` (либо через компактный helper `func (e *Engine) auditSpool() *AuditSpool`, либо возвращая `spool` в `sessionActivitySnapshot` из `updateSessionActivityAndPresence`, который уже берет `e.mu.Lock()` непосредственно перед строкой 491 — что к тому же не добавляет лишнего lock/unlock на горячем пути `PreToolUse`).
- Это полностью устраняет гонку между `SetAuditSpool` и конкурентными вызовами `Handle` при нулевой дополнительной стоимости блокировок.

### 2. Безопасная копия без ссылочных алиасов в `Engine.SessionsSnapshot()`

Проблема: `Engine.SessionsSnapshot()` (`internal/harness/engine.go:297-305`) возвращает `[]SessionBinding` путем `out = append(out, *s)`, оставляя в копиях указатели на те же самые map и slice, которые конкурентно мутируются в `Engine.Handle`, `handleBeforeTurn`, `checkHubUpdates`, `handlePostTool`, `BroadcastNotice` и `RecordPageDecision`.

Решение:
- Выделить внутренний helper `cloneSessionBindingSnapshot(s *SessionBinding) SessionBinding`, который выполняет независимое клонирование всех Engine-owned ссылочных полей (`maps.Clone` для `LastHubSpecs`, `LastHubProposals`, `AgentWrittenHashes`, `ObservedFileHashes`, `AgentWriteSeqs`; `slices.Clone` для `PendingNotices` и глубокую копию `PendingPageDecisions` включая `SelectedIDs`). Для `nil`-полей клонирование возвращает `nil` без аллокаций.
- Выбор независимого клонирования вместо безусловного обнуления `PendingNotices` сохраняет полную обратную совместимость с существующим тестом `TestTargetedSessionWakeupForParallelAgents` (`internal/harness/wake_test.go:455,542`), при этом строго исключая разделяемые изменяемые map/slice между `Engine` и потребителями снимка.

### 3. Монотонный захват времени внутри `e.mu.Lock()` при захвате lease и обновлении активности

Проблема:
- `CheckAndClaimWorktreeLease` (`internal/harness/leases.go:331-334`) вычисляет `now := time.Now().UTC()` до вызова `e.mu.Lock()`.
- `Engine.Handle` (`internal/harness/engine.go:482-483`) вычисляет `now := time.Now().UTC()` до вызова `e.updateSessionActivityAndPresence(sess, req, now)`, который захватывает `e.mu.Lock()` внутри.

Решение:
- В `CheckAndClaimWorktreeLease` перенести `now := time.Now().UTC()` строго внутрь критической секции после `e.mu.Lock()` и при захвате владения устанавливать `LastActiveAt` монотонно (`advanceLastActiveAtLocked(sess, now)` -- обновлять только если `sess.LastActiveAt.IsZero() || now.After(sess.LastActiveAt)`).
- В `updateSessionActivityAndPresence` (`internal/harness/engine_presence.go`) вычислять `now := time.Now().UTC()` после `e.mu.Lock()` (или при передаче `now.IsZero()` из продакшен-пути) и также использовать `advanceLastActiveAtLocked(sess, now)`.
- Логика проверки конфликтов и захвата в `CheckAndClaimWorktreeLease` остается строго in-memory (`<1ms`, без диска и сети), сохраняя fast-path бюджет `ctx hook` `<25ms`.

### 4. Детерминированное многораундовое тестирование конкурентного захвата lease

В `internal/harness/leases_test.go`:
1. **`TestConcurrentMutatingPreToolAutoClaimNoRace`** (усиление существующего теста без его ослабления):
   - Выполняет серию барьерных раундов (например, 10 независимых раундов с новым временным worktree в `t.TempDir()` на каждом раунде, чтобы покрывать как холодный старт `resolveSession` + `loadSessionFile`/`refreshSessionFromDisk`, так и конкуренцию в `CheckAndClaimWorktreeLease`).
   - В каждом раунде синхронно через `startCh` стартуют конкурирующие горутины (`agy` и `codex` с разными `SessionID`), вызывая `eng.Handle(PreTool, edit_file)`.
   - Проверяются строгие инварианты на каждом раунде:
     - ровно 1 ответ `DecisionAllow` и ровно 1 ответ `DecisionDeny` со статусом `"lease_conflict"`;
     - причина отказа не содержит абсолютный путь ФС хоста (`wt`) и содержит подсказку `ctx agent lease takeover --key`;
     - `OnLeaseDirty` вызван (для единственного захвата);
     - в `eng.SessionsSnapshot()` активным владельцем закреплен именно победивший агент и его `SessionID`;
     - последующий `edit_file` победителя возвращает `DecisionAllow`, а повторный `edit_file` проигравшего по-прежнему возвращает `DecisionDeny` (`status="lease_conflict"`).
2. **`TestConcurrentLeaseClaimMultiContenderAndClaimReadyCLI`**:
   - Подтест `free_worktree_8_contenders`: 8 параллельных сессий (`agy`, `codex`, `pi-go` с уникальными `SessionID`) одновременно атакуют свободный worktree; проверяется ровно 1 `DecisionAllow`, 7 `lease_conflict`, совпадение владельца и корректность повторных вызовов.
   - Подтест `claim_ready_cli_and_generic_agent_lease`: 8 параллельных реальных IDE-сессий одновременно атакуют worktree с claim-ready `ctx-cli-*` и затем с generic `agent` takeover lease; ровно 1 сессия перехватывает владение (`DecisionAllow`), остальные 7 получают `lease_conflict`.
3. **`TestConcurrentLeaseClaimNegativePaths`**:
   - Подтест `empty_session_id_fails_closed`: горутины с пустым `SessionID` конкурируют с валидными сессиями; пустой `SessionID` никогда не закрепляет локальное владение и после захвата валидной сессией стабильно получает `lease_conflict` (fail-closed).
   - Подтест `remote_other_actor_lease_blocks_all`: при наличии активного неистекшего удаленного lease другого актора (`SyncRemoteLeases`) все `N=8` параллельных локальных претендентов получают `DecisionDeny` (`status="lease_conflict"`, `allows == 0`, `conflicts == 8`), а локальный владелец не захватывается.
4. **`TestConcurrentLeaseClaimWithSnapshotSpoolAndRemoteSyncNoRace`**:
   - Стресс-тест под `-race`: параллельные горутины одновременно вызывают `eng.Handle(PreTool)`, `eng.SessionsSnapshot()` (с чтением полей снимка), `eng.SyncRemoteLeases(...)`, `eng.HandleRemoteLeaseEvent(...)`, `eng.SetAuditSpool(...)` и атомарную перезапись `.ctx/session.json` через временный файл + `os.Rename`.

## Error Handling & Security Boundaries

- Все отказы владения работают в режиме fail-closed (`DecisionDeny`, `Status: "lease_conflict"`).
- В сообщениях отказа используется только санитизированный логический ключ `worktree_key` без абсолютных путей ФС хоста, PII или секретов.
- Тесты не создают файлов за пределами `t.TempDir()`, не читают и не изменяют `~/.ctx` и `.worktrees/`.

## Code Map

| File | Responsibility |
| --- | --- |
| `internal/harness/engine.go` | Синхронизированное чтение `e.cb.AuditSpool` в `Handle`; очистка ссылочных полей в `SessionsSnapshot()` через `detachSessionReferenceFields` |
| `internal/harness/leases.go` | Захват `time.Now().UTC()` внутри `e.mu.Lock()` в `CheckAndClaimWorktreeLease` и монотонное обновление `LastActiveAt` |
| `internal/harness/engine_presence.go` | Захват `time.Now().UTC()` внутри `e.mu.Lock()` в `updateSessionActivityAndPresence` и монотонное обновление `LastActiveAt` |
| `internal/harness/leases_test.go` | Многораундовое усиление `TestConcurrentMutatingPreToolAutoClaimNoRace` и новые герметичные конкурентные позитивные/негативные тесты |

## Verification Strategy

| Scenario | Task | Verification |
| --- | --- | --- |
| Конкурентный захват свободного worktree 2 и `N=8` агентами с инвариантами владельца и `OnLeaseDirty` | 1.2, 2.1, 2.2 | `go test -race -count=15 -run "TestConcurrentMutatingPreToolAutoClaimNoRace\|TestConcurrentLeaseClaimMultiContenderAndClaimReadyCLI" ./internal/harness/...` |
| Конкурентный захват claim-ready CLI/generic `agent` lease | 1.2, 2.2 | `go test -race -count=15 -run TestConcurrentLeaseClaimMultiContenderAndClaimReadyCLI ./internal/harness/...` |
| Негативные конкурентные пути (пустой `SessionID`, активный удаленный lease другого актора) | 2.3 | `go test -race -count=15 -run TestConcurrentLeaseClaimNegativePaths ./internal/harness/...` |
| Параллельные `Handle`, `SessionsSnapshot`, `SetAuditSpool`, `SyncRemoteLeases`, `HandleRemoteLeaseEvent` без data race | 1.1, 1.3, 2.4 | `go test -race -count=15 -run TestConcurrentLeaseClaimWithSnapshotSpoolAndRemoteSyncNoRace ./internal/harness/...` |
| Полная регрессионная и архитектурная проверка | 3.1, 3.2 | `make check` и `ctx agent arch check --dir .` |
