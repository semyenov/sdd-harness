---
owned_paths:
  - internal/harness/leases.go
  - internal/harness/leases_test.go
  - internal/harness/engine.go
  - internal/harness/engine_presence.go
---

# Proposal: fix-flaky-lease-concurrency-test

## Why

Утвержденное командное предложение `87fd735f-d917-462d-9bd3-78daed9c7c4d` («Нестабильная проверка конкурентного захвата lease», `viking://resources/team/decisions/lease-87fd735f.md`) зафиксировало нестабильность теста `TestConcurrentMutatingPreToolAutoClaimNoRace` (`internal/harness/leases_test.go:474`): при прогоне `go test -race` во время изменения `ui-quick-wins-and-adr-detail` (`9b58b85`) тест завершился ошибкой, а изолированный повтор `go test -race ./internal/harness -run TestConcurrentMutatingPreToolAutoClaimNoRace -count=15` воспроизвел гонку в 2 из 15 прогонов.

Анализ кода `internal/harness` и истории коммитов выявил полную картину:

1. **Историческая первопричина (повторялась дважды)**: до коммита `e8ebd1b` (`harness-race-and-policy-hardening`) обработчик `handlePreTool` читал `sess.SpecSHA256` вне `e.mu.Lock()`, пока параллельная горутина в `resolveSession` -> `refreshSessionFromDisk` перезаписывала `s.SpecSHA256` под мьютексом (аналогичная гонка на `sess.Phase`/`sess.SpecSlug` уже возникала ранее в `2026-12-08-fix-harness-session-race`). Коммит `e8ebd1b` закрыл чтение `SpecSHA256` через `e.snapshotSession(sess)`, но в `internal/harness` и самом тесте остались незакрытые дефекты конкурентности и покрытия:
2. **Несинхронизированное чтение `e.cb.AuditSpool` в `Engine.Handle`**: `Engine.SetAuditSpool` (`internal/harness/engine.go:184-188`) изменяет `e.cb.AuditSpool` под `e.mu.Lock()`, тогда как `Engine.Handle` (`internal/harness/engine.go:491`) читает `spool := e.cb.AuditSpool` без блокировки, что создает data race при конкурентном обновлении spool.
3. **Утечка алиасов внутренних map/slice в `Engine.SessionsSnapshot()`**: метод `SessionsSnapshot` (`internal/harness/engine.go:297-305`) делает поверхностную копию `*s`, не обнуляя ссылочные поля `SessionBinding` (`LastHubSpecs`, `LastHubProposals`, `PendingNotices`, `PendingPageDecisions`, `AgentWrittenHashes`, `ObservedFileHashes`, `AgentWriteSeqs`), в отличие от `checkHubUpdates` (`internal/harness/engine_guidance.go:57-66`). Любое чтение снимка конкурентно с `Engine.Handle` подвержено data race.
4. **Захват `time.Now().UTC()` вне критической секции `e.mu.Lock()`**: в `CheckAndClaimWorktreeLease` (`internal/harness/leases.go:331-334`) и `Engine.Handle` -> `updateSessionActivityAndPresence` (`internal/harness/engine.go:482-483`, `internal/harness/engine_presence.go:20-76`) метка времени снимается до захвата мьютекса, из-за чего под конкуренцией более ранняя горутина может войти в критическую секцию позже и откатить `sess.LastActiveAt` назад.
5. **Низкая воспроизводимость и неполнота инвариантов в `TestConcurrentMutatingPreToolAutoClaimNoRace`**: тест запускает ровно 1 раунд из 2 горутин (из-за чего реальная гонка проявлялась лишь в ~13% прогонов и проходила мимо обычного `go test -race ./...`), не проверяет совпадение итогового владельца lease с единственным `DecisionAllow`, не проверяет последующее поведение победителя и проигравшего, не проверяет `OnLeaseDirty`, multi-contender bursts (`N >= 8`), конкуренцию за claim-ready CLI lease, негативные случаи (пустой `SessionID`, активный удаленный lease чужого актора) и параллельные `SessionsSnapshot`/`SetAuditSpool`/`SyncRemoteLeases`.

## What Changes

- **Синхронизация и монотонность времени в `internal/harness`**:
  - `internal/harness/engine.go`: читать `e.cb.AuditSpool` строго под `e.mu.Lock()` (через вспомогательный метод `auditSpool()`), а в `SessionsSnapshot()` очищать ссылочные поля Engine-owned map/slice на возвращаемых копиях `SessionBinding`.
  - `internal/harness/leases.go`: перенести снятие `now := time.Now().UTC()` внутрь `e.mu.Lock()` в `CheckAndClaimWorktreeLease` и обновлять `sess.LastActiveAt` монотонно (не откатывая время назад).
  - `internal/harness/engine_presence.go` и `internal/harness/engine.go`: снимать `now := time.Now().UTC()` под `e.mu.Lock()` внутри `updateSessionActivityAndPresence` и обеспечивать монотонность `sess.LastActiveAt`.
- **Усиление детерминированного конкурентного тестирования в `internal/harness/leases_test.go`**:
  - Усилить `TestConcurrentMutatingPreToolAutoClaimNoRace` до многораундового барьерного прогона с проверкой инвариантов владения после гонки (ровно 1 `DecisionAllow`, ровно `N-1` `lease_conflict` без утечки пути ФС хоста, победитель проходит повторную правку, проигравшие продолжают получать `lease_conflict`, `OnLeaseDirty` вызывается при захвате свободного worktree).
  - Добавить герметичные тесты конкурентного захвата для `N >= 8` параллельных сессий (свободный worktree и claim-ready CLI/takeover lease), негативных сценариев (пустой `SessionID`, активный удаленный lease другого актора) и стресс-тест параллельных `Handle`, `SessionsSnapshot`, `SetAuditSpool`, `SyncRemoteLeases` и `HandleRemoteLeaseEvent` под `-race`.

## Boundaries & Constraints

- Чистый Go 1.26+, единый `go.mod`, без добавления новых внешних зависимостей.
- Сохраняется архитектура двух бинарников (`cmd/ctx` и `cmd/ctx-serve`), fast-path бюджет `ctx hook` (`<25 ms`), stdlib-only инвариант `internal/hookwire` и адаптеров.
- Изменения строго ограничены C3-компонентом `harness` (`internal/harness`) из `openspec/architecture.yaml`.
- Все тесты строго герметичны (`t.TempDir()`, без обращения к хостовому `~/.ctx` и рабочим `.worktrees/`), без искусственных `time.Sleep` для скрытия гонок.
- Граница OpenViking (AGPL-3.0), HTTP API `ctx-serve`, PostgreSQL 17 и Web UI не затрагиваются.

## Non-Goals

- Изменение серверного REST API `/api/v1/leases/*`, таблицы `agent_leases` в PostgreSQL или `internal/store`.
- Изменение протокола `internal/hookwire`, адаптеров `agy`/`codex`/`pi-go` или политики CEL в `internal/harness/policy.go`.
- Ослабление, отключение или ретраи поверх `TestConcurrentMutatingPreToolAutoClaimNoRace`.
- Изменение таймаутов истечения локального lease (`30m` idle / `2h` busy) или правил `CheckFileOverlapConflict`.
