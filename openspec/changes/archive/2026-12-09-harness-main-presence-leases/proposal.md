---
wave: 1
depends_on: []
owned_paths:
  - internal/harness/engine.go
  - internal/harness/engine_guidance.go
  - internal/harness/engine_sessions.go
  - internal/harness/leases.go
  - internal/harness/main_presence_lease_test.go
---
# Proposal: Presence-leases и peer-consult доставка для активных агентов на `main` (harness-main-presence-leases)

## Why

Сейчас `Daemon.syncLeasesOnce` (`internal/harness/leases.go:439-441`) пропускает отправку heartbeat-lease, если `sess.Phase == contracts.PhaseSpec && sess.SpecSlug == ""`. В результате открытое окно Codex, agy или pi-go, работающее в корневом репозитории (`main`) до вызова `ctx agent start`, полностью невидимо в `ctx agent lease list` и недоступно для межсессионного `ctx agent mail send --kind consult --to-worktree / --to-session`.

Более того, `Engine.sessions` хранит одну запись на `WorktreeRoot`, поэтому два параллельно открытых агента на `main` (например, `agy` и `codex` одновременно) перетирают `LastAgentKind`/`LastHookSessionID` друг друга.

## What Changes

1. **In-memory реестр присутствия сессий (`Engine.peerPresence` в `internal/harness/engine.go`):**
   - Отслеживать активные реальные сессии агентов (`codex`, `agy`, `pi-go`) по ключу `sessionID` (`PeerPresence`: `SessionID`, `AgentKind`, `WorktreeRoot`, `RepoName`, `Branch`, `ActorID`, `LastActiveAt`, `IsBusy`) на событиях `SessionStart`, `BeforeTurn`, `PreTool`, `Stop` (с TTL 10 минут и ограничением размера).
   - Поддерживать per-session буфер L0-подсказок (`peerPendingNotices[sessionID]`) для доставки на следующем `BeforeTurn` конкретной сессии на `main` (чтобы подсказка для `codex` не перехватывалась `agy` в том же `WorktreeRoot`).
2. **Публикация presence-leases в `Daemon.syncLeasesOnce` (`internal/harness/leases.go`):**
   - Для всех свежих сессий в `peerPresence`, не покрытых обычным feature-worktree lease, публиковать presence-lease с логическим ключом `<repo>/<branch>@<agent_kind>` (например, `sdd-harness/main@codex`, `sdd-harness/main@agy` -- валидно по `reValidWorktreeKey`), `phase="spec"`, `state="working"|"idle"` и реальным `session_id`.
   - Исключить ложные конфликты блокировки: в `checkWorktreeLeaseConflictLocked` presence-leases (`phase=spec` с пустым `SpecSlug` или ключ с `@`) не считаются эксклюзивной блокировкой worktree.
3. **Маршрутизация `DeliverPeerConsultNotice` (`internal/harness/engine_sessions.go`):**
   - Расширить `DeliverPeerConsultNotice` на `e.peerPresence`, чтобы `peer_consult` по `recipient_session_id` или `recipient_worktree_key` (`<repo>/<branch>@<agent_kind>`) доставлялся живым сессиям на `main`: для `working` -- в `peerPendingNotices[sessionID]`, для `idle` -- в `peerPendingNotices[sessionID]` + `WakeTarget` в `WakeRouter`.
4. **Тесты (`internal/harness/main_presence_lease_test.go`):**
   - Покрыть одновременное присутствие `agy` и `codex` на `main` (оба публикуют отдельные presence-leases `sdd-harness/main@agy` и `sdd-harness/main@codex`), отсутствие взаимной блокировки и доставку `peer_consult` (L0 notice + `WakeTarget`) конкретной сессии `codex` на `main` без утечки в `agy`.
