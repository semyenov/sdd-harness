# Tasks: Fix OpenViking BatchWrite DeferProcessing with Tags

- [x] 1. Set `DeferProcessing: false` in `Client.BatchPutResources` (`internal/openviking/batch.go`).
- [x] 2. Add a unit test in `internal/openviking/batch_busy_test.go` verifying `defer_processing` is false when `BatchPutResources` sends tagged operations.
- [x] 3. Run `go vet ./...`, `go test -race ./internal/openviking/...`, `ctx agent spec validate`, and `ctx agent arch check --dir .`.
