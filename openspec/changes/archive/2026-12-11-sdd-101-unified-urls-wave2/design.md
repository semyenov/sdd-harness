# Design: SDD-101 Unified CTX Hub URLs -- Wave 2

## 1. Architectural Context and C3 Boundaries (`openspec/architecture.yaml`)

Wave 2 operates strictly inside existing C3 components without editing `openspec/architecture.yaml`:

| Component | Packages | Wave 2 Responsibilities | New External Deps |
|-----------|----------|-------------------------|-------------------|
| `contracts` (leaf, stdlib-only) | `internal/contracts` | Add thin fail-closed helpers `URLProjectADRs(project)`, `URLProjectProposals(project)`, `URLRepoADRs(project, repo)` alongside existing Wave 1 builders in `weburl.go`. | None |
| `api` | `internal/api`, `internal/api/views` | Register hierarchical chi routes (`/{project}/...`, `/{project}/{repo}/...`, `/projects`, `/specs/{slug}/revisions/{rev}`), implement `project`/`repo`/entity canonical resolvers, `SDD-97` cookie-isolated request scope, immutable spec revision rendering, legacy flat `302` redirector, and pure-Go `templ` views (`projects.templ`, `project_overview.templ`, `repo_overview.templ`, `disambiguation.templ`, updated `spec_detail.templ`). | None |
| `store` | `internal/store` | Reused as-is from Wave 1 (`GetRepositoryByProjectSlug`, `ListRepositoriesByProject`, `GetSpecRevision`, `ListSpecRevisions`, `GetTaskByProjectTicket`, `GetSpecByRepoSlug`, `ListAllSpecs`, `GetTask`, `ListTasks`, `GetADR`, `ListADRs`, `GetProposal`, `GetActionPage`, `GetMaterial`). No schema migration needed. | None |

**OpenViking AGPL-3.0 boundary:** Unchanged. All SSR routes read governance-approved state from `control-plane`'s `store.Repository` (PostgreSQL 17 / `MemoryStore`) and never bypass `control-plane` or permit direct agent writes to `viking://resources/`.

## 2. Chi Route Registration Order and Protection Against System Prefix Hijacking

### 2.1 Registration Sequence in `internal/api/server.go`

In `NewRouter(deps Dependencies)`:

1. **Static assets and health:** `registerStaticAssetRoutes(r)` (`/assets/...`), Huma `GET /health`, Huma `/docs`, `/schemas/...`, `/openapi.json`, `/openapi.yaml`.
2. **All Huma REST API routes:** `/api/v1/...` (plus chi routes `/api/v1/recovery/...`, `/api/v1/events`, `/api/v1/audit/batch`).
3. **MCP endpoint:** `r.Handle("/mcp", ...)`.
4. **Global and legacy flat SSR routes:**
   - `/`, `/inbox`, `/inbox/preview`, `/ui/repo`, `/team`, `/team/actors/...`, `/projects` (new in Wave 2).
   - Legacy flat lists and POST mutation routes: `/tasks`, `/specs`, `/specs/maintainers`, `/specs/maintainers/delete`, `/proposals`, `/adrs`, `/architecture`, `/agents`, `/events`, `/timeline`, `/leases/release`, `/handoffs/{id}/...`.
   - Legacy flat detail routes (upgraded in Wave 2 to `302` / disambiguation / global spec):
     - `GET /tasks/{task_id}` (now accepts UUID or case-insensitive `ticket_key`)
     - `GET /specs/{slug}` (global repo-less spec `200`, repo-scoped `302`, ambiguous `200` disambiguation)
     - `GET /specs/{slug}/revisions/{rev}` (new in Wave 2: global revision `200`, repo-scoped `302`, ambiguous `200` disambiguation)
     - `GET /adrs/{id}`
     - `GET /proposals/{id}`
     - `GET /pages/{id}`
     - `GET /reviews/{id}` and `GET /review/{id}`
   - Existing POST detail action routes (`/tasks/{task_id}/reply`, `/tasks/{task_id}/subscription`, `/proposals/{id}/open-decision`, `/proposals/{id}/approve`, `/proposals/{id}/reject`, `/specs/{slug}/open-decision`, `/pages/{id}/respond`) remain registered so existing forms and CSRF flows keep working seamlessly.
