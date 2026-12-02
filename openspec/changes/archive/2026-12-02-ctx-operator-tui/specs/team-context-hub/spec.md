# Capability: team-context-hub

## ADDED Requirements

### Requirement: Proposal Rejection with Exact SHA-256 Concurrency Guard
The `control-plane` SHALL expose `POST /api/v1/proposals/{id}/reject` allowing an authenticated `admin` to reject a `pending` proposal only when `expected_sha256` matches the proposal's current `blob_sha256`, without publishing the proposal to `materials` or OpenViking `viking://resources/team/`.

#### Scenario: Admin rejects a pending proposal at exact SHA-256
- **GIVEN** a `pending` proposal exists with `id = P1` and `blob_sha256 = H1`
- **WHEN** an `admin` calls `POST /api/v1/proposals/P1/reject` with `expected_sha256 = H1` and an optional `reason`
- **THEN** `control-plane` transitions the proposal status to `rejected`, records `reviewed_by` and `reviewed_at`, publishes nothing to OpenViking or `materials`, and appends a `proposal.rejected` event to `events`

#### Scenario: Stale SHA-256 or non-admin proposal rejection is blocked
- **GIVEN** a `pending` proposal exists with `id = P1` and `blob_sha256 = H1`
- **WHEN** a `member` or `viewer` calls `POST /api/v1/proposals/P1/reject`, OR an `admin` supplies `expected_sha256 = H2`
- **THEN** `control-plane` returns HTTP `403 Forbidden` for non-admin callers or HTTP `409 Conflict` for a mismatched hash and leaves the proposal `pending`

### Requirement: Read Endpoints for Admissions and Redacted Hook Audit Telemetry
The `control-plane` SHALL expose `GET /api/v1/admissions` (filterable by `spec_id` and `limit`) and `GET /api/v1/audit` (filterable by `session_id`, `decision`, and `limit`) to authenticated actors (`admin`, `member`, `viewer`), returning deterministic verification records and redacted hook audit events ordered newest-first.

#### Scenario: Authenticated actor queries recent Stop-gate admissions
- **GIVEN** admissions have been recorded via `POST /api/v1/admissions` for specifications `spec-a` and `spec-b`
- **WHEN** an authenticated actor calls `GET /api/v1/admissions?spec_id=spec-a&limit=10`
- **THEN** `control-plane` returns HTTP `200 OK` with admissions for `spec-a` ordered by `created_at` descending including per-step check summaries

#### Scenario: Authenticated actor queries redacted hook audit telemetry
- **GIVEN** `harnessd` has uploaded redacted hook audit events via `POST /api/v1/audit/batch`
- **WHEN** an authenticated actor calls `GET /api/v1/audit?decision=deny&limit=50`
- **THEN** `control-plane` returns HTTP `200 OK` with matching redacted `AuditEvent` records (hashes, identifiers, paths, decisions, and reasons only) ordered by `occurred_at` descending
