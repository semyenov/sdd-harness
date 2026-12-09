# Design: fix-lease-cli-self-conflict

## Root Cause

В `internal/harness/leases.go:329-371`:
1. `ctx agent phase` / `ctx agent checkpoint` публикуют heartbeat-lease с `session_id = "ctx-cli-..."` (`agent_kind = "agent"`). В `checkWorktreeLeaseConflictLocked` (L361) `rl.SessionID != incomingSess` дает `true`, поэтому агент получает `занят удаленным lease ... (agent, session=ctx-cli-...)`.
2. После `ctx agent lease takeover` владелец имеет `ownerAgent = "agent"` и `ownerSess = sess.SessionID` (UUID из `.ctx/session.json`). В L338-339 `"agent" != "codex"` и `sess.SessionID != req.SessionID` снова дают конфликт, и агент не может вырваться из блокировки даже после `takeover`.

## Solution

Добавить хелпер `isClaimReadyCLIOwner(agentKind, sessionID, worktreeSessionID string) bool`:
- `strings.HasPrefix(strings.TrimSpace(sessionID), "ctx-cli-")` -> `true`
- `strings.EqualFold(strings.TrimSpace(agentKind), "agent")` и `(sessionID == "" || sessionID == strings.TrimSpace(worktreeSessionID))` -> `true`

Применить его:
1. В `checkWorktreeLeaseConflictLocked` (локальная проверка): если `isClaimReadyCLIOwner(ownerAgent, ownerSess, sess.SessionID)` -> не конфликт (и в `CheckAndClaimWorktreeLease` разрешить claim, если `!hasActiveOwner || isClaimReadyCLIOwner(ownerAgent, ownerSess, sess.SessionID)`).
2. В `checkWorktreeLeaseConflictLocked` (удаленная проверка): если `!actorMismatch` и `(strings.HasPrefix(rl.SessionID, "ctx-cli-") || (rl.SessionID == strings.TrimSpace(sess.SessionID) && (rl.AgentKind == "" || strings.EqualFold(rl.AgentKind, "agent") || strings.EqualFold(rl.AgentKind, incomingAgent))))` -> не конфликт.

## Verification

- `go vet ./...`
- `go test -race ./internal/harness/...`
- `ctx agent spec validate --dir . --change fix-lease-cli-self-conflict`
