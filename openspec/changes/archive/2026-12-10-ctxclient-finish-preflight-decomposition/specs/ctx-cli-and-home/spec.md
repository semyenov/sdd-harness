## MODIFIED Requirements

### Requirement: Modular FinishChange Preflight Validation

`internal/ctxclient` SHALL encapsulate `FinishChange` preflight validation (`prepareFinishPreflight`) in `agent_ops_preflight.go` while preserving identical fail-closed checks for spec drift, merge conflicts, staged entries, and review snapshots.

#### Scenario: All existing ctxclient finish tests pass unchanged
- **GIVEN** `FinishChange` delegating preflight validation to `prepareFinishPreflight`
- **WHEN** `go test -race ./internal/ctxclient/...` is executed
- **THEN** all finish, snapshot, merge, and archive tests pass with zero regressions.
