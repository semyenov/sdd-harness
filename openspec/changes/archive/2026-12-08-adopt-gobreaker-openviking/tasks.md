# Tasks: adopt-gobreaker-openviking

- [x] 1. Подключить `github.com/sony/gobreaker/v2` в `go.mod` / `go.sum`
- [x] 2. Перевести `circuitBreaker` в `internal/openviking/resilience.go` (и вызовы в `client.go`) на `gobreaker.TwoStepCircuitBreaker`
- [x] 3. Прогнать `go build ./...`, `go vet ./...`, `go test -race -count=1 ./internal/openviking/...` и `ctx agent spec validate`
