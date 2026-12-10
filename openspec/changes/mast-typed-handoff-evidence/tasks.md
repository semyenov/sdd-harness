# Tasks: MAST Typed Handoff Protocol & Evidence Refs

- [x] Author OpenSpec change `openspec/changes/mast-typed-handoff-evidence/` (`proposal.md`, `design.md`, `tasks.md`, `specs/typed-handoff/spec.md`)
- [x] Implement `EvidenceRef`, `TypedHandoffPayload`, and `ValidateTypedHandoff` in `internal/contracts/handoff_evidence.go`
- [x] Add unit tests covering all scenarios in `internal/contracts/handoff_evidence_test.go`
- [x] Verify with `go test -race ./internal/contracts/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`
