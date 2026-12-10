## MODIFIED Requirements

### Requirement: Proposal creation via HTTP API delegates to ProposalService
`POST /api/v1/proposals` SHALL delegate proposal validation, fail-closed secret scanning, PII redaction, persistence, audit logging, and event publication to `service.ProposalService.CreateProposal`, while preserving repository scoping resolution and HTTP status code contracts.

#### Scenario: Developer submits a valid proposal via HTTP
- **WHEN** an authenticated non-viewer actor sends `POST /api/v1/proposals` with valid title, body, and repository/spec/task scope
- **THEN** the handler resolves the repository scope via `resolveProposalRepoName` and delegates creation to `service.ProposalService.CreateProposal`
- **AND** returns HTTP 200 with the created `ProposalRecord`

#### Scenario: Proposal containing a secret is rejected fail-closed
- **WHEN** an actor sends `POST /api/v1/proposals` with a secret in the title or body
- **THEN** `ProposalService.CreateProposal` returns `service.ErrSecretDetected`
- **AND** the HTTP handler responds with HTTP 422 Unprocessable Entity

#### Scenario: Unauthorized actor or unavailable scanner is rejected
- **WHEN** a viewer actor sends `POST /api/v1/proposals` or the secret scanner is unavailable
- **THEN** `ProposalService.CreateProposal` returns `service.ErrForbidden` (mapped to HTTP 403) or `service.ErrScannerUnavailable` (mapped to HTTP 503)
