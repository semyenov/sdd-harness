# Design: Fast Deterministic Tests

## 1. Parallelizing Safe Tests in `internal/ctxclient`
- `internal/ctxclient/testmain_test.go` already configures process-wide hermetic environment variables (`HOME`, `CTX_HOME`, `XDG_CONFIG_HOME`, `CONTROL_PLANE_URL`, etc.) before `m.Run()`.
- Moving constant git test identity defaults (`GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_SYSTEM=/dev/null`, `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME`, `GIT_COMMITTER_EMAIL`) into `TestMain` removes redundant per-test `t.Setenv(...)` calls from git repo test helpers (`initFinishTestRepo`, `initTempGitRepo`, etc.).
- Every test in `internal/ctxclient` that does not call `t.Setenv`, `t.Chdir`, or mutate shared package globals gets `t.Parallel()` at the start of the test function.
- Tests that still call `t.Setenv` (e.g., `auth_doctor_test.go`, `config_test.go`, `setup_test.go`, `token_test.go`, `c4_*_test.go`) remain sequential so Go's testing package never panics.

## 2. Deterministic `testing/synctest` Tests in `internal/harness`
- Go 1.26 provides `testing/synctest` (`synctest.Test(t, func(t *testing.T) { ... })`), which runs tests inside an isolated bubble with a fake clock that advances instantaneously when all goroutines in the bubble are durably blocked.
- We add `internal/harness/synctest_timers_test.go` covering:
  1. Remote lease TTL expiration in `Engine.SyncRemoteLeases` and `Engine.CheckAndClaimWorktreeLease`: a remote lease with a 5-minute TTL blocks another session before expiry and is automatically purged after `time.Sleep(5*time.Minute + time.Second)` inside `synctest.Test` in <1ms real time.
  2. Peer presence TTL expiration (`peerPresenceTTL = 10 * time.Minute`) in `Engine.PeerPresenceSnapshot`: a peer session is visible before 10 minutes and expires immediately after advancing the bubble clock past 10 minutes.
  3. Timer-driven wake/backoff loop (`time.NewTimer` + `synctest.Wait()`): verifies that a timer-gated worker waits durably until the exact fake-clock deadline and cancels cleanly on `ctx.Done()`.

## Verification
- `go test -race ./internal/ctxclient/... ./internal/harness/...`
- `go run ./cmd/ctx agent spec validate`
- `go run ./cmd/ctx agent arch check --dir .`
