# Capability: adopt-oapi-codegen-hubclient

## ADDED Requirements

### Requirement: Deterministic OpenAPI 3.0.3 export from Huma v2
The system SHALL export the CTX Hub Huma v2 OpenAPI specification as deterministic OpenAPI 3.0.3 JSON using Huma's `(*huma.OpenAPI).Downgrade()` without requiring a live PostgreSQL or OpenViking connection.

#### Scenario: Export via cmd/ctx-serve --dump-openapi without database env
- **GIVEN** no `DATABASE_URL` or `OPENVIKING_URL` environment variables are set
- **WHEN** `cmd/ctx-serve --dump-openapi` is executed
- **THEN** the command exits with status 0 and writes valid JSON with `"openapi": "3.0.3"` containing the registered `/api/v1/*` Huma operations to stdout

#### Scenario: OpenAPI snapshot drift detection
- **GIVEN** the committed `api/openapi.json` snapshot in the repository
- **WHEN** `go test -race ./internal/api -run TestExportOpenAPI` runs
- **THEN** the output of `api.ExportOpenAPI30("0.1.0")` matches `api/openapi.json` with no schema drift

### Requirement: Generated typed Go client in internal/hubclient
The system SHALL generate a typed Go HTTP client (`internal/hubclient/client_gen.go`) from `api/openapi.json` using `github.com/oapi-codegen/oapi-codegen/v2` via `make gen-hubclient`, accompanied by a thin wrapper (`internal/hubclient/client.go`) enforcing Bearer authentication, URL validation, caller timeout/no-redirect preservation, zero-PII/zero-secret hygiene, and raw `audit.v1` batch transport.

#### Scenario: Regenerate typed client deterministically
- **GIVEN** `api/openapi.json` and `internal/hubclient/oapi-codegen.yaml`
- **WHEN** `make gen-hubclient` is executed
- **THEN** `internal/hubclient/client_gen.go` is generated cleanly and compiles with `go vet ./internal/hubclient` and `go test -race ./internal/hubclient`

#### Scenario: Bearer auth, no-redirect, and zero-secret error handling
- **GIVEN** a `hubclient.Client` configured with a base URL, Bearer token, and custom `*http.Client` timeout
- **WHEN** a generated operation (such as `GetMeWithResponse`) or `PostAuditV1BatchRaw` is invoked against an HTTP test server
- **THEN** the request carries `Authorization: Bearer <token>`, honors the configured timeout and `http.ErrUseLastResponse` redirect policy, and never includes the raw token in returned errors

### Requirement: Leaf C3 architecture boundary for hubclient
The `hubclient` component SHALL be registered in `openspec/architecture.yaml` as a leaf component (`packages: [internal/hubclient]`) with zero intra-repo imports (including zero dependencies on `internal/harness` and `internal/gitops`), and SHALL be listed in `allowed_imports` of `harness` and `ctxclient`.

#### Scenario: Architecture fitness check passes with zero violations
- **GIVEN** `internal/hubclient` is registered in `openspec/architecture.yaml` and imported by `internal/harness`
- **WHEN** `ctx agent arch check --dir .` is executed
- **THEN** the check passes with `violations=0`

### Requirement: Pilot migration of internal/harness control-plane HTTP calls
`internal/harness` (`daemon.go`, `leases.go`, `audit_spool.go`) SHALL route its control-plane HTTP calls for actor identity (`GET /api/v1/me`), agent leases (`POST /api/v1/leases/heartbeat`, `GET /api/v1/leases`), admissions (`POST /api/v1/admissions`), search/hub updates/context pack (`GET /api/v1/search`, `GET /api/v1/specs`, `GET /api/v1/proposals`, `POST /api/v1/context/pack`), and `audit.v1` batch uploads (`POST /api/v1/audit/batch`) through `internal/hubclient` while preserving all existing authentication, identity header, timeout, fail-open/fail-closed, and zero-PII semantics.

#### Scenario: Daemon resolves actor identity and syncs leases via hubclient
- **GIVEN** a `harness.Daemon` configured with a control-plane URL and Bearer token
- **WHEN** `ResolveActorFromControlPlane` and `syncLeasesOnce` execute against a test CTX Hub server
- **THEN** `GET /api/v1/me`, `POST /api/v1/leases/heartbeat` (with `X-Executor-Kind`, `X-Agent-Kind`, `X-Agent-Session` headers), and `GET /api/v1/leases?active_only=true` succeed through `internal/hubclient` and update engine actor and remote lease state identically to before

#### Scenario: AuditSpool flushes audit.v1 batch via hubclient preserving exact ack validation
- **GIVEN** pending redacted events in `harness.AuditSpool`
- **WHEN** `AuditSpool.FlushOnce` uploads the batch via `hubclient.Client.PostAuditV1BatchRaw`
- **THEN** spooled event files are deleted only after HTTP 200 and exact `contracts.ValidateAuditV1Ack` verification, and retained on any mismatch or non-200 response
