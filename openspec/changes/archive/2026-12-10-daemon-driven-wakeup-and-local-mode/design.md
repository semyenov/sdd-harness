# Design: Daemon-Driven Wakeup and Local Mode

## 1. Daemon-Driven Wakeup

### Data Model

In `internal/harness/wake_decision.go`:

- `PageDecision` holds sanitized metadata for an unread human verdict:
  - `PageID string`
  - `Decision string`
  - `ActorID string`
  - `SelectedIDs []string`
  - `Summary string`
  - `RecordedAt time.Time`
  - `Delivered bool`
- `SessionBinding` gains `PendingPageDecisions []PageDecision` (`json:"-"`).

### Recording Verdicts

- `(*Engine).RecordPageDecision(target string, decision PageDecision) bool`
  - Sanitizes all string fields with `sanitizeNoticeToken` to prevent control characters, newlines, or oversized payloads.
  - Resolves target sessions:
    1. Canonical worktree path match (`canonicalDir(target)`).
    2. Session/conversation ID match (`sessionMatchesTarget`).
    3. Empty target broadcasts to all active sessions.
  - Deduplicates by `PageID` among undelivered entries and bounds the queue to 16 entries per session.
- `(*Daemon).RecordPageDecision(target string, decision PageDecision) bool` delegates to `d.engine`.
- `(*Daemon).ApplyEventEffectsDurably` for `contracts.EventActionPageResponded` also records the sanitized `PageDecision` on matching sessions.

### Hook Delivery (At-Most-Once)

- `(*Engine).drainPageDecisionContext(sess *SessionBinding) string` atomically extracts all undelivered `PendingPageDecisions`, marks them delivered, clears the pending slice, and formats a concise `[ActionPage Decision]` context block.
- In `(*Engine).Handle`, after the per-event handler runs for `EventSessionStart`, `EventBeforeTurn`, `EventPreTool`, `EventPostTool`, or `EventStop`, any drained decision context is appended to `resp.InjectContext`.
- Subsequent hook calls see an empty undelivered queue and do not repeat the verdict.

## 2. First-Class Local Mode

### Configuration

- `DaemonConfig` adds:
  - `LocalMode bool`
  - `Mode string`
- `(DaemonConfig).IsLocalMode() bool` returns `true` when `LocalMode` is `true` or `strings.TrimSpace(Mode)` equals `"local"` (case-insensitive).

### Runtime Behavior

- `NewDaemon`: when `cfg.IsLocalMode()` is `true`, `sseState` is initialized to `"disabled"` regardless of `ControlPlaneURL`.
- `Start`: when `d.cfg.IsLocalMode()` is `true`:
  - `sseLoop`, `leaseLoop`, and remote `auditLoop` flushes are not started.
  - Startup log records `"mode", "local"` without warnings about Hub unavailability.
- Remote Hub helper methods (`ResolveActorFromControlPlane`, `postAdmission`, `lookupContextHints`, `checkHubUpdates`, `fetchContextPack`) short-circuit immediately in local mode without making HTTP calls.
- Unix socket listener and `Engine.Handle` policy gates (`PreTool`, `PostTool`, `BeforeTurn`, `SessionStart`, `Stop`, `Health`) operate normally.
