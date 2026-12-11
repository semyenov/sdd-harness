# Design: API, MCP, ContextPack, and Security Isolation Hardening

## Architecture

This change hardens four interconnected boundaries inside `cmd/ctx-serve` without altering the PostgreSQL 17 schema, OpenViking container boundary (AGPL-3.0: unmodified external service accessed strictly via HTTP/SDK), or C3 component dependency graph (`openspec/architecture.yaml`):

1. **HTTP API & Distribution Security Boundary (`internal/api`, `cmd/ctx-serve`):**
   - **Source response redaction (`routes_sources.go`):** Storage keeps full `store.Source.Config` so background sync workers (`internal/jobs`, `internal/sources/*`) continue to authenticate against Git and Confluence Data Center. At the HTTP boundary (`GET /api/v1/sources` and `POST /api/v1/sources`), a pure copy-on-read sanitizer (`sanitizeSourceForResponse` / `sanitizeSourceConfig`) recursively walks maps and slices:
     - Keys whose normalized lower-case name matches credential patterns (`pat`, `password`, `passwd`, `token`, `secret`, `api_key`, `apikey`, `private_key`, `authorization`, `cookie`, `credential`) have non-empty values replaced with `"[REDACTED]"`.
     - String values that parse as URLs with non-nil `u.User` (e.g., `https://<user>:<cred>@<host>/repo.git` or `https://<cred>@<host>/...`) have `u.User` stripped (`u.User = nil`) before serialization.
   - **Repository registration governance (`repos_api.go`):**
     - Remove the automatic `deps.Repo.ApproveSpecForRepo(...)` call so `POST /api/v1/repos/register` can only upsert specs (preserving draft status for new/changed specs until human-`admin` approval via `/api/v1/specs/{slug}/approve` or Decision Page).
     - Validate `RemoteURLs` and `ArchitectureJSON` with `deps.Scanner` fail-closed (`503` if `deps.Scanner == nil`, `422` if `DetectSecrets` reports findings or if a remote URL contains embedded password/secret userinfo). Note: `DetectSecrets` (rather than `RedactPII` equality) is used for `RemoteURLs` so legitimate SSH URLs like `<git-user>@<git-host>:org/repo.git` are not falsely rejected as email PII, while secrets and embedded credentials are blocked fail-closed.
     - Validate every constructed spec URI (`viking://resources/repos/<repo_id>/specs/<slug>/spec.md`) through `openviking.ValidateResourceURI` before `UpsertMaterial`, returning `422 Unprocessable Entity` on invalid/traversal URIs.
   - **ADR approval RBAC (`routes_adrs.go`):** `POST /api/v1/adrs/{id}/approve` calls `requireHumanExecutor(ctx)` and verifies `actor != nil && actor.Role == contracts.RoleAdmin`, returning `403 Forbidden` on failure before calling `deps.Repo.ApproveADR`.
   - **Admission actor binding (`routes_audit.go`):** `POST /api/v1/admissions` checks `a := actorFromCtx(ctx)` (`401` if nil) and unconditionally sets `adm.ActorID = a.ID`, preventing client-side actor spoofing.
   - **Installer host validation & Windows artifacts (`cmd/ctx-serve/downloads.go`):**
     - `GET /install.sh` validates `req.Host` via `validateInstallHost(req.Host)`: accepts only non-empty RFC 3986 hostnames (ASCII labels `[A-Za-z0-9-]`), IPv4 literals, or bracketed IPv6 literals, with optional numeric port (`1..65535`). Rejects any shell metacharacters, whitespace, quotes, `$`, backticks, slashes, or control characters with `400 Bad Request` prior to rendering `renderInstallScript(origin)`.
     - `validDownloadFilePattern` expands to `^(checksums\.txt|ctx-(darwin|linux)-(amd64|arm64)|ctx-windows-(amd64|arm64)\.exe|ctx-serve-(linux|darwin)-(amd64|arm64)|ctx-serve-windows-amd64\.exe)$`.
   - **OOM DoS protection (`action_pages.go`, `ui_notifications.go`):**
     - `actionPageRespondLocks` becomes a fixed-size `[256]sync.Mutex` striped array indexed by inline/FNV-1a 32-bit hash of `pageID` (`hash % 256`). Memory footprint is constant O(1) with zero map allocations per page ID.
     - `uiNotificationReadStore` enforces `ttl` (default `7 * 24 * time.Hour`), `maxItemsPerActor` (default `1000`), and `maxActors` (default `10000`) with an injectable clock (`now func() time.Time`) for deterministic unit tests. `IsRead` ignores entries older than `ttl`; `MarkRead` prunes expired entries, evicts oldest items per actor when exceeding `maxItemsPerActor`, and evicts least-recently-updated actors when exceeding `maxActors`.

