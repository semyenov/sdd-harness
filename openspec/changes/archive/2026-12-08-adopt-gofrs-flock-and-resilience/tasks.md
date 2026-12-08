# Tasks: adopt-gofrs-flock-and-resilience

- [x] 1. Подключить `github.com/gofrs/flock` и `github.com/cenkalti/backoff/v5` в `go.mod` / `go.sum`
- [x] 2. Перевести `internal/gitops/merge_lock.go` на `gofrs/flock` и `doWithPathBusyRetry` в `internal/openviking/resilience.go` на `cenkalti/backoff/v5`
- [x] 3. Прогнать `go build ./...`, `go vet ./...`, `go test -race ./internal/gitops/... ./internal/ctxclient/... ./internal/openviking/...` и `ctx agent spec validate`
