# Design: adopt-oapi-codegen-hubclient

## Architecture

### 1. OpenAPI 3.0.3 Export Pipeline (Huma v2 Downgrade)

Huma v2 (`github.com/danielgtaylor/huma/v2`) generates OpenAPI 3.1.0 by default in `internal/api.NewRouter`. However, `github.com/oapi-codegen/oapi-codegen/v2` targets OpenAPI 3.0.x schemas. Huma v2 provides a built-in downgrade method specifically for OpenAPI 3.0.3 tooling:

```go
func (o *huma.OpenAPI) Downgrade() ([]byte, error)
```

Pipeline:

```text
internal/api.NewRouter(Dependencies{Version: "0.1.0"})
  -> humaAPI.OpenAPI().Downgrade()   // OpenAPI 3.0.3 JSON bytes
  -> cmd/ctx-serve --dump-openapi    // deterministic export without DB/env
  -> api/openapi.json                // committed schema snapshot
  -> oapi-codegen/v2                 // internal/hubclient/oapi-codegen.yaml
  -> internal/hubclient/client_gen.go
```

Key design choices:
- **Deterministic export**: `internal/api/openapi_export.go` exposes `ExportOpenAPI30(version string) ([]byte, error)`. When `version == ""`, it uses `"0.1.0"` so exported JSON does not churn across git commits. `NewRouter` does not dereference `deps.Repo`, `deps.OV`, or `deps.Scanner` during route registration, so `NewRouter(Dependencies{Version: version})` runs safely in-memory without PostgreSQL or OpenViking.
- **No extra binary**: `cmd/ctx-serve/main.go` checks `os.Args` for `--dump-openapi` before `env.Parse(&cfg)`. When passed, it writes `api.ExportOpenAPI30("0.1.0")` to `os.Stdout` and exits `0`. This respects the repository invariant of building exactly two binaries (`cmd/ctx` and `cmd/ctx-serve`).
- **Drift prevention**: `internal/api/openapi_export_test.go` verifies that `ExportOpenAPI30("0.1.0")` produces valid OpenAPI `"3.0.3"` JSON containing the core Huma paths (`/api/v1/me`, `/api/v1/leases/heartbeat`, `/api/v1/leases`, `/api/v1/admissions`, `/api/v1/search`, `/api/v1/specs`, `/api/v1/proposals`, `/api/v1/context/pack`) and matches the committed `api/openapi.json` byte-for-byte (or normalized JSON equality).

### 2. Generated Client Package (`internal/hubclient`)

`internal/hubclient` contains:
- `oapi-codegen.yaml`: configures `oapi-codegen/v2` with `package: hubclient`, `output: client_gen.go`, `generate: { models: true, client: true }`.
- `generate.go`: holds `//go:generate` directive invoking `oapi-codegen/v2` against `../../api/openapi.json`.
- `client_gen.go`: machine-generated models and `ClientWithResponses` methods. Never edited by hand.
- `client.go`: thin handwritten wrapper (`type Client struct`) embedding `*ClientWithResponses`:
  - `New(baseURL, token string, httpClient *http.Client) (*Client, error)`:
    - validates `baseURL` (`http` or `https` scheme and non-empty host) and trims trailing `/`,
    - if `httpClient == nil`, creates a default `&http.Client{Timeout: 15 * time.Second, CheckRedirect: func(...) error { return http.ErrUseLastResponse }}`,
    - registers a `RequestEditorFn` that sets `Authorization: Bearer <token>` when `token != ""` without logging the token,
    - stores `baseURL`, `token`, and `httpClient` for raw transport helpers.
  - `WithAgentHeaders(executorKind, agentKind, sessionID string) RequestEditorFn`: attaches `X-Executor-Kind`, `X-Agent-Kind`, `X-Agent-Session` headers for agent lease heartbeats.
  - `PostAuditV1BatchRaw(ctx context.Context, body []byte) (int, []byte, error)`: sends `POST /api/v1/audit/batch` with `Content-Type: application/json`, Bearer auth, and a 4 MiB response read limit (`io.LimitReader(resp.Body, 4<<20)`), returning HTTP status code and raw response bytes so `AuditSpool.FlushOnce` preserves exact `contracts.ValidateAuditV1Ack(respBytes, ...)` verification.
