# Tasks: wire-layered-contextpack-and-adr-sync

- [x] Create OpenSpec artifacts (`proposal.md`, `design.md`, `tasks.md`, `specs/context-pack/spec.md`)
- [x] Wire `TrustLevel`, `ProjectID` filtering, `openviking.ExtractRepoFromPath`, `FilterAndRankCandidates`, `ApplyLayeredBudget`, and `ListADRs` into `internal/contextpack/`
- [x] Wire `internal/adrparser` and `ADRStore.UpsertADR` into `internal/sources/git/sync.go`
- [x] Fix `sdd_propose_note`, `decisionMatchesRepo`, `sdd_get_context_pack`, and `sdd_search_context` in `internal/mcp/server.go`
- [x] Add unit tests covering all new scenarios in `internal/contextpack/`, `internal/sources/git/`, and `internal/mcp/`
- [x] Run `go vet` and `go test -race` on all modified packages
