# Design: Harness Auto Subagent Lease, Page Wait Hint, and Audit Spool 403 Fix

## Architecture Overview

This change spans three cohesive areas in `internal/harness`, `internal/ctxclient`, `cmd/ctx`, and (if needed for diagnostics/auth) `internal/api`:

1. **Asynchronous `agent_lease` lifecycle in `ctx hook` -> `ctx daemon`**
2. **Mechanical `ctx agent page wait` hint after `page create` / `checkpoint create`**
3. **`audit.v1` spool flush `HTTP 403` diagnosis, fix, and integration test**

All configuration values (Hub URL, token, actor ID, agent kind, session ID, worktree key, heartbeat interval, lease TTL) are resolved dynamically from runtime context, environment, `.ctx/session.json`, and daemon config -- zero hardcoded values.

---

## 1. Asynchronous `agent_lease` Auto-Registration and Renewal

### Data Flow

```
Agent tool / lifecycle event
  -> ctx hook (fast-path <25 ms, local Unix socket to ctx daemon)
  -> harness.Engine.Handle(ctx, hookwire.Request)
       - SessionStart: enqueue async lease upsert (state=active)
       - PreToolUse:   enqueue async lease renew + activity summary (throttled/coalesced)
       - Stop:         enqueue async lease release / idle transition
  -> Daemon lease worker goroutine (non-blocking bounded channel / coalescing queue)
       -> hubclient HTTP upsert/release to CTX Hub
```

### Key Design Decisions

- **Strict `<25 ms` hook fast-path:** `Engine.Handle` MUST NOT wait for any remote HTTP call to CTX Hub. Lease updates are pushed into a non-blocking in-memory coalescing queue owned by `Daemon` (e.g., keyed by `worktree_key` + `session_id`, latest state wins). If the queue is full or Hub is unreachable, the hook still returns within `<25 ms`.
- **Dynamic identity and worktree resolution:**
  - `worktree_key` is derived via `WorktreeLogicalKey` (`<repo>/<branch-or-dir>`) using fast `.git/HEAD` reads (`readGitBranchFast`), never spawning slow subprocesses on the hot path.
  - `actor_id`, `agent_kind`, `session_id`, `task_id`, and `phase` are resolved from `hookwire.Request` and `SessionBinding` (populated from `.ctx/session.json` and daemon config).
- **Heartbeat throttling on `PreToolUse`:**
  - `SessionStart` immediately schedules a lease registration/upsert.
  - `PreToolUse` updates the in-memory `ActivitySummary` and schedules a heartbeat only if no heartbeat has been sent for that `(worktree_key, session_id)` within the configured renewal interval (or when `phase` / `task_id` changes).
  - `Stop` schedules a lease release (or `idle` transition) so finished subagents do not hold stale active leases.
- **Graceful degradation:** If `controlPlaneURL` or auth token is not configured (offline/local mode), the lease worker is a no-op and does not log noisy errors.

---

## 2. Mechanical `ctx agent page wait` Hint

### Trigger Points

When an agent executes `ctx agent page create` or `ctx agent checkpoint create` (without `--wait`):

1. **CLI output (`cmd/ctx`):** When `ctx agent page create` or `ctx agent checkpoint create` succeeds and returns a page UUID (and `--wait` was not passed), the CLI output includes a clear next-step hint line:
   `Next: ctx agent page wait --id <uuid> --timeout 2h`
   (while preserving machine-readable `--json` output contract so JSON parsers are not broken).
2. **`PostToolUse` hook (`internal/harness`):** When `Engine.Handle` processes a `PostToolUse` event for a shell/command tool invocation matching `ctx agent page create` or `ctx agent checkpoint create` (without `--wait`) and a valid page UUID is present in the tool output or tool metadata, `PostToolUse` injects a concise `InjectContext` hint:
   `ctx agent page wait --id <uuid> --timeout 2h`

### Constraints

- Must not emit the hint if `--wait` was already passed to `checkpoint create` / `page create`.
- Must not emit the hint if the command failed or no valid UUID was produced.
- Must not break `--json` stdout formatting in CLI commands.

---

## 3. Diagnosis and Fix of `HTTP 403` on `audit.v1` Spool Flush

### Root Cause Analysis

In `internal/api`, `POST /api/v1/audit/batches` (`audit.v1`) returns `HTTP 403 Forbidden` when:
1. The authenticated token belongs to a `viewer` role (read-only).
2. The `producer_id` in the batch is already registered to a different `actor_id` (e.g., after switching tokens/users on the same machine while reusing the persisted `producer_id` file in `stateDir`).
3. The `producer_id` has been revoked on the server.
4. Request headers/auth context sent by `hubclient.PostAuditV1BatchRaw` do not satisfy the server's auth/CSRF/actor checks.

### Fix Design

1. **Root-cause fix in `ctx daemon` / `AuditSpool` / `hubclient`:**
   - Ensure `hubclient.PostAuditV1BatchRaw` sends the exact required auth and identity headers expected by `POST /api/v1/audit/batches` (matching `ctxclient` / `hubclient` conventions, including `Authorization: Bearer ...` and executor/agent headers without triggering browser CSRF checks).
   - Ensure `ctx daemon` binds or rotates `producer_id` per authenticated actor (or handles actor-mismatch `403` safely by diagnosing the server's structured error body without leaking secrets).
   - Preserve exact-match `audit.v1` acknowledgement semantics: spooled files are deleted ONLY after a valid `200 OK` ack matching `producer_id`, `batch_id`, and all `(event_id, payload_hash)` pairs.
2. **Structured diagnostics (no secrets/PII):**
   - When `FlushOnce` receives a non-200 status (specifically `HTTP 403`), parse the server error response (e.g. RFC 9457 / Huma `detail` / `title` field) and include the sanitized reason and `producer_id` in the error/log message.
   - Never log raw bearer tokens, raw request payloads, or PII.
3. **Integration test:**
   - Add an integration test exercising `ctx daemon` + `AuditSpool.FlushOnce` against a real `internal/api` server handler (with authenticated member/agent token), verifying:
     - Normal spool flush succeeds with `HTTP 200` and drains spooled files after exact ack validation.
     - `HTTP 403` rejection (e.g. wrong actor / viewer / revoked producer) surfaces structured diagnostic context without leaking the bearer token and retains unacknowledged spool files.

---

## Security and Verification

- No raw PII, tokens, or model prompts in logs or `audit_events`.
- Hermetic tests using `t.TempDir()`, `CTX_HOME`, `HOME`, and `httptest.NewServer`.
- Verification commands: `make check`, `ctx agent spec validate`, `ctx agent arch check --dir .`.
