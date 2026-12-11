---
change: api-mcp-security-and-isolation-hardening
owned_paths:
  - internal/api/routes_sources.go
  - internal/api/repos_api.go
  - internal/api/server.go
  - internal/api/routes_adrs.go
  - internal/api/routes_audit.go
  - internal/api/decision_actions.go
  - internal/api/action_pages.go
  - internal/api/action_pages_respond.go
  - internal/api/ui_notifications.go
  - internal/mcp/server.go
  - internal/contextpack/pack.go
  - internal/contextpack/pack_stages.go
  - internal/contextpack/pack_arch_l1.go
  - internal/contextpack/layered_budget.go
  - internal/contextpack/search.go
  - internal/openviking/batch.go
  - internal/openviking/bm25_fallback.go
  - cmd/ctx-serve/downloads.go
---

# Proposal: API, MCP, ContextPack, and Security Isolation Hardening

## Why

A security and isolation audit of the CTX Hub control-plane (`cmd/ctx-serve`), Streamable HTTP MCP server (`internal/mcp`), hybrid `ContextPack` assembly (`internal/contextpack`), and OpenViking adapter (`internal/openviking`) identified multiple P0 and P1 defects:

1. **Credential leakage in source API responses (P0):** `GET /api/v1/sources` and `POST /api/v1/sources` return unsanitized `Source.Config` maps containing plaintext Confluence PATs, passwords, tokens, secrets, and URL userinfo (`https://<user>:<cred>@<host>/...`).
2. **RBAC bypass and missing fail-closed validation in `POST /api/v1/repos/register` (P0):** Repository registration automatically calls `ApproveSpecForRepo` for any non-viewer actor (including `member` and `agent` callers), constructs `viking://` URIs without `openviking.ValidateResourceURI`, and skips secret scanning on `RemoteURLs` and `ArchitectureJSON`.
3. **OpenViking ACL bypass on `/mcp` and provenance bypass in `BatchPutResources` (P0):** The `/mcp` handler does not attach `openviking.WithActorIdentity(mCtx, "default", actor.ID, "user")`, and `openviking.Client.BatchPutResources` omits the `enforceProvenance` gate enforced by `PutResource`.
4. **Host-header shell injection in `/install.sh` and missing Windows `.exe` download allowlist (P0):** `GET /install.sh` interpolates raw `req.Host` directly into a shell script (`ORIGIN="${CTX_INSTALL_ORIGIN:-%s}"`), enabling shell command injection via crafted `Host` headers. Meanwhile `validDownloadFilePattern` rejects legitimate Windows binaries (`ctx-windows-amd64.exe`, `ctx-windows-arm64.exe`, `ctx-serve-windows-amd64.exe`).
5. **ADR approval RBAC gap and MCP ADR cross-scope leakage (P0):** `POST /api/v1/adrs/{id}/approve` does not enforce `requireHumanExecutor` or `RoleAdmin`, and MCP tools `sdd_list_adrs` / `sdd_get_adr` do not apply `effectiveRepoID` or enforce `ProjectID`/`RepoName` boundaries.
6. **Project/repository scope leakage and degraded-retrieval corruption in `approveProposalCore`, `ContextPack`, and `BM25Index` (P0):**
   - `approveProposalCore` writes unscoped `viking://resources/team/decisions/...` URIs, omits `repo_name`/`repo_id`/`project_id` from provenance and event payloads, and does not bind auto-created tasks via `SetTaskRepositories`.
   - `ContextPack` falls back to unscoped `GetSpecBySlug` when `repoName != ""`, resolves `combinedPinnedURIs` against unscoped `allByURI`, and builds C4 L1 `ArchitectureOverview` without filtering by `ProjectID`.
   - Raw byte slicing in `layered_budget.go` and `bm25_fallback.go` corrupts multi-byte UTF-8 text (e.g., Cyrillic), and applying the cosine similarity threshold (`0.35`) to Okapi BM25 `Degraded` hits silently drops valid fallback matches.
7. **Unbounded memory growth (OOM DoS) in action page locks and UI notification read state (P0):** `actionPageRespondLocks` (`sync.Map`) never evicts per-page mutexes, and `uiNotificationReadStore` stores unbounded actor/item read maps without TTL or caps.
8. **Actor spoofing in `POST /api/v1/admissions` (P1):** Client-supplied `actor_id` is preserved whenever non-empty instead of unconditionally binding `adm.ActorID` to the authenticated actor.

## What Changes

