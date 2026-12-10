# Proposal: Harness Auto Subagent Lease, Page Wait Hint, and Audit Spool 403 Fix

- Change ID: `harness-auto-subagent-lease`
- Task UUID: `c9c7e126-8a3a-4481-bf34-38e25d668e15`
- Proposal ID: `9eb2c0a4-867f-4b52-a27f-9a7b21cb6759`

## Problem Statement

1. **Missing automatic subagent lease registration and renewal in hooks.**
   When an agent or subagent starts a session or executes tool calls in a worktree, `ctx hook` (`SessionStart`, `PreToolUse`, `Stop`) does not mechanically register, renew, or release `agent_lease` records in CTX Hub via `ctx daemon`. As a result, subagents working in parallel worktrees can remain invisible in the Team Hub presence/lease view, fail to renew expiring leases during long turns, or leave stale leases behind after `Stop`. At the same time, `ctx hook` has a strict `<25 ms` fast-path latency budget before Kong parsing and must never block on synchronous network I/O to CTX Hub.

2. **Missing mechanical wait hint after creating an Action Page or Checkpoint.**
   After an agent runs `ctx agent page create` or `ctx agent checkpoint create`, it is expected to wait for human resolution using `ctx agent page wait --id <uuid> --timeout 2h` instead of polling in a loop or proceeding without approval. Currently there is no mechanical reminder in `PostToolUse` (or CLI output) emitting the exact `ctx agent page wait --id <uuid> --timeout 2h` command for the newly created page UUID.

3. **Persistent `HTTP 403` errors on `audit.v1` spool flush in `ctx daemon`.**
   `ctx daemon` periodically flushes locally spooled `audit.v1` batches via `AuditSpool.FlushOnce` (`internal/harness/audit_spool.go`). When the server rejects a batch with `HTTP 403` (for example due to actor/producer ownership mismatch, revoked producer, insufficient role, or stale/missing auth credentials), `FlushOnce` currently logs only `audit.v1 batch rejected with HTTP 403` without diagnostic context and retries the same failing batch indefinitely in a backoff loop without recovery or actionable error reporting.

## Goals

- Implement mechanical, asynchronous `agent_lease` auto-registration, heartbeat renewal, and release triggered by `ctx hook` (`SessionStart`, `PreToolUse`, `Stop`) through `ctx daemon`, strictly preserving the `<25 ms` hook fast-path budget without hardcoded paths, actor IDs, or URLs.
- Emit a mechanical `ctx agent page wait --id <uuid> --timeout 2h` hint after `ctx agent page create` and `ctx agent checkpoint create` (in `PostToolUse` hook guidance and/or CLI output) whenever a page UUID is created without `--wait`.
- Diagnose and fix `HTTP 403` failures on `audit.v1` spool flush in `ctx daemon`, surface structured non-secret diagnostic metadata (status code, error reason, producer_id hash/id, never raw tokens or PII), handle non-retryable 403 conditions cleanly, and cover the end-to-end flow with an integration test.

## Non-Goals

- Changing the PostgreSQL schema for `agent_leases` or `audit_events` unless strictly required by the `audit.v1` 403 fix.
- Adding synchronous HTTP calls inside `ctx hook` fast-path.
- Logging raw bearer tokens, PII, or prompt contents in daemon logs or audit records.

## Risks and Mitigations

- **Hook latency regression:** Synchronous network calls in `ctx hook` would violate the `<25 ms` budget. Mitigation: `ctx hook` only communicates with local `ctx daemon` over Unix socket (or fire-and-forget enqueue inside `Engine`), while `ctx daemon` performs all Hub HTTP lease upserts/heartbeats asynchronously in a background worker with coalescing and rate limiting.
- **Lease churn on high-frequency `PreToolUse`:** Renewing on every tool call could flood CTX Hub. Mitigation: coalesce and throttle lease heartbeats per `(worktree_key, session_id)` inside `ctx daemon` (e.g., refresh only when activity changes or a configurable minimum interval has elapsed).
- **Silent audit loss on 403:** Dropping audit batches blindly on 403 could lose compliance telemetry. Mitigation: distinguish transient/recoverable auth mismatches from permanently rejected producer states, log structured diagnostics without secrets, and validate the fix with an integration test against `ctx-serve` / `httptest` server.
