# Tasks: Decompose FinishChange Preflight in internal/ctxclient

- [x] 1. Extract `finishPreflightState`, `resolveFinishBoundTaskID`, and `prepareFinishPreflight` into `internal/ctxclient/agent_ops_preflight.go`.
- [x] 2. Update `FinishChange` in `internal/ctxclient/agent_ops.go` to delegate preflight validation to `prepareFinishPreflight`.
- [x] 3. Run `go vet ./...`, `go test -race ./internal/ctxclient/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