- `Makefile`: adds `gen-hubclient` target running `cmd/ctx-serve --dump-openapi > api/openapi.json` followed by `oapi-codegen`.

Why `PostAuditV1BatchRaw` instead of Huma codegen for `/api/v1/audit/batch`?
- `POST /api/v1/audit/batch` is registered in `internal/api/reliability_audit.go` on raw `chi.Router` (`registerAuditV1Route`), not Huma, because the `audit.v1` reliability protocol enforces strict raw-byte canonicalization (`contracts.ParseAndValidateAuditV1Request`) and byte-exact acknowledgement verification (`contracts.ValidateAuditV1Ack`). Routing `FlushOnce` through `hubclient.Client.PostAuditV1BatchRaw` unifies base URL, `*http.Client`, and Bearer auth handling without altering the `audit.v1` wire contract.

### 3. C3 Component Boundaries (`openspec/architecture.yaml`)

Register a new leaf component:

```yaml
  - id: hubclient
    description: Generated typed HTTP client for CTX Hub OpenAPI (leaf)
    packages:
      - internal/hubclient
```

- `hubclient` has **no** `allowed_imports` (zero dependencies on `internal/harness`, `internal/gitops`, `internal/api`, `internal/store`, `internal/contracts`, etc.).
- Add `hubclient` to `allowed_imports` for:
  - `harness` (used immediately by the pilot migration)
  - `ctxclient` (prepared for subsequent client migration waves)
- `ctx agent arch check` must report `violations=0`.

### 4. Pilot Migration in `internal/harness`

`Daemon` constructs (or lazily resolves via helper `d.hubClient()`) a `*hubclient.Client` bound to `d.cfg.ControlPlaneURL`, `d.cfg.Token`, and `d.http` (preserving `15s` default timeout and `CheckRedirect: http.ErrUseLastResponse`).

Migrated calls:
1. `internal/harness/daemon.go`:
   - `ResolveActorFromControlPlane`: `GET /api/v1/me` -> `client.GetMeWithResponse(reqCtx)` (3s timeout, checks `HTTPResponse.StatusCode == 200` and `JSON200 != nil`).
   - `postAdmission`: `POST /api/v1/admissions` -> `client.RecordAdmissionWithResponse(ctx, body)`.
   - `lookupContextHints`: `GET /api/v1/search?limit=3&q=...` -> generated search method with query params.
   - `checkHubUpdates`: `GET /api/v1/specs` and `GET /api/v1/proposals?status=approved` -> generated list specs and list proposals methods.
   - `fetchContextPack`: `POST /api/v1/context/pack` -> generated context pack method (5s timeout).
2. `internal/harness/leases.go`:
   - `syncLeasesOnce` heartbeat: `POST /api/v1/leases/heartbeat` -> `client.HeartbeatAgentLeaseWithResponse(hbCtx, body, hubclient.WithAgentHeaders(...))` (2s timeout, fail-open).
   - `syncLeasesOnce` list: `GET /api/v1/leases?active_only=true` -> `client.ListAgentLeasesWithResponse(getCtx, params)` (3s timeout, maps generated lease DTO to `RemoteLease`).
3. `internal/harness/audit_spool.go`:
   - `FlushOnce`: uses `hubclient.New(controlPlaneURL, token, httpClient)` and `client.PostAuditV1BatchRaw(ctx, reqBody)` to send the batch and pass raw `respBytes` to `contracts.ValidateAuditV1Ack`. Signature of `FlushOnce` remains backward-compatible for existing callers and tests.

