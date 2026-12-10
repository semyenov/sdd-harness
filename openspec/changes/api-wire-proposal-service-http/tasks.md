# Tasks: api-wire-proposal-service-http

- [x] Author OpenSpec proposal, design, tasks, and `team-hub-and-auth` delta spec.
- [x] Refactor `POST /api/v1/proposals` in `internal/api/routes_proposals.go` to delegate to `service.NewProposalService(deps.Repo, deps.Repo, deps.Repo, deps.Scanner).CreateProposal(...)` while preserving repo scoping resolution and HTTP error status codes.
- [x] Run `go vet ./internal/api/... ./internal/service/...` and `go test -race ./internal/api/... ./internal/service/...`.