5. **Hierarchical routes registered LAST via `registerUnifiedURLRoutes(r, deps)`:**
   - Placed strictly AFTER all static Level-1 routes and BEFORE `r.NotFound` / `r.MethodNotAllowed`.
   - Interaction with `cmd/ctx-serve/main.go`: `registerDistributionRoutes(router, cfg.DownloadsDir)` mounts `/api/v1/version`, `/install.sh`, and `/downloads/{file}` on the returned `chi.Router`. In chi v5's radix tree, literal static segments (`install.sh`, `downloads`, `api`) ALWAYS have higher matching priority than parameter nodes (`{project}`). Moreover, because `install.sh`, `downloads`, and `api` are in `contracts.ReservedProjectSegments()`, even when `registerDistributionRoutes` is not called (such as in `api.NewRouter` unit tests), the fail-closed `{project}` guard rejects them with `404 Not Found` before auth or DB access.

### 2.2 Complete Hierarchical Route Tree

Inside `registerUnifiedURLRoutes(r chi.Router, deps Dependencies)`:

```text
GET  /projects

r.Route("/{project}", func(pr chi.Router) {
    pr.Use(requireValidProjectSegment(deps))

    // Project overview
    pr.Get("/", handleGetProjectOverviewHTML)

    // Project-scoped literal sub-routes (Level-2 reserved segments, matched BEFORE /{repo})
    pr.Get("/tasks", handleGetProjectTasksHTML)
    pr.Get("/tasks/{key_or_id}", handleGetProjectTaskHTML)
    pr.Post("/tasks/{key_or_id}/reply", handlePostProjectTaskReplyHTML)
    pr.Post("/tasks/{key_or_id}/subscription", handlePostProjectTaskSubscriptionHTML)
    pr.Get("/architecture", handleGetProjectArchitectureHTML)
    pr.Get("/specs", handleGetProjectSpecsHTML)
    pr.Get("/adrs", handleGetProjectADRsHTML)
    pr.Get("/adrs/{id}", handleGetProjectADRDetailHTML)
    pr.Get("/proposals", handleGetProjectProposalsHTML)
    pr.Get("/proposals/{id}", handleGetProjectProposalDetailHTML)
    pr.Get("/pages/{id}", handleGetProjectActionPageHTML)
    pr.Get("/reviews/{key_or_id}", handleGetProjectReviewHTML)
    pr.Get("/agents", handleGetProjectAgentsHTML)
    pr.Get("/events", handleGetProjectEventsHTML)
    pr.Get("/timeline", handleGetProjectTimelineHTML)

    // Repository-scoped routes (guarded by ValidateRepoSlug)
    pr.Route("/{repo}", func(rr chi.Router) {
        rr.Use(requireValidRepoSlugSegment(deps))

        rr.Get("/", handleGetRepoOverviewHTML)
        rr.Get("/architecture", handleGetRepoArchitectureHTML)
        rr.Get("/specs", handleGetRepoSpecsHTML)
        rr.Get("/specs/{slug}", handleGetRepoSpecDetailHTML)
        rr.Get("/specs/{slug}/revisions/{rev}", handleGetRepoSpecRevisionHTML)
        rr.Get("/adrs", handleGetRepoADRsHTML)
        rr.Get("/adrs/{id}", handleGetRepoADRDetailHTML)
        rr.Get("/tasks", handleGetRepoTasksHTML)
        rr.Get("/proposals", handleGetRepoProposalsHTML)
        rr.Get("/agents", handleGetRepoAgentsHTML)
        rr.Get("/events", handleGetRepoEventsHTML)
    })
})
```

### 2.3 Two-Layer Protection Against Reserved Prefix Collisions

