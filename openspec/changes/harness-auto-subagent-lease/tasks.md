# Tasks: harness-auto-subagent-lease

## 1. Async `agent_lease` Auto-Registration and Renewal
- [ ] 1.1 Add a non-blocking coalescing lease worker queue to `ctx daemon` (`internal/harness/daemon.go`, `internal/harness/leases.go`) that sends `agent_lease` upsert/heartbeat/release requests asynchronously via `hubclient`.
- [ ] 1.2 Wire `SessionStart`, `PreToolUse`, and `Stop` in `harness.Engine` (`internal/harness/engine.go`, `internal/harness/engine_guidance.go`) to enqueue lease registration, throttled heartbeat renewal with activity summary, and lease release without blocking the hook response.
- [ ] 1.3 Add unit and latency-budget tests verifying `<25 ms` hook fast-path even when CTX Hub is slow or unreachable, plus coalescing/throttling behavior on repeated `PreToolUse` events.

## 2. Mechanical `ctx agent page wait` Hint
- [ ] 2.1 Update `ctx agent page create` and `ctx agent checkpoint create` CLI text output (`cmd/ctx/`) to print `ctx agent page wait --id <uuid> --timeout 2h` when a page is created without `--wait` (keeping `--json` output untouched).
- [ ] 2.2 Add `PostToolUse` detection in `internal/harness` so shell invocations of `ctx agent page create` or `ctx agent checkpoint create` (without `--wait`) that output a page UUID inject a `ctx agent page wait --id <uuid> --timeout 2h` hint into `InjectContext`.
- [ ] 2.3 Add hermetic unit tests for both CLI output and `PostToolUse` hook hint injection (including negative cases: `--wait` flag present, command failure, `--json` mode).

## 3. Diagnose and Fix `HTTP 403` on `audit.v1` Spool Flush
- [ ] 3.1 Audit `hubclient.PostAuditV1BatchRaw`, `AuditSpool.FlushOnce`, and `POST /api/v1/audit/batches` to fix the root cause of `HTTP 403` during `ctx daemon` spool flush (auth/identity headers, producer ownership/actor binding).
- [ ] 3.2 Parse and surface sanitized server error detail on `HTTP 403` in `AuditSpool.FlushOnce` and `ctx daemon` logs without logging tokens, PII, or raw payloads.
- [ ] 3.3 Add an end-to-end integration test covering `ctx daemon` + `AuditSpool.FlushOnce` against the real `audit.v1` API handler for both `HTTP 200` ack drain and `HTTP 403` diagnostic retention.

## 4. Verification
- [ ] 4.1 Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`.
- [ ] 4.2 Verify all new tests are hermetic (`t.TempDir()`, `CTX_HOME`/`HOME`) and touch neither `~/.ctx` nor host `.worktrees/`.
