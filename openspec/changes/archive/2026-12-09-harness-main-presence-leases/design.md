# Design: harness-main-presence-leases

## Architecture

1. **`PeerPresence` в `internal/harness/engine.go`:**
   ```go
   type PeerPresence struct {
       SessionID    string
       AgentKind    hookwire.AgentKind
       WorktreeRoot string
       RepoName     string
       Branch       string
       ActorID      string
       LastActiveAt time.Time
       IsBusy       bool
   }
   ```
   - Хранится в `Engine.peerPresence map[string]PeerPresence` (ключ -- `contracts.SanitizeAgentSession(req.SessionID)`).
   - Обновляется в `Engine.Handle` при `req.Agent != ""` и `incomingHookSession != ""` (если `isActiveWorktreeDir(sessWorktreeRoot)` и каталог является git-репозиторием с `branch != ""`).
   - В `Engine.peerPendingNotices map[string][]string` (ключ -- `sessionID`) копятся L0-подсказки `peer_consult` для конкретной сессии; в `handleBeforeTurn` (в `engine_guidance.go` / `engine.go`) дренаж `drainPendingNoticesForSession(sess, req.SessionID)` забирает уведомления и из `sess.PendingNotices`, и из `peerPendingNotices[req.SessionID]`.
   - Записи старше `peerPresenceTTL = 10 * time.Minute` очищаются при `PeerPresenceSnapshot()`.

2. **Presence-leases в `internal/harness/leases.go`:**
   - В `syncLeasesOnce`: сначала отправляются обычные feature-worktree leases (собираем `publishedSessions[sessionID] = true`), затем для каждого свежего `PeerPresence` с `!publishedSessions[p.SessionID]` формируем `wk = contracts.SanitizeWorktreeKey(fmt.Sprintf("%s/%s@%s", p.RepoName, p.Branch, p.AgentKind))` и шлем heartbeat (`phase="spec"`, `state="working"|"idle"`, `session_id=p.SessionID`, `agent_kind=p.AgentKind`).
   - В `checkWorktreeLeaseConflictLocked`: если `sess.Phase == contracts.PhaseSpec && strings.TrimSpace(sess.SpecSlug) == ""` -> не возвращать конфликт (на `main` в `phase=spec` запись кода и так запрещена policy-движком, несколько агентов могут читать одновременно). Также пропускать `rl` в `remoteLeases`, если `strings.Contains(candidate, "@")`.

3. **Доставка `peer_consult` в `internal/harness/engine_sessions.go`:**
   - В `DeliverPeerConsultNotice` после обхода `e.sessions` (с запоминанием `matchedSessions[sid] = true`) пройти по свежим `e.peerPresence`:
     - Пропустить `authorSession` и чужой `recipientActorID`.
     - Матчинг по `wantSession != ""` -> `p.SessionID == wantSession`; иначе по `wantWT != ""` -> `presenceWorktreeKey(p) == wantWT` или `WorktreeLogicalKey(p.RepoName, p.WorktreeRoot, p.Branch) == wantWT`.
     - Положить L0-подсказку в `e.peerPendingNotices[p.SessionID]`, а если `!p.IsBusy` -- добавить `WakeTarget` (`AgentKind: p.AgentKind`, `ConversationID: p.SessionID`, `WorktreeRoot: p.WorktreeRoot`, `SessionID: p.SessionID`).

## Verification

- `go vet ./...`
- `go test -race ./internal/harness/...`
- `ctx agent spec validate --dir . --change harness-main-presence-leases`
