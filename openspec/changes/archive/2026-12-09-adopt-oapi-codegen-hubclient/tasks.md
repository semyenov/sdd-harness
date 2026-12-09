# Tasks: adopt-oapi-codegen-hubclient

## Phase 1: OpenAPI Export and Codegen Setup

- [x] **1.1 Add deterministic OpenAPI 3.0.3 export via Huma Downgrade**
  - Create `internal/api/openapi_export.go` (`ExportOpenAPI30`) using `NewRouter(Dependencies{Version: version})` and `humaAPI.OpenAPI().Downgrade()`.
  - Add `--dump-openapi` handling in `cmd/ctx-serve/main.go` before `env.Parse(&cfg)` so export requires no PostgreSQL or OpenViking configuration.
  - Generate `api/openapi.json` and add `internal/api/openapi_export_test.go` verifying OpenAPI 3.0.3 validity and drift against `api/openapi.json`.
  - Verify: `go test -race ./internal/api -run TestExportOpenAPI`

- [x] **1.2 Configure oapi-codegen/v2 and generate `internal/hubclient`**
  - Add `github.com/oapi-codegen/oapi-codegen/v2` (and runtime dependency if needed) to `go.mod` / `go.sum`.
  - Create `internal/hubclient/oapi-codegen.yaml`, `internal/hubclient/generate.go`, and `Makefile` target `gen-hubclient`.
  - Run `make gen-hubclient` to produce `internal/hubclient/client_gen.go`.
  - Implement thin wrapper `internal/hubclient/client.go` (URL validation, Bearer auth editor, default no-redirect `*http.Client`, agent identity header editor, and `PostAuditV1BatchRaw`) and tests in `internal/hubclient/client_test.go`.
  - Verify: `go test -race ./internal/hubclient`

## Phase 2: Architecture Registration and Pilot Migration

- [x] **2.1 Register `hubclient` leaf component in `openspec/architecture.yaml`**
  - Add component `hubclient` (`packages: [internal/hubclient]`) with no `allowed_imports` (zero dependencies on `internal/harness`, `internal/gitops`, or other internal packages).
  - Add `hubclient` to `allowed_imports` of `harness` and `ctxclient`.
  - Verify: `ctx agent arch check --dir .` reports `violations=0`.

- [x] **2.2 Migrate `internal/harness` Daemon, Leases, and Audit Spool HTTP calls to `internal/hubclient`**
  - Update `internal/harness/daemon.go` (`ResolveActorFromControlPlane`, `postAdmission`, `lookupContextHints`, `checkHubUpdates`, `fetchContextPack`) to call `internal/hubclient` generated methods while preserving Bearer auth, timeouts, no-redirect, and zero-PII logging.
  - Update `internal/harness/leases.go` (`syncLeasesOnce` heartbeat and list) to call `HeartbeatAgentLeaseWithResponse` and `ListAgentLeasesWithResponse` with `X-Executor-Kind`, `X-Agent-Kind`, and `X-Agent-Session` headers and existing 2s/3s timeouts.
  - Update `internal/harness/audit_spool.go` (`FlushOnce`) to route `POST /api/v1/audit/batch` through `hubclient.Client.PostAuditV1BatchRaw` while preserving byte-exact `contracts.ValidateAuditV1Ack` verification.
  - Verify: `go test -race ./internal/harness`

## Phase 3: Full Verification

- [x] **3.1 Run full verification suite and architecture/spec checks**
  - Verify: `go vet ./...`
  - Verify: `go test -race ./...`
  - Verify: `ctx agent arch check --dir .` (`violations=0`)
  - Verify: `ctx agent spec validate --dir .`
