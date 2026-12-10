# Proposal: Extract Session Activity and Peer Presence from Engine.Handle

## Why

`Engine.Handle` in `internal/harness/engine.go` is 307 lines long, with >105 lines dedicated to inline session ownership, busy-state transitions, lease renewal throttling, and `peerPresence` LRU eviction under `e.mu.Lock()`. Extracting this bookkeeping into `internal/harness/engine_presence.go` makes `Engine.Handle` easier to read and audit on the `<25 ms` hook hot path.

## What Changes

1. Extract `updateSessionActivityAndPresence` and `updatePeerPresenceLocked` into `internal/harness/engine_presence.go`.
2. Update `Engine.Handle` in `internal/harness/engine.go` to delegate session/presence updates with 100% identical locking, lease-dirty signaling, and LRU eviction semantics.

## Boundaries & Constraints

- **Always:**
  - Preserve 100% identical mutex locking, lease-dirty callbacks, `peerPresence` 128-entry LRU eviction, and `<25 ms` hook latency budget.
  - Pure Go 1.26+, zero C3 violations.
  - Pass `go vet ./...`, `go test -race ./internal/harness/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
- **Ask First:**
  - Any change to session ownership rules, `preToolRenewThrottle`, or `PeerPresence` fields.
- **Never:**
  - Weaken, skip, or delete any existing harness tests.

## Non-Goals

- Changing hook dispatch semantics or audit spooling.
