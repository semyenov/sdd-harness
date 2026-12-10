# Design: Extract Session Activity and Peer Presence from Engine.Handle

## Architecture

Intra-package decomposition inside `package harness` (`internal/harness/`):
- `internal/harness/engine_presence.go`: defines `sessionActivitySnapshot`, `(*Engine).updateSessionActivityAndPresence(sess *SessionState, req hookwire.Request, now time.Time) sessionActivitySnapshot`, and `(*Engine).updatePeerPresenceLocked(sess *SessionState, req hookwire.Request, incomingHookSession string, now time.Time, renewThrottle time.Duration) bool`.
- `internal/harness/engine.go`: `Engine.Handle` calls `e.updateSessionActivityAndPresence(sess, req, now)` and triggers `e.cb.OnLeaseDirty()` if `leaseChanged`.

## Code Map

- `internal/harness/engine_presence.go`: new file (~125 LOC).
- `internal/harness/engine.go`: `Engine.Handle` reduced by ~100 LOC.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/harness/...`
- `ctx agent arch check --dir .`
- `ctx agent spec validate`

## Spec Change Log

## Review Triage Log