2. **MCP Server & OpenViking Identity/Provenance Boundary (`internal/api/server.go`, `internal/mcp/server.go`, `internal/openviking/batch.go`):**
   - **OpenViking actor identity on `/mcp` (`server.go`):** Immediately after `authenticateRequest` in the `/mcp` handler, attach `mCtx = openviking.WithActorIdentity(mCtx, "default", actor.ID, "user")`, matching the Huma `/api/` middleware so every OpenViking call initiated by an MCP tool carries verified `X-OpenViking-User` and downgraded `X-OpenViking-Role: user`.
   - **MCP ADR scope enforcement (`internal/mcp/server.go`):**
     - `sdd_list_adrs` resolves `repoName := effectiveRepoID(ctx, in.RepoName)` and passes both `ProjectID` and `RepoName` into `repo.ListADRs`.
     - `sdd_get_adr` resolves `projectID := strings.TrimSpace(in.ProjectID)` and `repoName := effectiveRepoID(ctx, in.RepoName)`. For lookup by `in.ID`, after `repo.GetADR(ctx, id)`, it verifies `projectID == "" || strings.EqualFold(strings.TrimSpace(rec.ProjectID), projectID)` and `repoName == "" || strings.EqualFold(strings.TrimSpace(rec.RepoName), repoName)`, returning `store.ErrNotFound` on mismatch (no cross-scope existence leak). For lookup by source, it passes the resolved `projectID` and `repoName` to `repo.GetADRBySource`.
   - **Provenance gate in `BatchPutResources` (`internal/openviking/batch.go`):** Before any `Mkdir` or `BatchWrite` RPC, when `c.enforceProvenance` is true, extract `WriteProvenance` (supporting both value and pointer in `it.Meta["provenance"]`, matching `PutResource` in `client.go`) and run `ValidateWriteProvenance(it.URI, prov)` for every item, failing closed on the first violation.

3. **Proposal Approval & ContextPack Isolation Boundary (`internal/api/decision_actions.go`, `internal/contextpack/*`):**
   - **Scoped proposal publication (`decision_actions.go`):**
     - Resolve `repoName := strings.TrimSpace(pr.RepoName)` and `projectID := strings.TrimSpace(pr.ProjectID)`.
     - Build a scoped `vikingURI`:
       - `projectID != "" && repoName != ""`: `viking://resources/projects/<project_id>/repos/<repo_id>/decisions/<slug>-<shortID>.md`
       - `projectID != "" && repoName == ""`: `viking://resources/projects/<project_id>/platform/decisions/<slug>-<shortID>.md`
       - `projectID == "" && repoName != ""`: `viking://resources/repos/<repo_id>/decisions/<slug>-<shortID>.md`
       - both empty: `viking://resources/team/decisions/<slug>-<shortID>.md`
       Validate the resulting URI via `openviking.ValidateResourceURI` before publishing.
     - Populate `prov["repo_name"]`, `prov["repo_id"]` (when `repoName != ""`), and `prov["project_id"]` (when `projectID != ""`), and include the same scope fields in `CommitSourceVersion`'s `EventPayload` and `EventProposalApproved`'s `Payload`.
     - When `createdTask != nil` and `repoName != ""`, bind the auto-created task via `deps.Repo.SetTaskRepositories(ctx, createdTask.ID, []store.TaskRepositoryLink{{TaskID: createdTask.ID, RepoID: repoName, Role: "primary"}})`.
   - **Strict ContextPack isolation (`pack_stages.go`, `pack.go`, `pack_arch_l1.go`):**
     - In `resolveTaskAndSpec`, when `repoName != ""`, call ONLY `repo.GetSpecByRepoSlug(ctx, repoName, slug)` without falling back to unscoped `repo.GetSpecBySlug(ctx, slug)`.
     - In `Assemble`, resolve `combinedPinnedURIs` (exact and prefix matches) exclusively from scoped `byURI` (already filtered by `materialMatchesProject` and `materialMatchesRepo`) instead of unscoped `allByURI`.
     - Update `buildC4L1ArchitectureOverview(ctx, repo, projectID, repoName)` to filter repositories and neighbor lookups to `projectID` when `projectID != ""` (matching `strings.EqualFold(rec.ProjectID, projectID)` or repo namespace prefix `strings.ToLower(projectID) + "/"`).

