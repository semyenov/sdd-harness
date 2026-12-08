---
wave: 4
depends_on: []
owned_paths:
  - go.mod
  - go.sum
  - internal/openviking/
---

# Proposal: Переход `internal/openviking` с самописного `circuitBreaker` на `sony/gobreaker/v2` (`adopt-gobreaker-openviking`)

## Why

В `internal/openviking/resilience.go` retry уже переведен на `cenkalti/backoff/v5`, но `circuitBreaker` (~80 строк мьютексов и half-open state machine) остается самописным. Переход на `github.com/sony/gobreaker/v2` (battle-tested Go generics circuit breaker) сокращает самописный код и унифицирует resilience-слой на стандартных библиотеках.

## What Changes

1. Добавить `github.com/sony/gobreaker/v2` в `go.mod` / `go.sum`.
2. Реализовать внутреннюю обертку `circuitBreaker` в `internal/openviking/resilience.go` поверх `*gobreaker.TwoStepCircuitBreaker[struct{}]` с сохранением `threshold` (consecutive failures), `cooldown` (`Timeout`), single-probe half-open (`MaxRequests: 1`) и точного разделения `recordSuccess` / `recordFailure` / `releaseProbe` (4xx/cancel не открывают breaker).
3. Прогнать весь набор тестов `go test -race -count=1 ./internal/openviking/...`.

## Boundaries & Constraints

- **Always:** 100% сохранение поведения circuit breaker (threshold, cooldown, single-probe half-open, 4xx/context.Canceled не учитываются как сбой OpenViking) и всех существующих тестов без ослабления; `cmd/harness-hook` остается stdlib-only.
- **Ask First:** изменение дефолтных порогов `threshold=3` или `cooldown=15s`.
- **Never:** не ломать существующие тесты `circuit_breaker` в `internal/openviking/`.

## Non-Goals

- Изменение публичного API `internal/openviking.Client`.
