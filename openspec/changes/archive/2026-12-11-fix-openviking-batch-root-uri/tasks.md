# Tasks: Fix OpenViking BatchWrite root_uri Resolution

- [x] 1. Group operations by subdirectory root in `Client.BatchPutResources` (`internal/openviking/batch.go`) when `rootURI == "viking://resources"`, and ensure the root directory exists before `sdk.BatchWrite`.
- [x] 2. Update unit tests in `internal/openviking/batch_busy_test.go` to verify `root_uri` resolution and directory creation.
- [x] 3. Run `go vet ./...`, `go test -race ./internal/openviking/...`, `ctx agent spec validate`, and `ctx agent arch check --dir .`.
