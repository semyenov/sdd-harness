## ADDED Requirements

### Requirement: Fast triage navigation and inline decisions for proposals

The `/proposals` list and `/proposals/{id}` detail page SHALL support direct navigation into decision-making and inline approval/rejection for `pending` proposals without requiring an intermediate action page creation step.

#### Scenario: Pending proposal title in /proposals links directly to open decision page
- **WHEN** an authenticated user views `/proposals` and a `pending` proposal has an open approval action page `/pages/{page_id}`
- **THEN** the proposal title link points directly to `/pages/{page_id}`.

#### Scenario: Pending proposal title in /proposals links to inline decision anchor when no action page exists
- **WHEN** an authenticated user views `/proposals` and a `pending` proposal does not have an open approval action page
- **THEN** the proposal title link points to `/proposals/{id}#decision`.

#### Scenario: Approved or rejected proposal title in /proposals links to detail page
- **WHEN** an authenticated user views `/proposals` and a proposal has status `approved` or `rejected`
- **THEN** the proposal title link points to `/proposals/{id}`.

#### Scenario: Inline approve from /proposals or /proposals/{id} succeeds with valid CSRF and SHA-256
- **WHEN** an admin with a valid cookie session submits `POST /proposals/{id}/approve` with matching `csrf_token` and `blob_sha256`
- **THEN** the server approves the proposal via `approveProposalCore` and redirects (`303 See Other`) to the requested safe local `/proposals` or `/proposals/{id}` URL.

#### Scenario: Inline reject from /proposals/{id} succeeds with valid CSRF and SHA-256
- **WHEN** an admin with a valid cookie session submits `POST /proposals/{id}/reject` with matching `csrf_token`, `blob_sha256`, and optional `reason`
- **THEN** the server rejects the proposal via `rejectProposalCore` and redirects (`303 See Other`) to `/proposals/{id}`.

#### Scenario: Inline approve rejects mismatched SHA-256 or invalid CSRF
- **WHEN** a client submits `POST /proposals/{id}/approve` with an invalid `csrf_token` or mismatched `blob_sha256`
- **THEN** the server returns `403 Forbidden` for invalid CSRF or `409 Conflict` for mismatched `blob_sha256` and leaves the proposal unchanged.
