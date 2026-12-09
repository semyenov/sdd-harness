---
wave: 2
depends_on: []
owned_paths:
  - Makefile
  - go.mod
  - go.sum
  - api/openapi.json
  - cmd/ctx-serve/main.go
  - internal/api/openapi_export.go
  - internal/api/openapi_export_test.go
  - internal/hubclient/oapi-codegen.yaml
  - internal/hubclient/generate.go
  - internal/hubclient/client_gen.go
  - internal/hubclient/client.go
  - internal/hubclient/client_test.go
  - internal/harness/daemon.go
  - internal/harness/leases.go
  - internal/harness/audit_spool.go
  - openspec/architecture.yaml
---
# Proposal: adopt-oapi-codegen-hubclient

## Why

CTX Hub (`internal/api`) already defines typed HTTP contracts via Huma v2 (`humachi`), which automatically produces an OpenAPI 3.1 specification from the registered Go handlers and structs. Despite having a single source of truth on the server, callers in `internal/harness` (`daemon.go`, `leases.go`, `audit_spool.go`) and `internal/ctxclient` still construct raw `http.NewRequestWithContext` calls, hardcode URL paths and query strings, and duplicate ad-hoc anonymous response/request DTO structs.

This manual duplication creates contract drift risk between CTX Hub and its Go clients, repeats auth/header/status boilerplate, and makes API evolution error-prone. Adopting `github.com/oapi-codegen/oapi-codegen/v2` to generate a typed leaf package `internal/hubclient` directly from Huma v2's downgraded OpenAPI 3.0.3 schema eliminates DTO duplication while keeping the rollout incremental and safe.

## What Changes

1. **Deterministic OpenAPI 3.0.3 export from Huma v2**:
   - Add `internal/api/openapi_export.go` (`ExportOpenAPI30`) using Huma v2's built-in `(*huma.OpenAPI).Downgrade()` to convert the live Huma OpenAPI 3.1.0 schema into deterministic OpenAPI 3.0.3 JSON compatible with `oapi-codegen/v2`.
   - Add `--dump-openapi` flag handling in `cmd/ctx-serve/main.go` (before `env.Parse`, requiring no database or OpenViking connection and adding no extra binary) to emit `api/openapi.json`.
   - Add `internal/api/openapi_export_test.go` to validate the exported OpenAPI 3.0.3 document and guard against drift between `internal/api` routes and `api/openapi.json`.
2. **Generated typed client package `internal/hubclient`**:
   - Add `internal/hubclient/oapi-codegen.yaml`, `internal/hubclient/generate.go`, and `Makefile` target `gen-hubclient` to regenerate `api/openapi.json` and `internal/hubclient/client_gen.go` using `github.com/oapi-codegen/oapi-codegen/v2`.
   - Add thin ergonomic wrapper `internal/hubclient/client.go` providing URL validation, `Authorization: Bearer <token>` request editor, caller `*http.Client` reuse (timeouts and `CheckRedirect: http.ErrUseLastResponse`), zero-PII/zero-secret error handling, and `PostAuditV1BatchRaw` for byte-exact `audit.v1` uploads.
   - Add `internal/hubclient/client_test.go` covering generated operations, auth headers, timeouts, redirects, and raw `audit.v1` transport.
3. **C3 architecture registration**:
   - Register `hubclient` (`packages: [internal/hubclient]`) as a leaf component in `openspec/architecture.yaml` with zero intra-repo dependencies (no imports of `internal/harness`, `internal/gitops`, `internal/api`, or `internal/store`).
   - Add `hubclient` to `allowed_imports` of `harness` and `ctxclient` so `ctx agent arch check` passes with `violations=0`.
4. **Pilot migration in `internal/harness`**:
   - Migrate manual HTTP calls in `internal/harness/daemon.go` (`GET /api/v1/me`, `POST /api/v1/admissions`, `GET /api/v1/search`, `GET /api/v1/specs`, `GET /api/v1/proposals`, `POST /api/v1/context/pack`), `internal/harness/leases.go` (`POST /api/v1/leases/heartbeat`, `GET /api/v1/leases`), and `internal/harness/audit_spool.go` (`POST /api/v1/audit/batch` via `PostAuditV1BatchRaw`) to use `internal/hubclient`.
   - Preserve all existing Bearer authentication, custom identity headers (`X-Executor-Kind`, `X-Agent-Kind`, `X-Agent-Session`), per-request timeouts, fail-open/fail-closed semantics, and zero-PII logging.

## Boundaries & Constraints

- **Always:** Keep pure Go (`go 1.26+`, single `go.mod`) and the 2-binary build (`cmd/ctx`, `cmd/ctx-serve`). Preserve Bearer auth, no-redirect policy, per-call timeouts, byte-exact `audit.v1` ack validation, and zero-PII/zero-secret logging. Keep `internal/hubclient` as a leaf component with zero dependencies on `internal/harness` or `internal/gitops`.
- **Ask First:** Changing public HTTP routes, modifying `audit.v1` wire format, or expanding the pilot migration into `internal/ctxclient` in this change.
- **Never:** Introduce Node.js/Python codegen tools, log raw tokens or PII, bypass SDD phase gates, or hand-edit generated code in `internal/hubclient/client_gen.go`.

## Non-Goals

- Full migration of all `internal/ctxclient` HTTP endpoints (deferred to follow-up changes after the `internal/harness` pilot is verified; `ctxclient` is only granted `allowed_imports: [hubclient]` now to prepare for subsequent waves).
- Migrating SSE streaming (`consumeSSEOnce` in `internal/harness/daemon.go` using `github.com/tmaxmax/go-sse`) or MCP transport (`/mcp`).
- Converting the raw chi `audit.v1` route (`internal/api/reliability_audit.go`) to Huma JSON binding (it intentionally validates raw canonical JSON bytes).

## Impact

- Establishes a reproducible, zero-drift OpenAPI-to-Go client pipeline (`Huma v2 -> Downgrade() -> api/openapi.json -> oapi-codegen/v2 -> internal/hubclient`).
- Removes manual HTTP request construction and duplicate DTO structs from `internal/harness` daemon and lease synchronization loops while keeping `ctx agent arch check` at `violations=0`.
