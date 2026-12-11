# Tasks: SDD-101 Unified CTX Hub URLs -- Wave 2

All tests MUST be hermetic (`t.TempDir()`, `CTX_HOME`/`HOME` isolation, in-memory `store.NewMemoryStore()` or ephemeral PostgreSQL 17) and MUST NOT read or mutate host `~/.ctx` or active `.worktrees/`.

## Vertical Slices

### Slice 1: URL Builder List Helpers and Route Scope Context (`internal/contracts`, `internal/api`)
- [x] Add thin stdlib-only fail-closed helpers `URLProjectADRs(project)`, `URLProjectProposals(project)`, and `URLRepoADRs(project, repo)` in `internal/contracts/weburl.go` and cover them in `internal/contracts/weburl_test.go`.
- [x] Add request-scoped route isolation helpers (`routeScopeMode`, `resolvedRouteScope`, `withResolvedRouteScope`, `resolvedRouteScopeFromCtx`) in `internal/api/repo_scope.go` and `internal/api/url_resolver.go` so hierarchical routes and direct entity links NEVER read or overwrite `ctx_repo`.
- [x] Add fail-closed segment guard middlewares `requireValidProjectSegment` (`contracts.ValidateProjectSegment` + JSON `wantsJSONResponse` 404 guard) and `requireValidRepoSlugSegment` (`contracts.ValidateRepoSlug`) plus entity-to-canonical-URL resolvers (`resolveTaskCanonicalURL`, `resolveSpecCanonicalURL`, `resolveADRCanonicalURL`, `resolveProposalCanonicalURL`, `resolveActionPageCanonicalURL`, `resolveReviewCanonicalURL`, `isSpecAccessible`, `buildRedirectLocation`).
- [x] Verify: `go test -race ./internal/contracts ./internal/api -run 'TestURL|TestReserved|TestRouteScope'`.

### Slice 2: Global Projects Directory, Project Overview, and Repository Overview Views (`internal/api/views`, `internal/api`)
- [x] Create pure-Go `templ` views (zero inline `style=""`, strict CSP, Warm Stone/Terracotta tokens):
  - `internal/api/views/projects.templ` (`GET /projects`)
  - `internal/api/views/project_overview.templ` (`GET /{project}`)
  - `internal/api/views/repo_overview.templ` (`GET /{project}/{repo}`)
  - `internal/api/views/disambiguation.templ` (shared ACL-filtered disambiguation picker with `data-disambiguation="true"`)
- [x] Run `templ generate` to regenerate `*_templ.go` files.
- [x] Wire `GET /projects`, `GET /{project}`, and `GET /{project}/{repo}` in `internal/api/unified_routes.go` and mount `registerUnifiedURLRoutes(r, deps)` at the end of `NewRouter` in `internal/api/server.go` (strictly after static routes and before `NotFound`).
- [x] Verify: `go test -race ./internal/api -run 'TestProjectsDirectory|TestProjectAndRepoOverview|TestReservedPrefix'`.

### Slice 3: Project-Scoped and Repository-Scoped List and Detail Routes (`internal/api`)
- [x] Refactor list handlers (`handleGetTasksHTML`, `handleGetSpecsHTML`, `handleGetProposalsHTML`, `handleGetArchitectureHTML`, `handleGetADRsHTML`, `handleGetAgentsHTML`, `handleGetEventsHTML`, `handleGetTimelineHTML`) to accept explicit URL-derived `resolvedRouteScope` (ignoring `ctx_repo` when `routeScopeExplicit` is set, keeping legacy `?repo=` > `ctx_repo` behavior intact for flat list routes).
- [x] Ensure `/<project>/tasks` and `/<project>/<repo>/tasks` generate canonical `/<project>/tasks/<ticket_or_uuid>` item links so a shared multi-repository task opens by the identical project URL from both repository task lists.
- [x] Implement project-scoped detail routes:
  - `GET /{project}/tasks/{key_or_id}` (case-insensitive `GetTaskByProjectTicket` + canonical casing `302`, UUID -> `302` to `ticket_key` when set, cross-project mismatch -> `404`), plus `POST /{project}/tasks/{key_or_id}/reply` and `POST /{project}/tasks/{key_or_id}/subscription`.
  - `GET /{project}/adrs/{id}` (platform ADR `200`, service ADR in same project `302` to `/{project}/{repo}/adrs/{id}`, wrong project `404`).
  - `GET /{project}/proposals/{id}` (verify project ownership -> `200`, else `404`).
  - `GET /{project}/pages/{id}` (verify `canAccessTaskMail` AND project ownership -> `200`, else unified `404`).
  - `GET /{project}/reviews/{key_or_id}` (case-insensitive `ticket_key` and UUID canonicalization `302` preserving `?snapshot=` and `?return_to=`, cross-project mismatch -> `404`).
