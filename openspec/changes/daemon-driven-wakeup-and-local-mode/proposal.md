# Proposal: Daemon-Driven Wakeup and Local Mode

## Problem

1. **Delayed delivery of human ActionPage verdicts during active turns**: When a human responds to an `ActionPage` (either via CTX Hub SSE `action_page.responded` or via direct daemon verdict registration), the unread decision is only surfaced on `BeforeTurn`. If an agent is mid-turn executing tools (`PreTool`/`PostTool`) or preparing to finish (`Stop`), it does not receive the verdict until the next user prompt.
2. **No explicit first-class local mode in `harnessd`**: When running `harnessd` locally without a CTX Hub (or when a stale `ControlPlaneURL` is present in config), the daemon attempts to connect to CTX Hub SSE, lease sync, and audit spool flush endpoints, emitting noisy reconnection warnings instead of cleanly operating as a local policy-gate daemon.

## Solution

1. **Daemon-Driven Wakeup (`RecordPageDecision`)**:
   - Store unread `ActionPage` verdicts (`PendingPageDecisions`) in `SessionBinding`.
   - Expose `RecordPageDecision` on `Engine` and `Daemon`, and populate it when `EventActionPageResponded` is applied.
   - On the next hook invocation (`SessionStart`, `BeforeTurn`, `PreTool`, `PostTool`, `Stop`), drain unread verdicts into `hookwire.Response.InjectContext` (mapped to `additionalContext` by hook adapters) and mark them delivered so subsequent hook calls do not repeat them.
2. **First-class `LocalMode`**:
   - Add `LocalMode bool` and `Mode string` (with `IsLocalMode()` matching `LocalMode == true || strings.EqualFold(Mode, "local")`) to `DaemonConfig`.
   - In local mode, `Daemon` skips CTX Hub SSE, lease sync, and remote audit spool flush loops, never makes outbound Hub HTTP calls, emits no Hub-unavailability warnings, and continues serving all local policy gates over its Unix socket.

## Scope

- `openspec/changes/daemon-driven-wakeup-and-local-mode/`
- `internal/harness/` (daemon config/loops, engine session state & hook delivery, wake decision helpers, and unit tests)