Unchanged by design:
- `consumeSSEOnce` (`GET /api/v1/events`) remains on `github.com/tmaxmax/go-sse` with `Timeout: 0` and `recovery.v1` headers.
- `Daemon` never logs `d.cfg.Token` or raw response bodies containing PII/secrets; error strings include only HTTP status codes and sanitized messages.

### 5. Failure Modes & Rollback

- **OpenAPI 3.0.3 downgrade incompatibilities**: If any Huma schema construct produces a 3.0.3 construct that `oapi-codegen/v2` rejects, `make gen-hubclient` fails loudly at generation time before any code compiles. Fix is isolated to `oapi-codegen.yaml` options or Huma schema tags without changing wire behavior.
- **Invalid or empty `ControlPlaneURL`**: `hubclient.New` returns an error without performing network I/O; `Daemon` methods treat empty/invalid URL identically to today (no-op / return empty string or nil).
- **Rollback**: Because `internal/hubclient` is an isolated leaf package and `internal/harness` HTTP call sites are localized to 3 files with unchanged public signatures, reverting the change restores raw `net/http` calls cleanly without database or wire-format impact.

## Code Map

- `internal/api/openapi_export.go` -- `ExportOpenAPI30(version string) ([]byte, error)` calling `NewRouter` and `humaAPI.OpenAPI().Downgrade()`.
- `internal/api/openapi_export_test.go` -- validates OpenAPI 3.0.3 output and checks `api/openapi.json` is in sync with Huma routes.
- `cmd/ctx-serve/main.go` -- `--dump-openapi` early-exit CLI flag outputting OpenAPI 3.0.3 JSON without requiring DB env vars.
- `api/openapi.json` -- committed deterministic OpenAPI 3.0.3 specification exported from Huma v2.
- `internal/hubclient/oapi-codegen.yaml` -- `oapi-codegen/v2` configuration for `package hubclient`.
- `internal/hubclient/generate.go` -- `//go:generate` entrypoint for `client_gen.go`.
- `internal/hubclient/client_gen.go` -- generated typed models and `ClientWithResponses`.
- `internal/hubclient/client.go` -- ergonomic constructor, Bearer auth editor, agent identity header editor, and `PostAuditV1BatchRaw`.
- `internal/hubclient/client_test.go` -- unit tests for generated client operations, auth, timeouts, no-redirect, and raw audit batch.
- `Makefile` -- `gen-hubclient` target.
- `go.mod`, `go.sum` -- add `github.com/oapi-codegen/oapi-codegen/v2` (tool/codegen) and runtime dependency if required by generated client.
- `openspec/architecture.yaml` -- register leaf component `hubclient` and allow it in `harness` and `ctxclient`.
- `internal/harness/daemon.go` -- migrate whoami, admissions, search, hub updates, and context pack HTTP calls to `internal/hubclient`.
- `internal/harness/leases.go` -- migrate lease heartbeat and active lease list HTTP calls to `internal/hubclient`.
- `internal/harness/audit_spool.go` -- route `audit.v1` batch upload through `hubclient.PostAuditV1BatchRaw` preserving exact ack validation.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `go test -race ./internal/api -run TestExportOpenAPI` -- verifies Huma `Downgrade()` produces valid OpenAPI 3.0.3 JSON and matches `api/openapi.json`.
- `go test -race ./internal/hubclient` -- verifies generated client operations, Bearer auth, timeouts, no-redirect, zero-secret error hygiene, and `PostAuditV1BatchRaw`.
- `go test -race ./internal/harness` -- verifies migrated `Daemon`, `leases`, and `AuditSpool` behavior against existing and new tests.
- `go vet ./...` and `go test -race ./...` -- full repository verification.
- `ctx agent arch check --dir .` -- verifies `violations=0` and `hubclient` leaf boundary.
- `ctx agent spec validate --dir .` -- verifies OpenSpec validity.
