## MODIFIED Requirements

### Requirement: Modular ContextPack Assembly Pipeline

`internal/contextpack` SHALL decompose `Assemble` into focused stage helpers while preserving identical scoring, deduplication, budget enforcement, and U-shaped ordering.

#### Scenario: All existing ContextPack tests pass unchanged
- **GIVEN** the decomposed `pack.go` and `pack_stages.go` in `internal/contextpack/`
- **WHEN** `go test -race ./internal/contextpack/...` is executed
- **THEN** all unit, U-shaped packing, and BM25/OpenViking fallback tests pass with zero regressions.
