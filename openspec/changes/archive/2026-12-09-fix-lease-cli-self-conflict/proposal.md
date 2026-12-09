---
wave: 1
depends_on: []
owned_paths:
  - internal/harness/leases.go
  - internal/harness/lease_self_conflict_test.go
---
# Proposal: Не блокировать агента собственным CLI/takeover lease (`ctx-cli-*` и `agent`) (fix-lease-cli-self-conflict)

## Why

Когда агент (Codex, agy, pi-go) выполняет `ctx agent phase implement`, `ctx agent checkpoint create` или `ctx agent lease takeover` внутри своего worktree, CLI-подпроцесс регистрирует в CTX Hub / `.ctx/session.json` временный lease с синтетическим `session_id` вида `ctx-cli-<worktree-key>` или общим `agent_kind="agent"` и UUID из `.ctx/session.json`.

На следующем же вызове инструмента `Engine.checkWorktreeLeaseConflictLocked` (`internal/harness/leases.go:329-371`) сравнивает `rl.SessionID` / `ownerSess` с `req.SessionID` хука (и `ownerAgent == "agent"` с `req.Agent == "codex"`) и **блокирует самого агента его же собственным CLI/takeover lease**, загоняя его в цикл `worktree занят удаленным lease dev-1 (agent, session=ctx-cli-...)` -> `ctx agent lease takeover` -> `worktree занят активной сессией agent (session=<worktree-uuid>)`.

## What Changes

1. В `internal/harness/leases.go` (`checkWorktreeLeaseConflictLocked` и `CheckAndClaimWorktreeLease`):
   - **Удаленный lease (`e.remoteLeases`):** если `actorMismatch == false` (тот же актор) и `rl.SessionID` является синтетическим CLI lease (`strings.HasPrefix(rl.SessionID, "ctx-cli-")`) или совпадает с `sess.SessionID` текущего worktree (`rl.SessionID == strings.TrimSpace(sess.SessionID)`), НЕ считать это конфликтом.
   - **Локальный владелец (`hasActiveLocalOwnerLocked`):** если `ownerAgent == "agent"` (общий маркер CLI/takeover, а не конкретный IDE-агент `agy`/`codex`/`pi-go`) ИЛИ `strings.HasPrefix(ownerSess, "ctx-cli-")` ИЛИ `ownerSess == strings.TrimSpace(sess.SessionID)`, считать lease claim-ready для входящей реальной агентской сессии (`codex`/`agy`/`pi-go`) и позволить `CheckAndClaimWorktreeLease` перезаписать `LastAgentKind`/`LastHookSessionID` на реальную сессию агента.
   - **Сохранить строгую защиту:** конфликт между двумя разными реальными агентскими сессиями (например, `agy` session A vs `codex` session B, или чужой `actor_id` в `remoteLeases`) продолжает блокироваться fail-closed.
2. Добавить тесты в `internal/harness/lease_self_conflict_test.go`, покрывающие:
   - удаленный `ctx-cli-*` lease того же актора не блокирует `codex`/`agy`;
   - локальный `agent` + `sess.SessionID` (после `lease takeover`) не блокирует `codex` и переходит во владение `codex`;
   - удаленный lease **другого** актора или локальный lease **другого** реального агента (`agy` vs `codex`) по-прежнему блокируется.
