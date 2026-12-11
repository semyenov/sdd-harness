# Tasks: API, MCP, ContextPack, and Security Isolation Hardening

- [x] 1. Sanitize `Source.Config` secrets and URL userinfo in `internal/api/routes_sources.go` (`GET /api/v1/sources` and `POST /api/v1/sources`) without mutating persisted store configs; add hermetic unit tests in `internal/api/` covering Confluence PAT, password, token, secret, nested maps, and URL userinfo redaction.
- [x] 2. Harden `POST /api/v1/repos/register` in `internal/api/repos_api.go`: remove automatic `ApproveSpecForRepo`, validate every spec `VikingURI` via `openviking.ValidateResourceURI`, and fail-closed scan `RemoteURLs` and `ArchitectureJSON` via `deps.Scanner`; update `internal/api/repos_api_test.go` and add tests for draft status, invalid URI `422`, and secret detection in `RemoteURLs`/`ArchitectureJSON`.
- [x] 3. Enforce OpenViking ACL on `/mcp` (`internal/api/server.go` via `openviking.WithActorIdentity(mCtx, "default", actor.ID, "user")`) and `enforceProvenance` in `BatchPutResources` (`internal/openviking/batch.go`); add unit tests in `internal/api/` and `internal/openviking/batch_test.go` verifying headers and zero network calls on provenance violation.
- [x] 4. Harden `cmd/ctx-serve/downloads.go`: validate `req.Host` against a strict RFC 3986 host/port allowlist in `GET /install.sh` (`400 Bad Request` on invalid/injection hosts) and add `ctx-windows-(amd64|arm64).exe` and `ctx-serve-windows-amd64.exe` to `validDownloadFilePattern`; add unit tests in `cmd/ctx-serve/`.
- [x] 5. Enforce ADR approval RBAC in `internal/api/routes_adrs.go` (`requireHumanExecutor` + `RoleAdmin` on `POST /api/v1/adrs/{id}/approve`) and MCP ADR scope checks in `internal/mcp/server.go` (`effectiveRepoID` + `ProjectID`/`RepoName` checks in `sdd_list_adrs` and `sdd_get_adr`); add unit tests in `internal/api/` and `internal/mcp/`.
- [x] 6. Fix `approveProposalCore` isolation in `internal/api/decision_actions.go` (propagate `repo_name`/`repo_id`/`project_id` to `Provenance`, scoped `vikingURI`, and event payloads; bind auto-created tasks with `SetTaskRepositories`) and prevent actor spoofing in `internal/api/routes_audit.go` (unconditionally overwrite `adm.ActorID = a.ID`); add unit tests in `internal/api/`.
- [x] 7. Fix `ContextPack` and `BM25Index` isolation, UTF-8 safety, and degraded threshold handling across `internal/contextpack/pack_stages.go`, `internal/contextpack/pack.go`, `internal/contextpack/pack_arch_l1.go`, `internal/contextpack/layered_budget.go`, `internal/contextpack/search.go`, and `internal/openviking/bm25_fallback.go`:
  - Remove `GetSpecBySlug` fallback when `repoName != ""`.
  - Resolve `combinedPinnedURIs` strictly from scoped `byURI`.
  - Filter `buildC4L1ArchitectureOverview` by `ProjectID` and `RepoName`.
  - Use UTF-8 rune-safe truncation in `ApplyLayeredBudget` and `summarizeForBM25`.
  - Exempt `Degraded` BM25 hits from the cosine `0.35` threshold in `BM25Index.Search`, `Assemble`, and `HybridSearch`.
  - Add hermetic unit tests in `internal/contextpack/` and `internal/openviking/`.
- [x] 8. Eliminate OOM DoS vectors in `internal/api/action_pages.go` (replace `sync.Map` with `[256]sync.Mutex` striped array; verify with `internal/api/action_pages_respond.go`) and `internal/api/ui_notifications.go` (add TTL, per-actor item cap, and global actor cap with eviction to `uiNotificationReadStore`); add concurrency and eviction unit tests in `internal/api/`.
- [x] 9. Run full verification with hermetic test isolation (`CTX_HOME`/`HOME`/`t.TempDir()`):
  - `go test -race ./internal/api/... ./internal/mcp/... ./internal/contextpack/... ./internal/openviking/... ./cmd/ctx-serve/...`
  - `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`)
  - `ctx agent arch check --dir .`
