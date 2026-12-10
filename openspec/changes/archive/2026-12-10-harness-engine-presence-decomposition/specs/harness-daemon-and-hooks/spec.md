## MODIFIED Requirements

### Requirement: Modular Harness Session Activity and Peer Presence Tracking

`internal/harness` SHALL isolate session ownership, busy-state transitions, and `peerPresence` LRU tracking into `engine_presence.go` while preserving identical concurrency safety and lease-dirty notifications.

#### Scenario: All existing harness engine and lease tests pass under -race
- **GIVEN** `Engine.Handle` delegating activity and presence updates to `engine_presence.go`
- **WHEN** `go test -race ./internal/harness/...` is executed
- **THEN** all engine, lease, peer presence, and race tests pass with zero regressions.