- [x] Implement repository-scoped detail routes:
  - `GET /{project}/{repo}/specs/{slug}` (resolve via `GetRepositoryByProjectSlug` + `GetSpecByRepoSlug`, verify `isSpecAccessible`, render `SpecDetailPage` with repo badge, revision badge, and revision links).
  - `GET /{project}/{repo}/adrs/{id}` (service ADR for repo `200`, platform ADR in same project `302` to `/{project}/adrs/{id}`, wrong repo/project `404`).
- [x] Verify: `go test -race ./internal/api -run 'TestHierarchical|TestSharedMultiRepoTask|TestTicketKeyCanonicalization'`.

### Slice 4: Immutable Spec Revision Viewer and Spec Card Context (`internal/api/specs_page.go`, `internal/api/views/spec_detail.templ`)
- [x] Update `views.SpecDetailPageData` and `internal/api/views/spec_detail.templ` to render:
  - Visible source repository badge (`data-spec-repo-badge="true"`), spec ID/slug, and revision indicator (`data-spec-revision-badge="true"`).
  - Immutable historical revision banner (`data-spec-revision-banner="true"`) with direct link (`data-spec-latest-link="true"`) to the current/latest version when viewing `.../revisions/{rev}`.
  - Passport revision list linking to immutable revision URLs (`URLSpecRevision`), disabling mutable head-only actions on historical revisions.
- [x] Run `templ generate`.
- [x] Implement `GET /{project}/{repo}/specs/{slug}/revisions/{rev}` and `GET /specs/{slug}/revisions/{rev}` using `deps.Repo.GetSpecRevision` and `deps.Repo.ListSpecRevisions`, validating `rev >= 1` and `isSpecAccessible`, returning `404` on missing/invalid/revoked revisions.
- [x] Verify: `go test -race ./internal/api -run 'TestSpecRevisionViewer|TestGlobalSpecRevision'`.

### Slice 5: Legacy Flat Route 302 Redirects, ACL-Filtered Disambiguation, and SDD-97 Direct Link Isolation (`internal/api`)
- [x] Update legacy flat detail handlers (`/tasks/{id_or_ticket}`, `/specs/{slug_or_uuid}`, `/specs/{slug_or_uuid}/revisions/{rev}`, `/adrs/{id}`, `/proposals/{id}`, `/pages/{id}`, `/reviews/{id}`, `/review/{id}`) so they:
  - Authenticate strictly before any DB read (in-place `renderLoginPage` on unauthenticated HTML requests; reload returns to exact direct URL after login).
  - NEVER read or set `ctx_repo` cookie.
  - Perform ACL / exposure checks BEFORE emitting any `302 Found` or building disambiguation candidates.
  - Emit `302 Found` (`Cache-Control: no-store`) to canonical `internal/contracts` URLs preserving safe query params (such as `?snapshot=`, `?view=`, `?return_to=`).
  - Render `200 OK` `views.DisambiguationPage` when multiple accessible objects match a legacy `/specs/{slug}`, `/specs/{slug}/revisions/{rev}`, or `/tasks/{ticket}` path (and resolve directly when only 1 object is accessible).
  - Return unified `404 Not Found` for nonexistent, ACL-denied, or revoked/quarantined objects.
- [x] Update `TestUIErrorPages_UnknownBrowserRoutes` (`internal/api/error_pages_test.go`) and `TestLegacyShortRoutesReturn404` (`internal/api/canonical_urls_test.go`) per the modified `web-ui-and-design-system` specification to verify auth-first zero-oracle behavior on bare `/{project}`/`/{project}/{repo}` alongside `404` on structurally unknown/reserved paths, JSON `404`, and authenticated unknown/legacy-short paths.
- [x] Verify: `go test -race ./internal/api -run 'TestLegacyRedirect|TestDisambiguation|TestSDD97|TestSDD25|TestUIErrorPages|TestLegacyShortRoutes'`.

### Slice 6: Comprehensive Acceptance Tests and Full Verification Suite
- [x] Create `internal/api/sdd101_wave2_test.go` covering every Scenario in `specs/web-ui-and-design-system/spec.md`, including:
  - `SDD-25` link opened with conflicting `ctx_repo` cookie (cookie untouched) AND in a clean session after in-place login reload to `/revisions/2`.
  - Same spec `slug` across two repositories having distinct canonical URLs and legacy `/specs/{slug}` showing disambiguation.
  - Shared multi-repo task opening from both repo task lists at unified `/<project>/tasks/<ticket>`.
  - Reserved/unknown paths (`/api/tasks`, `/downloads/ctx`, `/install.sh`, `/unknown/repo/specs/x`, `/payments/tasks/specs`) never breaking system routes and returning `404`.
  - Existence-oracle tests: ACL-denied action page returns `404` (no `302`), revoked/quarantined spec hidden from disambiguation and returns `404`, unauthenticated probes to existing vs nonexistent projects return identical `#login-form`.
  - CSP, `Cache-Control: no-store`, and zero inline `style=""` assertions on all new SSR views (`/projects`, `/<project>`, `/<project>/<repo>`, revision viewer, disambiguation).
