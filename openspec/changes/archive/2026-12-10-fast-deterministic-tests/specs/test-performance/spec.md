# Spec: Test Performance and Deterministic Timers

## ADDED Requirements

### Requirement: Parallel execution of isolated ctxclient tests
Safe, independent unit and git-worktree tests in `internal/ctxclient` MUST call `t.Parallel()` while keeping tests that call `t.Setenv` or mutate process-global state sequential.

#### Scenario: Parallel ctxclient test suite passes under race detector
- **GIVEN** `internal/ctxclient` tests that operate on isolated `t.TempDir()` directories and `httptest.Server` instances without per-test `t.Setenv` or `t.Chdir`
- **WHEN** `go test -race -count=1 ./internal/ctxclient/...` is executed
- **THEN** all parallel and sequential tests pass with zero data races and total package wall-clock time is significantly reduced compared to sequential execution

### Requirement: Deterministic synctest coverage for harness TTL and timer logic
Timer- and TTL-based expiration logic in `internal/harness` MUST have deterministic `testing/synctest` (`synctest.Test`) tests that advance virtual time without real wall-clock sleeps.

#### Scenario: Remote lease TTL expires deterministically under synctest
- **GIVEN** an `Engine` inside `synctest.Test` with a remote lease whose `ExpiresAt` is 5 minutes in the future
- **WHEN** virtual time advances past 5 minutes via `time.Sleep` and `SyncRemoteLeases` runs
- **THEN** the expired remote lease is dropped and no longer blocks worktree lease claims, completing in negligible real time

#### Scenario: Peer presence TTL expires deterministically under synctest
- **GIVEN** an `Engine` inside `synctest.Test` with a peer presence entry recorded at `time.Now()`
- **WHEN** virtual time advances past `peerPresenceTTL` (10 minutes) via `time.Sleep`
- **THEN** `PeerPresenceSnapshot` no longer returns the expired peer session

#### Scenario: Timer-gated daemon loop wakes at exact virtual deadline and cancels cleanly
- **GIVEN** a goroutine waiting on `time.NewTimer` inside `synctest.Test`
- **WHEN** `synctest.Wait()` confirms durable blocking and virtual time advances to the timer deadline
- **THEN** the timer fires deterministically without real wall-clock delay and exits cleanly on context cancellation
