# Proposal: Fast Deterministic Tests (t.Parallel in ctxclient and testing/synctest in harness)

## Context
Running `go test ./internal/ctxclient/...` sequentially takes ~38 seconds because many independent git/worktree and HTTP tests run one after another without `t.Parallel()`. Meanwhile, timer and TTL logic in `internal/harness` (remote lease expiration, peer presence TTL, and daemon timer loops) relies on wall-clock time, which either requires slow real sleeps or manual timestamp injection.

## Goal
1. Parallelize safe, isolated tests in `internal/ctxclient` using `t.Parallel()` without introducing data races or violating Go's `t.Parallel()` + `t.Setenv()` restriction.
2. Add deterministic `testing/synctest` (`synctest.Test`) tests in `internal/harness` for timer and TTL expiration logic (remote lease expiration, peer presence TTL expiration, and daemon timer wakeups) that execute instantaneously without real `time.Sleep`.

## Non-Goals
- Do not parallelize tests that mutate process-global environment variables (`t.Setenv`), working directory (`t.Chdir`), or shared mutable package state.
- Do not change production behavior in `internal/ctxclient` or `internal/harness`.
