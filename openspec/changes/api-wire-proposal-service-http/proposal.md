# Change: Wire ProposalService into HTTP POST /api/v1/proposals

## Why

`POST /api/v1/proposals` in `internal/api/routes_proposals.go` currently duplicates secret scanning, PII redaction, proposal creation, audit logging, and event stream publication inline instead of delegating to `service.ProposalService`. Wiring the HTTP handler through `service.NewProposalService` unifies proposal creation governance across HTTP API and MCP entrypoints.

## What Changes

- Delegate `POST /api/v1/proposals` in `internal/api/routes_proposals.go` to `service.NewProposalService(deps.Repo, deps.Repo, deps.Repo, deps.Scanner).CreateProposal(...)`.
- Preserve existing repo scoping resolution (`resolveProposalRepoName`, including `validateRegisteredRepo` and `lookupSpecRepoName`) and executor context propagation (`store.WithProposalExecutor`).
- Map `service.ProposalService` sentinel errors (`ErrScannerUnavailable`, `ErrForbidden`, `ErrSecretDetected`, `ErrInvalidInput`) and `store.ErrNotFound` to the existing HTTP status codes (503, 403, 422, 404, 500).

## Impact

- Affected specs: `team-hub-and-auth`
- Affected code: `internal/api/routes_proposals.go`