1. **Chi radix-tree precedence:** Every static Level-1 prefix (`/api/...`, `/inbox`, `/tasks`, `/specs`, `/adrs`, `/proposals`, `/pages`, `/reviews`, `/agents`, `/events`, `/timeline`, `/architecture`, `/team`, `/projects`, `/mcp`, `/assets/...`, `/health`, `/install.sh`, `/downloads/...`) is matched before `/{project}`. Inside `/{project}`, every static Level-2 sub-route (`/tasks`, `/specs`, `/adrs`, `/architecture`, `/proposals`, `/pages`, `/reviews`, `/agents`, `/events`, `/timeline`) is matched before `/{repo}`.
2. **Fail-closed segment middleware (`requireValidProjectSegment` and `requireValidRepoSlugSegment`):**
   - `requireValidProjectSegment` reads `chi.URLParam(req, "project")` and checks `contracts.ValidateProjectSegment(project)`. If it returns ANY error (`ErrReservedProjectSegment` or `ErrInvalidURLSegment`), the middleware immediately calls `renderErrorPage(w, req, deps, http.StatusNotFound, "")` without calling `authenticateHTTPRequest` or touching `deps.Repo`.
     - Example: `GET /api/tasks` is not a registered Huma endpoint, so chi falls into `/{project}/tasks` with `project="api"`. `ValidateProjectSegment("api")` fails with `ErrReservedProjectSegment` -> immediate `404 Not Found` (JSON because `/api/...` triggers `wantsJSONResponse`).
     - Example: `GET /inbox/unknown` or `GET /BadCase/tasks` -> immediate `404 Not Found`.
   - `requireValidRepoSlugSegment` reads `chi.URLParam(req, "repo")` and checks `contracts.ValidateRepoSlug(repo)`. If it returns ANY error (`ErrReservedRepoSegment` or `ErrInvalidURLSegment`), the middleware immediately calls `renderErrorPage(w, req, deps, http.StatusNotFound, "")`.
     - Example: `GET /payments/tasks/specs` falls into `/{project}/{repo}/specs` with `repo="tasks"`. `ValidateRepoSlug("tasks")` fails with `ErrReservedRepoSegment` -> immediate `404 Not Found`.
   - **JSON client guard on browser SSR routes:** In `requireValidProjectSegment`, if `wantsJSONResponse(req)` is true (e.g., `GET /nonexistent` with `Accept: application/json`), return `renderErrorPage(w, req, deps, http.StatusNotFound, "")` so JSON clients receive `404 application/problem+json` rather than an HTML login page.

## 3. Project, Repository, and Entity Canonical Resolver (`internal/api/url_resolver.go`)

### 3.1 Context-Carried Explicit Scope (Strict `SDD-97` Cookie Isolation)

Introduce a request-scoped override value in `internal/api/repo_scope.go` (or `url_resolver.go`):

```go
type routeScopeMode int

const (
    routeScopeLegacy routeScopeMode = iota // Flat list routes: ?repo= > ctx_repo > ""
    routeScopeExplicit                     // Hierarchical routes: strictly URL-derived scope, NEVER ctx_repo
    routeScopeDirectEntity                 // Direct entity detail links: NEVER ctx_repo
)

type resolvedRouteScope struct {
    Mode      routeScopeMode
    ProjectID string // canonical lowercase project_id
    RepoSlug  string // canonical lowercase repo_slug (empty for project-scoped)
    RepoID    string // registered repositories.repo_id (empty for project-scoped)
    ActiveVal string // "project:<project>" or "<repo_id>" or ""
}
```

**Isolation invariants (`SDD-97`):**
- On `routeScopeExplicit` and `routeScopeDirectEntity` requests:
  1. Handlers MUST NEVER call `resolveActiveRepo(req)` to look up or filter the target entity.
  2. Handlers MUST NEVER emit `Set-Cookie` for `ctx_repo`.
  3. `buildNavShellForRequest` receives `navShellOpts{ActiveRepo: scope.ActiveVal, CurrentPath: currentRequestPath(req)}` for hierarchical routes so the sidebar reflects the URL's project/repo context visually while leaving the user's `ctx_repo` cookie completely untouched. For legacy direct entity links that redirect `302`, no shell is rendered; for global repo-less `/specs/{slug}` (or legacy fallback renders), `ctx_repo` is never used to resolve or block the document.

### 3.2 Project and Repository Existence Resolution (Strictly Post-Auth)

All existence checks happen strictly AFTER `authenticateHTTPRequest` succeeds:

- **`resolveProjectExists(ctx, repo, project string) ([]store.RepositoryRecord, bool, error)`:**
  1. Calls `repo.ListRepositoriesByProject(ctx, project)`. If `len(repos) > 0`, returns `(repos, true, nil)`.
  2. Otherwise checks whether any task (`ListTasks(ctx, TaskFilter{ProjectKey: project, Limit: 1})`), ADR (`ListADRs(ctx, ADRFilter{ProjectID: project})`), or spec with matching `project_id` exists for `project`. If none exist, returns `(nil, false, nil)` -> handler renders `404 Not Found`.
