# Design: `sony/gobreaker/v2` в `internal/openviking`

## Architecture

- `circuitBreaker` в `internal/openviking/resilience.go` оборачивает `*gobreaker.TwoStepCircuitBreaker[struct{}]` (или `gobreaker.Settings{Name: "openviking", MaxRequests: 1, Timeout: cooldown, ReadyToTrip: func(c gobreaker.Counts) bool { return int(c.ConsecutiveFailures) >= threshold }}`).
- `allow()` вызывает `cb.Allow()` и возвращает `(done func(bool), ok bool)` — или хранит callback в защищенной стеке/возвращает `done` в `doSDKCall`/`doSDKWriteRetry` и `Relations`, чтобы `TwoStepCircuitBreaker` точно управлял single-probe half-open!

## Code Map

- `go.mod`, `go.sum` — зависимость `github.com/sony/gobreaker/v2`.
- `internal/openviking/resilience.go` — `circuitBreaker` на базе `gobreaker.TwoStepCircuitBreaker`.
- `internal/openviking/client.go` — обновление вызовов `c.breaker` в `Health` / `Relations` (если меняется внутренняя сигнатура `allow()`).

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`, `go test -race -count=1 ./internal/openviking/...`
- `ctx agent spec validate --dir <wt> --change adopt-gobreaker-openviking`