4. **UTF-8 Truncation & Degraded BM25 Scoring (`layered_budget.go`, `bm25_fallback.go`, `pack.go`, `search.go`):**
   - `ApplyLayeredBudget` truncates `archOverview` to `budgets.L0` strictly at a valid UTF-8 rune boundary (`utf8.RuneStart` walk-back, ensuring `len(out) <= budgets.L0` and `utf8.ValidString(out)`).
   - `summarizeForBM25` truncates Markdown to `maxBM25SummaryBytes` strictly at a valid UTF-8 rune boundary.
   - `BM25Index.Search` evaluates Okapi BM25 scores without applying the cosine `opts.ScoreThreshold` (only rejecting `score <= 0`), preserving `Degraded: true` on all fallback hits.
   - `contextpack.Assemble` and `contextpack.HybridSearch` skip the cosine `scoreThreshold` check when `h.Degraded == true`, while continuing to enforce `scoreThreshold` on non-degraded semantic hits.

## Code Map

| File | Responsibility in this Change |
|------|-------------------------------|
| `internal/api/routes_sources.go` | Add recursive `sanitizeSourceConfig` / `sanitizeSourceForResponse` and apply to `GET /api/v1/sources` and `POST /api/v1/sources`. |
| `internal/api/repos_api.go` | Remove auto `ApproveSpecForRepo`; validate spec `VikingURI` via `openviking.ValidateResourceURI`; fail-closed secret scan on `RemoteURLs` and `ArchitectureJSON`. |
| `internal/api/server.go` | Attach `openviking.WithActorIdentity(mCtx, "default", actor.ID, "user")` in `/mcp` handler. |
| `internal/api/routes_adrs.go` | Require `requireHumanExecutor(ctx)` and `contracts.RoleAdmin` in `POST /api/v1/adrs/{id}/approve`. |
| `internal/api/routes_audit.go` | Require authenticated actor and unconditionally set `adm.ActorID = a.ID` in `POST /api/v1/admissions`. |
| `internal/api/decision_actions.go` | Scope `vikingURI`, `Provenance`, and event payloads with `repo_name`/`repo_id`/`project_id`; bind auto-created task with `SetTaskRepositories`. |
| `internal/api/action_pages.go` | Replace `sync.Map` `actionPageRespondLocks` with fixed `[256]sync.Mutex` striped locks. |
| `internal/api/action_pages_respond.go` | Uses `lockActionPageRespond` (verify striped lock behavior and concurrent respond tests). |
| `internal/api/ui_notifications.go` | Add TTL, per-actor item cap, and global actor cap with eviction to `uiNotificationReadStore`. |
| `internal/mcp/server.go` | Apply `effectiveRepoID` and `ProjectID`/`RepoName` scope checks in `sdd_list_adrs` and `sdd_get_adr`. |
| `internal/contextpack/pack.go` | Resolve `combinedPinnedURIs` via scoped `byURI`; pass `req.ProjectID` to `buildC4L1ArchitectureOverview`; exempt `h.Degraded` hits from cosine `scoreThreshold`. |
| `internal/contextpack/pack_stages.go` | Remove `GetSpecBySlug` fallback when `repoName != ""` in `resolveTaskAndSpec`. |
| `internal/contextpack/pack_arch_l1.go` | Filter C4 L1 overview repositories and neighbors by `projectID` when non-empty. |
| `internal/contextpack/layered_budget.go` | Replace raw byte slice `archOverview[:budgets.L0]` with UTF-8 rune-safe truncation. |
| `internal/contextpack/search.go` | Exempt `h.Degraded` hits from cosine `threshold` in `HybridSearch`. |
| `internal/openviking/batch.go` | Enforce `c.enforceProvenance` via `ValidateWriteProvenance` for every item before any HTTP request. |
| `internal/openviking/bm25_fallback.go` | Remove cosine `opts.ScoreThreshold` filtering from `BM25Index.Search`; fix UTF-8 rune-safe truncation in `summarizeForBM25`. |
| `cmd/ctx-serve/downloads.go` | Strict `req.Host` allowlist validation in `GET /install.sh`; add Windows `.exe` artifacts to `validDownloadFilePattern`. |

## Spec Change Log