- [x] Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate --dir .`).
- [x] Run `ctx agent arch check --dir .` and confirm `c3_status == passed` with zero modifications to `openspec/architecture.yaml`.

## Scenario -> Test Mapping

| Capability | Scenario | Automated Test(s) | Package |
|------------|----------|-------------------|---------|
| `web-ui-and-design-system` | Global projects directory and project-scoped routes render canonical views | `TestSDD101Wave2_ProjectsDirectoryAndProjectRoutes` | `internal/api` |
| `web-ui-and-design-system` | Case-insensitive ticket key and UUID canonicalize via 302 on project task and review routes | `TestSDD101Wave2_TicketKeyAndUUIDCanonicalization` | `internal/api` |
| `web-ui-and-design-system` | Shared multi-repository task opens via unified project task URL from both repository lists | `TestSDD101Wave2_SharedMultiRepoTaskUnifiedURL` | `internal/api` |
| `web-ui-and-design-system` | Identical spec slug across two repositories resolves to distinct repository-scoped URLs | `TestSDD101Wave2_SameSlugAcrossReposDistinctURLs` | `internal/api` |
| `web-ui-and-design-system` | Global specification without repo_name renders directly at /specs/{slug} and /specs/{slug}/revisions/{rev} | `TestSDD101Wave2_GlobalSpecAndRevisionDirectRender` | `internal/api` |
| `web-ui-and-design-system` | Reserved Level-1 and Level-2 segments return 404 without hijacking system routes | `TestSDD101Wave2_ReservedSegmentsDoNotHijackSystemRoutes` | `internal/api`, `cmd/ctx-serve` |
| `web-ui-and-design-system` | Unknown project, unknown repository, or cross-project entity mismatch returns 404 | `TestSDD101Wave2_UnknownProjectRepoAndCrossProject404` | `internal/api` |
| `web-ui-and-design-system` | Pinned spec revision renders immutable snapshot with repository badge and link to latest version | `TestSDD101Wave2_SpecRevisionImmutableViewer` | `internal/api` |
| `web-ui-and-design-system` | Nonexistent, invalid, or revoked-material spec revision returns 404 | `TestSDD101Wave2_SpecRevisionInvalidAndRevoked404` | `internal/api` |
| `web-ui-and-design-system` | Direct link from SDD-25 ignores conflicting ctx_repo cookie and preserves cookie untouched | `TestSDD101Wave2_SDD25DirectLinkCookieIsolation` | `internal/api` |
| `web-ui-and-design-system` | Clean unauthenticated session renders in-place login and reloads exact direct revision URL after login | `TestSDD101Wave2_CleanSessionInPlaceLoginReload` | `internal/api` |
| `web-ui-and-design-system` | Legacy flat direct entity link ignores ctx_repo cookie when resolving target | `TestSDD101Wave2_LegacyDirectLinksIgnoreCookie` | `internal/api` |
| `web-ui-and-design-system` | Legacy flat routes redirect 302 to canonical URLs while preserving query parameters | `TestSDD101Wave2_LegacyFlatRoutes302AndQueryPreservation` | `internal/api` |
| `web-ui-and-design-system` | Ambiguous legacy /specs/{slug} renders pure-Go templ disambiguation page for accessible specs | `TestSDD101Wave2_LegacySpecDisambiguation` | `internal/api` |
| `web-ui-and-design-system` | Ambiguous legacy /tasks/{ticket} across projects renders disambiguation page | `TestSDD101Wave2_LegacyTaskTicketDisambiguation` | `internal/api` |
| `web-ui-and-design-system` | Unauthorized or revoked target returns unified 404 and never leaks in 302 Location or disambiguation | `TestSDD101Wave2_NoExistenceOracleACLAndRevoked` | `internal/api` |
| `web-ui-and-design-system` | Hierarchical path scope overrides ctx_repo cookie without mutating it | `TestSDD101Wave2_PathScopeOverridesCookie` | `internal/api` |
| `web-ui-and-design-system` | Legacy flat list pages retain ?repo= over ctx_repo resolution priority | `TestGlobalRepoSwitcherAndIsolation` | `internal/api` |
| `web-ui-and-design-system` | Hierarchical detail routes serve 200 OK while legacy flat routes redirect 302 and single-letter routes return 404 | `TestSDD101Wave2_HierarchicalCanonicalAndLegacyCompat`, `TestLegacyShortRoutesReturn404` | `internal/api` |
| `web-ui-and-design-system` | Structurally unknown or reserved browser routes and authenticated unknown projects return styled 404 HTML | `TestUIErrorPages_UnknownBrowserRoutes`, `TestSDD101Wave2_AuthFirstZeroProjectOracle` | `internal/api` |
| `web-ui-and-design-system` | API routes and Accept application/json requests to missing browser paths return 404 JSON | `TestUIErrorPages_APIRoutesAndAcceptJSONStayJSON` | `internal/api` |
