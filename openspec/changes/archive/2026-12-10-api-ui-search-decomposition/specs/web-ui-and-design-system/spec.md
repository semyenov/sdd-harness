## MODIFIED Requirements

### Requirement: Modular UI Global Search Handler

`internal/api/ui_search.go` SHALL separate route registration (`registerUISearchRoutes`), parameter normalization (`normalizeUISearchParams`), and top-priority inbox resolution (`resolveNextInboxSearchItem`) while preserving identical `/api/v1/ui/search` behavior.

#### Scenario: Existing UI search and Cmd+K tests pass unchanged
- **GIVEN** the decomposed handlers in `internal/api/ui_search.go`
- **WHEN** `go test -race ./internal/api -run Search` is executed
- **THEN** all UI search, ACL, repo-scoping, and semantic search tests pass with zero regressions.
