# Tasks: Treat 409 ResourceBusyError in EnsureDirectoryIndex as Benign

- [x] 1. Add `isDirectoryIndexBusyConflict` handling in `Client.EnsureDirectoryIndex` (`internal/openviking/batch.go`).
- [x] 2. Add unit test `TestEnsureDirectoryIndex_Ignores409ResourceBusy` in `internal/openviking/batch_test.go`.
- [x] 3. Run `go vet ./...`, `go test -race ./internal/openviking/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