- **`resolveProjectRepo(ctx, repo, project, repoSlug string) (*store.RepositoryRecord, error)`:**
  1. Calls `repo.GetRepositoryByProjectSlug(ctx, project, repoSlug)`.
  2. Maps `store.ErrNotFound` -> `404 Not Found`.

### 3.3 Entity-to-Canonical-URL Resolvers

Each resolver determines the canonical path via `internal/contracts` builders and validates actor access BEFORE any redirect or render:

| Entity | Canonical Ownership Resolution | Access / Visibility Check Before 302 or Render |
|--------|--------------------------------|------------------------------------------------|
| **Task** (`contracts.Task`) | `project = lower(task.ProjectKey)`; if empty, derive from `ListTaskRepositories(task.ID)` primary repo -> `GetRepository(repoID).ProjectID`. Leaf = `task.TicketKey` if non-empty, else `task.ID`. Builder: `contracts.URLProjectTask(project, leaf)`. | Authenticated actor. On `/{project}/tasks/{key_or_id}`, verify resolved `project == pathProject` (mismatch -> `404`). |
| **Spec** (`store.SpecRecord`) | If `spec.RepoName == "" && spec.RepoID == ""`: global spec -> `contracts.URLGlobalSpec(spec.Slug)` (or `URLGlobalSpecRevision`). Else: look up `repoRec` via `GetRepository(repoIDOrName)` -> `project = repoRec.ProjectID`, `repoSlug = repoRec.RepoSlug` (fallback `DeriveRepoSlug` + `spec.ProjectID`). Builder: `contracts.URLRepoSpec(project, repoSlug, spec.Slug)` (or `URLRepoSpecRevision`). | Check `isSpecAccessible(ctx, repo, spec)`: if `spec.SourceMaterialID != ""`, load `GetMaterial(spec.SourceMaterialID)` and require `mat != nil && mat.Exposure == ExposureActive && (mat.Zone == ZoneConfirmed || mat.Zone == ZoneTeam)`. Inaccessible specs are excluded from both direct resolution and disambiguation (treated identically to nonexistent -> `404`). |
| **ADR** (`contracts.ADR`) | `project = lower(adr.ProjectID)`. If `adr.Scope == ADRScopeService`: resolve `repoRec` via `GetRepository(adr.RepoName)` -> `repoSlug = repoRec.RepoSlug`. Builder: `contracts.URLADR(project, repoSlug, adr.Scope, adr.ID)`. | Authenticated actor. On project/repo ADR detail route, verify `project` (and `repo_id` for repo ADR) matches; if service ADR requested at `/{project}/adrs/{id}` (same project), `302` to `/{project}/{repo}/adrs/{id}`; if platform ADR requested at `/{project}/{repo}/adrs/{id}` (same project), `302` to `/{project}/adrs/{id}`; wrong project or wrong repo -> `404`. |
| **Proposal** (`store.ProposalRecord`) | `project = lower(pr.ProjectID)`; if empty and `pr.TaskUUID != ""`, resolve from task's `project_key`; if empty and `pr.RepoName != ""`, resolve from `GetRepository(pr.RepoName).ProjectID`. Builder: `contracts.URLProjectProposal(project, pr.ID)`. | Authenticated actor. On `/{project}/proposals/{id}`, verify `project == pathProject` (mismatch -> `404`). |
| **Action Page** (`store.ActionPage`) | Resolve linked task (`GetTask(page.TaskID)`) -> task's `project_key` (or primary repo's `project_id`). Builder: `contracts.URLProjectPage(project, page.ID)`. | **Mandatory ACL before 302 or render:** `canAccessTaskMail(ctx, repo, res.Actor, page.Audience, page.CreatedBy, page.RecipientActorID, page.TaskID)`. Denied -> unified `404 Not Found` (never `302`, never `403`). On `/{project}/pages/{id}`, also verify `project == pathProject`. |
| **Review** (`contracts.Task` + `?snapshot=`) | Same project/leaf resolution as Task. Builder: `contracts.URLProjectReview(project, leaf)` + preserve raw query params (`snapshot`, `return_to`). | Authenticated actor. On `/{project}/reviews/{key_or_id}`, verify `project == pathProject` (mismatch -> `404`). |

### 3.4 Query Parameter Preservation on `302 Found`

