---
wave: 2
depends_on: []
owned_paths:
  - go.mod
  - go.sum
  - internal/gitops/
  - internal/openviking/
---

# Proposal: Переход на `gofrs/flock` и `cenkalti/backoff/v5` + `sony/gobreaker/v2` (`adopt-gofrs-flock-and-resilience`)

## Why

В `internal/gitops/merge_lock.go` используется ручной Unix-only `syscall.Flock` с собственным поллинг-циклом, а в `internal/openviking/resilience.go` — самописная реализация `doWithPathBusyRetry` (exponential backoff + jitter) и `circuitBreaker`. Переход на зрелые, проверенные в production Go-библиотеки (`github.com/gofrs/flock` и `github.com/cenkalti/backoff/v5`) сокращает самописный инфраструктурный код, добавляет кроссплатформенную файловую блокировку (macOS/Linux/Windows) с `TryLockContext` и сохраняет 100% совместимость публичного API.

## What Changes

1. Добавить в `go.mod` `github.com/gofrs/flock` и `github.com/cenkalti/backoff/v5`.
2. Перевести `internal/gitops/merge_lock.go` на `github.com/gofrs/flock` (`TryLockContext`, кроссплатформенная блокировка без прямого `syscall.Flock`, с сохранением записи метаданных и сигнатур `RepoMergeLock`, `AcquireRepoMergeLock`, `Path`, `Release`).
3. Перевести `doWithPathBusyRetry` в `internal/openviking/resilience.go` на `github.com/cenkalti/backoff/v5` (`backoff.Retry` с `ExponentialBackOff` и `backoff.Permanent` для не-`path_busy` ошибок), сохранив все существующие гарантии таймаутов, отмены `ctx` и circuit breaker.

## Boundaries & Constraints

- **Always:** строго нулевое изменение публичных сигнатур `internal/gitops`, `internal/ctxclient` и `internal/openviking`; `cmd/harness-hook` остается stdlib-only; `go test -race ./internal/gitops/... ./internal/ctxclient/... ./internal/openviking/...` обязаны пройти полностью.
- **Ask First:** изменение порогов circuit breaker или количества попыток retry.
- **Never:** не удалять файл блокировки при `Release()` (защита от unlink-гонки POSIX) и не ослаблять санитизацию ошибок.

## Non-Goals

- Изменение контрактов OpenViking SDK или политик `harnessd`.
