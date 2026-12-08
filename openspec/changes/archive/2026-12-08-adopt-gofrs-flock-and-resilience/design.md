# Design: Переход на `gofrs/flock` и `cenkalti/backoff/v5`

## Architecture

- **`internal/gitops/merge_lock.go`**: `RepoMergeLock` оборачивает `*flock.Flock`; `AcquireRepoMergeLock` использует `context.WithTimeout` + `fl.TryLockContext(lockCtx, 25*time.Millisecond)` и записывает JSON-метаданные в файл блокировки. `Release()` вызывает `fl.Unlock()` без удаления файла.
- **`internal/openviking/resilience.go`**: `doWithPathBusyRetry` использует `backoff.Retry` из `github.com/cenkalti/backoff/v5` с `ExponentialBackOff{InitialInterval: baseDelay, RandomizationFactor: 0.25, Multiplier: 2}`, `backoff.WithMaxTries(uint(maxAttempts))` и `backoff.Permanent(err)` для ошибок, отличных от `409 path_busy`.

## Code Map

- `go.mod`, `go.sum` — зависимости `github.com/gofrs/flock` и `github.com/cenkalti/backoff/v5`.
- `internal/gitops/merge_lock.go` — реализация `RepoMergeLock` поверх `gofrs/flock`.
- `internal/openviking/resilience.go` — реализация `doWithPathBusyRetry` поверх `cenkalti/backoff/v5`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`
- `go test -race ./internal/gitops/... ./internal/ctxclient/... ./internal/openviking/...`
- `ctx agent spec validate --dir <wt> --change adopt-gofrs-flock-and-resilience`