Helper `buildRedirectLocation(canonicalPath string, origQuery url.Values, dropKeys ...string) string`:
- Copies `origQuery`, removes any keys in `dropKeys` (specifically `"repo"` when redirecting legacy `/specs/{slug}?repo=...` to `/<project>/<repo>/specs/{slug}`).
- Guarantees `canonicalPath` starts with `/` and never `//` (preventing open redirects).
- Appends `?` + `q.Encode()` when non-empty.
- Always sets `Cache-Control: no-store` and returns `http.StatusFound` (`302`).

### 3.5 Case-Insensitive Ticket Lookup and UUID Canonicalization

On `GET /{project}/tasks/{key_or_id}` and `GET /{project}/reviews/{key_or_id}`:
1. Validate `{key_or_id}` with `contracts.ValidateURLLeafIdentifier` (invalid -> `404`).
2. If `{key_or_id}` parses as UUID (`uuid.Parse`):
   - Load `task, err := deps.Repo.GetTask(ctx, parsed.String())`. If `ErrNotFound` -> `404`.
   - Verify resolved task project equals `project` -> if mismatch -> `404`.
   - If `task.TicketKey != ""` -> `302 Found` to `URLProjectTask(project, task.TicketKey)` (or `URLProjectReview`) preserving query params!
   - Else -> render `200 OK` directly at `/{project}/tasks/{uuid}` (or `/{project}/reviews/{uuid}`).
3. Else (ticket key path):
   - Load `task, err := deps.Repo.GetTaskByProjectTicket(ctx, project, keyOrID)` (case-insensitive lookup from Wave 1). If `ErrNotFound` -> `404`.
   - If `keyOrID != task.TicketKey` (for example `sdd-25` vs canonical `SDD-25`) -> `302 Found` to `URLProjectTask(project, task.TicketKey)` (or `URLProjectReview`) preserving query params!
   - Else -> render `200 OK` directly!

## 4. Immutable Spec Revision Rendering and Spec Card Context

### 4.1 Handler Flow (`handleGetRepoSpecRevisionHTML` and `handleGetGlobalSpecRevisionHTML`)

1. Authenticate (`authenticateHTTPRequest` -> `renderLoginPage` if unauthenticated).
2. Validate `{slug}` (`ValidateURLLeafIdentifier`) and parse `{rev}` via `strconv.ParseInt(rawRev, 10, 64)` requiring `rev >= 1` (invalid -> `404`).
3. Resolve owning spec:
   - Repo route: `repoRec := GetRepositoryByProjectSlug(ctx, project, repo)` -> `spec := GetSpecByRepoSlug(ctx, repoRec.RepoID, slug)`.
   - Global route: resolve accessible specs matching `slug` without `ctx_repo` (if unique global spec -> use it; if unique repo-scoped spec -> verify `GetSpecRevision` exists then `302` to `URLRepoSpecRevision`; if multiple accessible specs -> render disambiguation linking each to its `.../revisions/{rev}`; else `404`).
4. Verify `isSpecAccessible(ctx, deps.Repo, spec)` -> if false -> `404`.
5. Load immutable snapshot `revRec, err := deps.Repo.GetSpecRevision(ctx, spec.ID, rev)` -> if `ErrNotFound` -> `404`.
6. Load all available revisions `revisions, _ := deps.Repo.ListSpecRevisions(ctx, spec.ID)` for Passport revision navigation links.
7. Render `views.SpecDetailPage` populated from `revRec`:
   - `BodyHTML` rendered from `revRec.BodyMarkdown` (immutable snapshot, NOT `spec.BodyText`).
   - `Revision = revRec.Revision`, `LatestRevision = spec.Revision`, `IsPinnedRevision = true`, `IsHistoricalRevision = revRec.Revision < spec.Revision`.
   - `SpecID = spec.ID`, `ProjectID = project`, `RepoSlug = repo`, `RepoName = spec.RepoName`, `RepoSpecsURL` (`URLRepoSpecs(project, repo)` when repo-scoped).
   - `LatestSpecURL` (`URLSpec(project, repo, spec.Slug)`), `CanonicalPath` (`URLSpecRevision(project, repo, spec.Slug, revRec.Revision)`).
   - `CurrentSHA256 = revRec.ContentSHA256`, `Status = string(revRec.Status)`, `ApprovedBy = revRec.ApprovedBy`, `UpdatedAt = revRec.CreatedAt`.
   - `CanOpenDecision = false` when `IsHistoricalRevision` is true (cannot open a new decision against a superseded snapshot).

