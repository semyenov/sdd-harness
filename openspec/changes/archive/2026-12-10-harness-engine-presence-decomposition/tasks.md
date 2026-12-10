# Tasks: Extract Session Activity and Peer Presence from Engine.Handle

- [x] 1. Extract `sessionActivitySnapshot`, `updateSessionActivityAndPresence`, and `updatePeerPresenceLocked` into `internal/harness/engine_presence.go`.
- [x] 2. Update `Engine.Handle` in `internal/harness/engine.go` to delegate session activity and peer presence updates.
- [x] 3. Run `go vet ./...`, `go test -race ./internal/harness/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