<!-- Updated during implementation if any specification divergence is discovered and resolved before code changes. -->

## Review Triage Log

- **Self-Review / Blind Hunter Finding 1 (Fixed):** `validateInstallHost` in `cmd/ctx-serve/downloads.go` allowed trailing colons with empty ports (`host.local:`, `[::1]:`) because `net.SplitHostPort` succeeds with `port == ""`. Fixed by rejecting `p == ""` whenever `net.SplitHostPort` is called, with regression test cases added in `cmd/ctx-serve/downloads_test.go`.
- **Self-Review / Blind Hunter Finding 2 (Fixed):** In `approveProposalCore` (`internal/api/decision_actions.go`), binding an auto-created task via `SetTaskRepositories` failed with `store.ErrNotFound` when the proposal's `repo_name` had not yet been registered in `repositories`. Fixed by ensuring the repository record exists (`GetRepository` -> `UpsertRepository`) prior to `SetTaskRepositories`, and propagating `ProjectID` from registered repositories when `pr.ProjectID` is empty.
- **Self-Review / Blind Hunter Finding 3 (Fixed):** In `buildC4L1ArchitectureOverview` (`internal/contextpack/pack_arch_l1.go`), legacy repository records without an explicit `ProjectID` were dropped even when explicitly requested via `RepoName`. Fixed `repoMatchesProject` to enforce `rec.ProjectID == projectID` whenever `rec.ProjectID != ""`, while permitting an explicitly requested legacy repo with empty `rec.ProjectID` and filtering all other repos/neighbors by `projectID`.
- **Self-Review / Blind Hunter Finding 4 (Fixed):** Fixed linter findings (`modernize` `wg.Go` in `security_isolation_hardening_test.go`, `perfsprint` string concatenation in `decision_actions.go`) and synchronized `capturePutOV` test stub against background `PublishDirectoryOverviews` goroutine under `-race`.
- **Ownership & Scope Audit (Verified):** Zero edits outside `owned_paths` and their corresponding `*_test.go` files; `internal/store/*`, `internal/sources/*`, `internal/jobs/*`, `internal/harness/*`, `cmd/ctx/*`, and `cmd/ctx-serve/main.go` untouched.

## Verification Strategy

- **Unit & regression tests (hermetic, `t.TempDir()`, no host `~/.ctx` or `.worktrees/`):**
  - `internal/api`: test source secret/URL userinfo redaction (`GET`/`POST /api/v1/sources`), repo registration no-auto-approve + URI validation + `RemoteURLs`/`ArchitectureJSON` secret scanning, `/mcp` OpenViking actor identity propagation, ADR approve RBAC (`member`/`viewer`/`agent` -> `403`, human `admin` -> `200`), admission actor spoofing overwrite, `approveProposalCore` scoped URI/provenance/events/`SetTaskRepositories`, striped mutex O(1) locking for action pages, and `uiNotificationReadStore` TTL + caps eviction.
  - `internal/mcp`: test `sdd_list_adrs` and `sdd_get_adr` with `X-CTX-Repo-ID`, `repo_name`, and `project_id` isolation (blocking cross-project/cross-repo UUID lookup).
  - `internal/contextpack`: test `resolveTaskAndSpec` no-fallback when `repoName != ""`, `combinedPinnedURIs` isolation against cross-project/cross-repo URIs and prefix pins, `buildC4L1ArchitectureOverview` `ProjectID` filtering, UTF-8 Cyrillic truncation in `ApplyLayeredBudget`, and degraded BM25 hit retention below cosine `0.35` in both `Assemble` and `HybridSearch`.
  - `internal/openviking`: test `BatchPutResources` fail-closed `EnforceProvenance` (zero HTTP requests on violation), `BM25Index.Search` retaining matches with BM25 score `< 0.35`, and UTF-8 Cyrillic truncation in `summarizeForBM25`.
  - `cmd/ctx-serve`: test `/install.sh` rejecting shell-injection `Host` headers (`400`) and accepting valid host/IPv4/IPv6/port values (`200`), plus `/downloads/{file}` accepting `ctx-windows-amd64.exe`, `ctx-windows-arm64.exe`, `ctx-serve-windows-amd64.exe` and rejecting invalid Windows names.
- **Full repository gates:**
  - `go test -race ./internal/api/... ./internal/mcp/... ./internal/contextpack/... ./internal/openviking/... ./cmd/ctx-serve/...`
  - `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`)
  - `ctx agent arch check --dir .`