### 4.2 UI Elements in `internal/api/views/spec_detail.templ`

- **Visible Repo & Revision Context Bar** (rendered visibly inside `<article>`, NOT hidden inside `sr-only`):
  - Source repository badge (`data-spec-repo-badge="true"`): displays `data.RepoName` (linking to `data.RepoSpecsURL`) or `"Глобальная спецификация"` for repo-less global specs.
  - Pinned/current revision badge (`data-spec-revision-badge="true"`): displays `rev {Revision}` and links to `/revisions/{Revision}`, alongside exact spec identifier (`data.SpecID` / `data.Slug`).
- **Immutable Revision Banner** (rendered when `data.IsPinnedRevision == true`, `data-spec-revision-banner="true"`):
  - Displays a calm terracotta/stone notice stating that the user is viewing immutable revision `rev {Revision}` (and whether newer revision `rev {LatestRevision}` exists).
  - Contains a prominent direct link (`href={data.LatestSpecURL}`, `data-spec-latest-link="true"`) to the current/latest version of the specification.
- **Passport Sidebar Additions:**
  - Displays `ID`, `Репозиторий` (if repo-scoped), `Ревизия` (`rev N` + link to pinned revision URL), and compact list of available revisions linking to `.../revisions/{r}`.
- **Design invariants:** Zero inline `style=""`, strict CSP compliance, `Cache-Control: no-store`.

## 5. Pure-Go `templ` Views Added in Wave 2

All new templates live under `internal/api/views/` (regenerated with `templ generate`), wrap `views.BaseLayout`, follow Warm Stone/Terracotta tokens, zero inline `style=""`, and zero external URLs:

1. **`internal/api/views/projects.templ` (`GET /projects`):**
   - Renders `ProjectsPage(data ProjectsPageData, assets AssetPaths)`.
   - Displays each project as a `.tg-ucard` card with project slug (`/<project>`), repository count, and direct links to its repositories (`/<project>/<repo>`).
   - Centered empty state when no projects are registered yet.
2. **`internal/api/views/project_overview.templ` (`GET /{project}`):**
   - Renders `ProjectOverviewPage(data ProjectOverviewPageData, assets AssetPaths)`.
   - Shows project title/slug, quick section navigation links (`/{project}/tasks`, `/{project}/architecture`, `/{project}/specs`, `/{project}/adrs`, `/{project}/proposals`, `/{project}/agents`, `/{project}/events`, `/{project}/timeline`), and `.tg-ucard` cards for each repository in the project (`/{project}/{repo}`).
3. **`internal/api/views/repo_overview.templ` (`GET /{project}/{repo}`):**
   - Renders `RepoOverviewPage(data RepoOverviewPageData, assets AssetPaths)`.
   - Shows repository metadata (`repo_id`, `project_id`, `repo_slug`, `stack`, `kind`, `default_branch`) and direct links to `/{project}/{repo}/architecture`, `/{project}/{repo}/specs`, `/{project}/{repo}/adrs`, `/{project}/{repo}/tasks`, `/{project}/{repo}/proposals`, `/{project}/{repo}/agents`, `/{project}/{repo}/events`.
4. **`internal/api/views/disambiguation.templ` (ambiguous `/specs/{slug}`, `/specs/{slug}/revisions/{rev}`, `/tasks/{ticket}`):**
   - Renders `DisambiguationPage(data DisambiguationPageData, assets AssetPaths)` with `data-disambiguation="true"` and HTTP status `200 OK`, `Cache-Control: no-store`.
   - Lists ONLY actor-accessible matching candidates (sorted deterministically by project, repo, title/id).
   - Each candidate card displays entity badge (spec/task), project badge, repository badge (or global badge), title, status, revision (if spec), and a direct link to the candidate's canonical URL built via `internal/contracts`.
   - Never displays counts or placeholders for hidden/unauthorized/revoked items.

## 6. Security, Auth-First Ordering, and Zero Existence Oracle