- **Source API credential sanitization (`internal/api/routes_sources.go`):** Deep-sanitize `Source.Config` in `GET /api/v1/sources` and `POST /api/v1/sources` responses by redacting credential keys (`pat`, `password`, `token`, `secret`, and related secret key names) and stripping URL userinfo without mutating stored configs.
- **Repository registration hardening (`internal/api/repos_api.go`):** Remove automatic `ApproveSpecForRepo`, validate every constructed `viking://` spec URI with `openviking.ValidateResourceURI`, and scan `RemoteURLs` and `ArchitectureJSON` via `deps.Scanner` in fail-closed mode.
- **MCP OpenViking ACL and batch provenance enforcement (`internal/api/server.go`, `internal/openviking/batch.go`):** Attach `openviking.WithActorIdentity(mCtx, "default", actor.ID, "user")` in `/mcp` and enforce `c.enforceProvenance` (`ValidateWriteProvenance`) for every item in `BatchPutResources` prior to network calls.
- **Installer Host validation and Windows binary downloads (`cmd/ctx-serve/downloads.go`):** Validate `req.Host` against a strict RFC 3986 host/port allowlist before rendering `/install.sh` (returning `400 Bad Request` on invalid hosts), and add `ctx-windows-(amd64|arm64).exe` and `ctx-serve-windows-amd64.exe` to `validDownloadFilePattern`.
- **ADR RBAC and MCP ADR scope enforcement (`internal/api/routes_adrs.go`, `internal/mcp/server.go`):** Require `requireHumanExecutor` and `RoleAdmin` in `POST /api/v1/adrs/{id}/approve`; enforce `effectiveRepoID` and `ProjectID`/`RepoName` matching in `sdd_list_adrs` and `sdd_get_adr`.
- **Proposal approval isolation, ContextPack scoping, UTF-8 safety, and BM25 degraded threshold (`internal/api/decision_actions.go`, `internal/contextpack/*`, `internal/openviking/bm25_fallback.go`):**
  - Propagate `repo_name`, `repo_id`, and `project_id` into provenance, scoped `viking://` URI, and event payloads in `approveProposalCore`, and bind auto-created tasks with `SetTaskRepositories`.
  - Remove `GetSpecBySlug` fallback when `repoName != ""` in `resolveTaskAndSpec`, resolve `combinedPinnedURIs` strictly from scoped `byURI` in `Assemble`, and filter `buildC4L1ArchitectureOverview` by `ProjectID` and `RepoName`.
  - Replace raw byte slicing with UTF-8 rune-safe truncation in `ApplyLayeredBudget` and `summarizeForBM25`.
  - Exempt `Degraded` Okapi BM25 hits from the cosine `0.35` threshold in `BM25Index.Search`, `contextpack.Assemble`, and `contextpack.HybridSearch`.
- **Bounded memory for respond locks and UI notifications (`internal/api/action_pages.go`, `internal/api/ui_notifications.go`):** Replace `sync.Map` with a fixed `[256]sync.Mutex` striped lock array in `action_pages.go`, and enforce actor cap, per-actor item cap, and TTL eviction in `uiNotificationReadStore`.
- **Prevent admission actor spoofing (`internal/api/routes_audit.go`):** Unconditionally overwrite `adm.ActorID = a.ID` in `POST /api/v1/admissions`.

## Boundaries & Constraints

- Pure Go (`go 1.26+`, single `go.mod`), preserving the two-binary architecture (`cmd/ctx` and `cmd/ctx-serve`) and OpenViking AGPL-3.0 boundary (unmodified container, HTTP/SDK access only, writes into `viking://resources/` solely via `control-plane` governance).
- Strict file ownership: changes are limited to the listed files in `owned_paths` and their corresponding `*_test.go` files.
- Strictly do NOT modify `internal/store/*`, `internal/sources/*`, `internal/jobs/*`, `internal/harness/*`, `cmd/ctx/*`, or `cmd/ctx-serve/main.go`.
- Preserve C3 import boundaries in `openspec/architecture.yaml` (`ctx agent arch check --dir .`).
- Never log raw PII, credentials, Confluence PATs, or model prompts in logs or `audit_events`.
- All tests must remain hermetic (`t.TempDir()`, `CTX_HOME`/`HOME` isolation) without touching host `~/.ctx` or active `.worktrees/`.

## Non-Goals

- Modifying database schemas, Goose migrations, `sqlc` queries, or `internal/store/*` implementations.
- Changing source connector sync implementations in `internal/sources/*` or River workers in `internal/jobs/*`.
- Modifying `cmd/ctx/*` CLI commands, local harness daemon (`internal/harness/*`), or `cmd/ctx-serve/main.go`.
- Changing OpenAPI client generation (`internal/hubclient`) or introducing new HTTP endpoints.
