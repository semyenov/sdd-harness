# team-hub-and-auth Specification Delta

## MODIFIED Requirements

### Requirement: MCP proposal submission delegates to ProposalService
The MCP `sdd_propose_note` tool handler SHALL delegate proposal validation, RBAC enforcement, fail-closed secret scanning, PII redaction, persistence, audit logging, and event publication to `internal/service.ProposalService` while preserving MCP response fields and executor context.

#### Scenario: MCP proposal submission succeeds via ProposalService
- **WHEN** an authenticated member invokes `sdd_propose_note` with a valid title, body, and optional `repo_id`
- **THEN** `ProposalService.CreateProposal` validates, redacts PII, persists the pending proposal, records an audit event, and appends a `proposal.created` event
- **AND** the MCP tool returns the proposal ID, repo ID, pending status, and SHA-256 digest

#### Scenario: MCP proposal submission rejects secrets fail-closed via ProposalService
- **WHEN** an authenticated member invokes `sdd_propose_note` with a secret in title or body, or with a nil scanner
- **THEN** `ProposalService.CreateProposal` rejects the request fail-closed and no proposal is persisted

### Requirement: Project task ensure endpoint accepts optional repo_id
`PUT /api/v1/projects/{project}/tickets/{ticket}` SHALL accept an optional `repo_id` string in its JSON request body without failing schema validation.

#### Scenario: Team task ensure request includes repo_id in body
- **WHEN** a client sends `PUT /api/v1/projects/{project}/tickets/{ticket}` with `title` and `repo_id` in the JSON body
- **THEN** the API accepts the request with HTTP 200 and returns the resolved task identity instead of HTTP 422