1. **Authentication strictly before database queries:**
   - Every browser SSR route (`GET /projects`, `GET /{project}`, `GET /{project}/...`, `GET /{project}/{repo}`, `GET /{project}/{repo}/...`, `GET /specs/{slug}`, `GET /specs/{slug}/revisions/{rev}`, and all legacy flat detail routes) executes `authenticateHTTPRequest` BEFORE querying `deps.Repo`.
   - Unauthenticated browser requests (HTML) receive `renderLoginPage(w, req.Context())` (`200 OK`, `#login-form`, `Cache-Control: no-store`, strict CSP). `loginSubmitScript` submits credentials to `POST /api/v1/auth/session` and executes `window.location.reload()`, reloading the exact requested direct URL (never redirecting to `/inbox`).
   - Because auth occurs before project/repo/entity lookup, unauthenticated probes against `/payments`, `/nonexistent`, `/payments/ledger/specs/secret/revisions/2`, or `/pages/<uuid>` produce byte-identical login responses (zero unauthenticated existence oracle).
2. **Unified `404 Not Found` for authenticated missing/denied objects:**
   - Once authenticated, nonexistent projects, nonexistent repositories, cross-project mismatches, nonexistent specs/revisions/tasks/ADRs/proposals/pages/reviews, ACL-denied action pages (`!canAccessTaskMail`), and specs backed by revoked/quarantined materials ALL return identical `404 Not Found` (`renderErrorPage`).
   - Legacy flat routes NEVER issue a `302 Found` redirect for an inaccessible object (preventing project/slug leakage via the `Location` header).
   - Disambiguation pages filter candidates through the exact same accessibility predicates BEFORE checking `len(candidates)`:
     - `0` accessible -> `404 Not Found`
     - `1` accessible -> direct `302 Found` (or `200 OK` if global spec)
     - `>1` accessible -> `200 OK` `DisambiguationPage` containing only those accessible items.
3. **Reserved segment & malformed path defense:**
   - All reserved L1/L2 segments and invalid characters (`..`, `/`, `\`, `%`, uppercase, whitespace) are rejected at the route middleware layer before auth or DB lookup, returning `404 Not Found` (HTML for browsers, JSON for `/api/...` and `Accept: application/json`).
4. **In-place login and CSRF preservation:**
   - All `POST` endpoints (`POST /{project}/tasks/{key_or_id}/reply`, `POST /{project}/tasks/{key_or_id}/subscription`, and existing `POST` routes) enforce human cookie session + constant-time CSRF token validation + non-viewer RBAC + fail-closed secret/PII scanner (`deps.Scanner`).
5. **No PII or secrets in logs/audit events:**
   - Route handlers and error pages never log raw tokens, cookies, PII, or Markdown bodies; `sanitizeErrorPath` truncates paths safely on error views.

## 7. Failure Modes and Compatibility Fallbacks

1. **Legacy unmigrated rows without `project_key` / `project_id`:**
   - If a legacy task, proposal, action page, review, or ADR has empty/invalid project metadata such that `internal/contracts` URL builder returns an error during legacy flat route handling, the handler safely falls back to rendering the detail page `200 OK` in place instead of returning `500 Internal Server Error` or causing a redirect loop.
2. **Database/store errors during lookup:**
   - Only `store.ErrNotFound` maps to `404 Not Found`. Unexpected store failures map to `500 Internal Server Error` via standalone `renderErrorPage` without leaking internal DB errors.
3. **Existing flat list pages and `TestLegacyShortRoutesReturn404` / `TestUIErrorPages_UnknownBrowserRoutes`:**
   - Flat list pages (`/tasks`, `/specs`, `/proposals`, `/adrs`, `/architecture`, `/agents`, `/events`, `/timeline`, `/inbox`) keep working with `?repo=` > `ctx_repo` until Wave 3.
   - Because `/{project}` and `/{project}/{repo}` are now valid auth-first browser routes, existing tests `TestUIErrorPages_UnknownBrowserRoutes` and `TestLegacyShortRoutesReturn404` are updated in accordance with the modified `web-ui-and-design-system` specification to verify:
     - Unauthenticated structurally unknown/reserved routes (`/nonexistent/unknown/path`, `/api/tasks`, `/t/some-task-id/reply`) return `404` HTML without DB lookup.
     - Unauthenticated `Accept: application/json` on `/nonexistent` returns `404` JSON.
     - Authenticated requests to unknown projects/repos and removed single-letter routes (`/nonexistent`, `/t/some-task-id`, `/s/some-spec-slug`, `/p/some-page-id`, `/r/some-review-id`) return `404` HTML.
     - Unauthenticated requests to valid-shape `/payments` vs `/nonexistent` both render in-place `#login-form` (zero unauthenticated existence oracle).
