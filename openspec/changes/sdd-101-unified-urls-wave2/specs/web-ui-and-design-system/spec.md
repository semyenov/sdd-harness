# Delta Specification: web-ui-and-design-system

## ADDED Requirements

### Requirement: Hierarchical Project, Repository, Global Projects Directory, and Global Spec SSR Routes
CTX Hub MUST serve pure-Go `templ` SSR routes implementing the unified hierarchical URL hierarchy built by `internal/contracts`, returning `Cache-Control: no-store`, strict `Content-Security-Policy`, and zero inline `style=""` attributes:
- **Global projects directory:** `GET /projects` MUST list all available projects with direct links to `/<project>` and their registered repositories `/<project>/<repo>`, independent of the `ctx_repo` cookie.
- **Project-scoped routes:** `GET /<project>`, `GET /<project>/tasks`, `GET /<project>/tasks/{key_or_id}`, `GET /<project>/architecture`, `GET /<project>/specs`, `GET /<project>/adrs`, `GET /<project>/adrs/{id}`, `GET /<project>/proposals`, `GET /<project>/proposals/{id}`, `GET /<project>/pages/{id}`, `GET /<project>/reviews/{key_or_id}`, `GET /<project>/agents`, `GET /<project>/events`, and `GET /<project>/timeline` MUST scope list views strictly to `<project>` and verify project ownership on detail views.
- **Case-insensitive ticket key and UUID canonicalization:** On `GET /<project>/tasks/{key_or_id}` and `GET /<project>/reviews/{key_or_id}`, the server MUST resolve `ticket_key` case-insensitively via `GetTaskByProjectTicket` and respond with `302 Found` to the canonical `ticket_key` casing when input casing differs, and MUST respond with `302 Found` to `/<project>/tasks/<ticket_key>` (or `/<project>/reviews/<ticket_key>`) when addressed by task UUID and `ticket_key` is non-empty, preserving safe query parameters (including `?snapshot=` and `?view=`).
- **Repository-scoped routes:** `GET /<project>/<repo>`, `GET /<project>/<repo>/architecture`, `GET /<project>/<repo>/specs`, `GET /<project>/<repo>/specs/{slug}`, `GET /<project>/<repo>/specs/{slug}/revisions/{rev}`, `GET /<project>/<repo>/adrs`, `GET /<project>/<repo>/adrs/{id}`, `GET /<project>/<repo>/tasks`, `GET /<project>/<repo>/proposals`, `GET /<project>/<repo>/agents`, and `GET /<project>/<repo>/events` MUST resolve the repository strictly by `GetRepositoryByProjectSlug(project, repo)`.
- **Shared multi-repository tasks:** `GET /<project>/<repo>/tasks` and `GET /<project>/tasks` MUST link each task card to its canonical project task URL `/<project>/tasks/<ticket_or_uuid>`, so a task linked to multiple repositories opens at one identical project URL from every associated repository task list.
- **Global specifications without `repo_name`:** `GET /specs/{slug}` and `GET /specs/{slug}/revisions/{rev}` MUST render global repo-less specifications directly with `200 OK`.

#### Scenario: Global projects directory and project-scoped routes render canonical views
- **GIVEN** an authenticated user and registered repositories under projects `payments` (`payments/ledger`, `payments/checkout`) and `core` (`core/gateway`)
- **WHEN** the user requests `GET /projects`, `GET /payments`, `GET /payments/tasks`, `GET /payments/architecture`, `GET /payments/specs`, `GET /payments/adrs`, `GET /payments/proposals`, `GET /payments/agents`, `GET /payments/events`, and `GET /payments/timeline`
- **THEN** `GET /projects` returns `200 OK` HTML containing direct links `/payments` and `/core`, `GET /payments` returns `200 OK` HTML listing `/payments/ledger` and `/payments/checkout`, every project sub-route returns `200 OK` scoped strictly to `payments`, and every response sets `Cache-Control: no-store`, strict CSP, and zero inline `style=""`.

#### Scenario: Case-insensitive ticket key and UUID canonicalize via 302 on project task and review routes
- **GIVEN** an authenticated user and a task in project `payments` with UUID `task-uuid-1` and canonical `ticket_key = "SDD-25"`
- **WHEN** the user requests `GET /payments/tasks/sdd-25?view=docs`, `GET /payments/tasks/<task-uuid-1>`, and `GET /payments/reviews/sdd-25?snapshot=<64hex>`
- **THEN** `GET /payments/tasks/sdd-25?view=docs` responds with `302 Found` and `Location: /payments/tasks/SDD-25?view=docs`, `GET /payments/tasks/<task-uuid-1>` responds with `302 Found` and `Location: /payments/tasks/SDD-25`, `GET /payments/reviews/sdd-25?snapshot=<64hex>` responds with `302 Found` and `Location: /payments/reviews/SDD-25?snapshot=<64hex>`, and requesting the canonical URLs responds with `200 OK`.

#### Scenario: Shared multi-repository task opens via unified project task URL from both repository lists
- **GIVEN** an authenticated user, two registered repositories `payments/ledger` (`repo_slug = "ledger"`) and `payments/billing` (`repo_slug = "billing"`) in project `payments`, and a single task `SDD-88` linked to both repositories in `task_repositories`
- **WHEN** the user requests `GET /payments/ledger/tasks` and `GET /payments/billing/tasks`
- **THEN** both responses return `200 OK` containing task `SDD-88` with the exact same link `href="/payments/tasks/SDD-88"`, and requesting `GET /payments/tasks/SDD-88` returns `200 OK` displaying the task thread.

#### Scenario: Identical spec slug across two repositories resolves to distinct repository-scoped URLs
- **GIVEN** an authenticated user and two specifications with the same `slug = "checkout-api"` owned by `payments/ledger` (content A) and `payments/billing` (content B)
- **WHEN** the user requests `GET /payments/ledger/specs/checkout-api` and `GET /payments/billing/specs/checkout-api`
- **THEN** `/payments/ledger/specs/checkout-api` renders content A with repository badge `payments/ledger` and canonical path `/payments/ledger/specs/checkout-api`, while `/payments/billing/specs/checkout-api` renders content B with repository badge `payments/billing` and canonical path `/payments/billing/specs/checkout-api`.

#### Scenario: Global specification without repo_name renders directly at /specs/{slug} and /specs/{slug}/revisions/{rev}
- **GIVEN** an authenticated user and a global specification with `repo_name = ""` and `slug = "platform-rules"` having immutable revisions 1 and 2
- **WHEN** the user requests `GET /specs/platform-rules` and `GET /specs/platform-rules/revisions/1`
- **THEN** both requests return `200 OK` without redirecting, rendering the current head on `/specs/platform-rules` and immutable revision 1 with a link to `/specs/platform-rules` on `/specs/platform-rules/revisions/1`.

### Requirement: Reserved Prefix Guard and Fail-Closed Project/Repository Resolution
Hierarchical route groups MUST validate `{project}` with `contracts.ValidateProjectSegment` and `{repo}` with `contracts.ValidateRepoSlug` before authentication or store queries so Level-1 and Level-2 reserved segments and malformed paths can never shadow platform routes (`/api/...`, `/mcp`, `/assets/...`, `/inbox`, `/projects`, `/team`, `/health`, `/install.sh`, `/downloads/...`) and MUST fail closed with `404 Not Found`. After authentication, any unknown project, unknown repository, or entity belonging to a different project or repository MUST return `404 Not Found`.

#### Scenario: Reserved Level-1 and Level-2 segments return 404 without hijacking system routes
- **GIVEN** a running CTX Hub router (including distribution routes `/install.sh` and `/downloads/{file}`) and a registered project `payments`
- **WHEN** a client requests `/api/tasks`, `/inbox/tasks`, `/payments/tasks/specs`, `/payments/overview`, `/BadCase/tasks`, and valid system routes `/health`, `/inbox`, `/install.sh`
- **THEN** `/api/tasks` returns `404 Not Found` JSON, `/inbox/tasks`, `/payments/tasks/specs`, `/payments/overview`, and `/BadCase/tasks` return `404 Not Found`, and `/health`, `/inbox`, and `/install.sh` continue serving their respective system handlers without interference.

#### Scenario: Unknown project, unknown repository, or cross-project entity mismatch returns 404
- **GIVEN** an authenticated user, project `payments` owning task `SDD-25` and repo `ledger`, and project `core` owning repo `gateway`
- **WHEN** the user requests `GET /unknown/repo/specs/x`, `GET /payments/missing-repo/specs/x`, `GET /core/tasks/SDD-25`, and `GET /core/tasks/<payments-task-uuid>`
- **THEN** every request returns `404 Not Found` and never discloses entities from another project.

### Requirement: Immutable Spec Revision Viewer with Source Repository and Revision Context
The SSR specification viewer MUST support immutable revision routes `GET /<project>/<repo>/specs/{slug}/revisions/{rev}` and `GET /specs/{slug}/revisions/{rev}` backed by `GetSpecRevision` and `ListSpecRevisions`:
- The viewer MUST render the immutable snapshot body, status, SHA-256, and approval metadata stored in `spec_revisions` for revision `{rev}`, even after subsequent edits advance the mutable head of the specification.
- Every specification detail page MUST visibly display an explicit source repository badge (`data-spec-repo-badge="true"`) and revision indicator (`data-spec-revision-badge="true"`) alongside the spec identifier.
- When rendering a pinned revision URL (`.../revisions/{rev}`), the page MUST display an immutable revision banner (`data-spec-revision-banner="true"`) with a direct link (`data-spec-latest-link="true"`) to the current/latest specification URL, and MUST disable mutable head-only actions (such as opening a new approval decision) when `{rev}` is older than the current head revision.
- Non-numeric, non-positive (`rev <= 0`), or nonexistent revision numbers, as well as specifications backed by revoked or quarantined source materials, MUST return `404 Not Found`.

#### Scenario: Pinned spec revision renders immutable snapshot with repository badge and link to latest version
- **GIVEN** an authenticated user and spec `checkout-api` in `payments/ledger` with immutable revision 2 containing `"Snapshot V2 content"` and current head revision 3 containing `"Head V3 content"`
- **WHEN** the user requests `GET /payments/ledger/specs/checkout-api/revisions/2`
- **THEN** the server returns `200 OK` rendering `"Snapshot V2 content"` (and NOT `"Head V3 content"`), displays the source repository badge for `payments/ledger`, displays the pinned revision badge for revision 2 and the exact spec ID, displays the immutable revision banner linking to `/payments/ledger/specs/checkout-api`, and omits the mutable head open-decision form.

#### Scenario: Nonexistent, invalid, or revoked-material spec revision returns 404
- **GIVEN** an authenticated user, spec `checkout-api` in `payments/ledger` with revisions 1..2, and spec `revoked-spec` whose `source_material_id` has `exposure = revoked`
- **WHEN** the user requests `GET /payments/ledger/specs/checkout-api/revisions/0`, `GET /payments/ledger/specs/checkout-api/revisions/99`, `GET /payments/ledger/specs/checkout-api/revisions/abc`, and `GET /payments/ledger/specs/revoked-spec/revisions/1`
- **THEN** every request returns `404 Not Found`.

### Requirement: Direct Link Isolation from ctx_repo Cookie and In-Place Login Reload (SDD-97)
Direct navigation to any hierarchical URL (`/<project>/...`, `/<project>/<repo>/...`) or any legacy flat entity link (`/specs/{slug_or_uuid}`, `/specs/{slug_or_uuid}/revisions/{rev}`, `/tasks/{id_or_ticket}`, `/adrs/{id}`, `/proposals/{id}`, `/pages/{id}`, `/reviews/{id}`, `/review/{id}`) MUST be completely isolated from the `ctx_repo` cookie:
- The server MUST NEVER read `ctx_repo` to resolve, filter, or reject the target entity on direct links.
- The server MUST NEVER emit a `Set-Cookie` header for `ctx_repo` when serving direct links or compatibility redirects.
- Unauthenticated HTML requests to direct links MUST render the isolated in-place login page (`renderLoginPage` with `#login-form`) strictly before querying the database, without redirecting to `/inbox` or `/login`, so after session creation via `POST /api/v1/auth/session` the browser reloads the exact requested direct URL.

#### Scenario: Direct link from SDD-25 ignores conflicting ctx_repo cookie and preserves cookie untouched
- **GIVEN** an authenticated user whose browser carries cookie `ctx_repo=other-project/other-repo` and a spec `sdd-25-spec` in `payments/ledger` pinned at revision 2 (referenced from `SDD-25`)
- **WHEN** the user requests `GET /payments/ledger/specs/sdd-25-spec/revisions/2` with cookie `ctx_repo=other-project/other-repo`
- **THEN** the server returns `200 OK` displaying the exact spec ID, source repository badge `payments/ledger`, and immutable revision 2 content, and the HTTP response contains NO `Set-Cookie` header modifying `ctx_repo`.

#### Scenario: Clean unauthenticated session renders in-place login and reloads exact direct revision URL after login
- **GIVEN** a clean browser session with no `sdd_session` cookie and no `ctx_repo` cookie, and spec `sdd-25-spec` in `payments/ledger` with immutable revision 2
- **WHEN** the unauthenticated user requests `GET /payments/ledger/specs/sdd-25-spec/revisions/2`, then posts valid credentials to `POST /api/v1/auth/session`, and reloads `GET /payments/ledger/specs/sdd-25-spec/revisions/2` with the issued `sdd_session` cookie
- **THEN** the initial unauthenticated request returns `200 OK` with `#login-form` and `window.location.reload()` (no `Location: /inbox` redirect and no spec content leaked), and the post-login reload of `/payments/ledger/specs/sdd-25-spec/revisions/2` returns `200 OK` rendering the exact spec ID, `payments/ledger` badge, and revision 2 snapshot.

#### Scenario: Legacy flat direct entity link ignores ctx_repo cookie when resolving target
- **GIVEN** an authenticated user with cookie `ctx_repo=other/repo` and a unique spec `billing-api` owned by `payments/ledger`
- **WHEN** the user requests `GET /specs/billing-api` with cookie `ctx_repo=other/repo`
- **THEN** the server ignores `ctx_repo`, responds with `302 Found` and `Location: /payments/ledger/specs/billing-api`, and emits no `Set-Cookie` header for `ctx_repo`.

### Requirement: Legacy Flat Route 302 Canonical Redirects and ACL-Filtered Disambiguation Without Existence Oracle
Legacy flat detail routes (`GET /tasks/{id_or_ticket}`, `GET /specs/{slug_or_uuid}`, `GET /specs/{slug_or_uuid}/revisions/{rev}`, `GET /adrs/{id}`, `GET /proposals/{id}`, `GET /pages/{id}`, `GET /reviews/{id}`, and `GET /review/{id}`) MUST provide backward compatibility without introducing an existence oracle:
- The server MUST authenticate the request strictly before querying the database.
- When the target identifier unambiguously matches a single object accessible to the current actor (and that object has valid canonical project/repo ownership), the server MUST respond with `302 Found` (`Cache-Control: no-store`) whose `Location` header is produced by `internal/contracts` and preserves safe query parameters (such as `?snapshot=...`, `?view=...`, `?return_to=...`, stripping only redundant `?repo=` when redirecting to a repo-scoped spec URL).
- When a legacy `/specs/{slug}`, `/specs/{slug}/revisions/{rev}`, or `/tasks/{ticket}` path matches multiple objects accessible to the current actor, the server MUST respond with `200 OK` (`Cache-Control: no-store`, strict CSP) rendering the pure-Go `templ` disambiguation page (`views.DisambiguationPage`, `data-disambiguation="true"`) containing ONLY candidates accessible to the current actor, each linking directly to its canonical URL.
- When an object does not exist, is denied by actor ACL (`canAccessTaskMail`), or is backed by revoked/quarantined material, the server MUST respond with unified `404 Not Found` and MUST NEVER emit a `302 Found` redirect, `403 Forbidden`, or disambiguation entry exposing the inaccessible object.

#### Scenario: Legacy flat routes redirect 302 to canonical URLs while preserving query parameters
- **GIVEN** an authenticated user with access to project `payments` and repo `payments/ledger`, containing task `SDD-25` (UUID `t1`), repo spec `checkout-api` (UUID `s1`, rev 2), platform ADR `adr1`, service ADR `adr2`, proposal `prop1`, action page `page1`, and review on task `t1`
- **WHEN** the user requests `GET /tasks/<t1>?view=docs`, `GET /tasks/sdd-25`, `GET /specs/<s1>`, `GET /specs/checkout-api/revisions/2`, `GET /adrs/<adr1>`, `GET /adrs/<adr2>`, `GET /proposals/<prop1>`, `GET /pages/<page1>?return_to=/inbox`, and `GET /reviews/<t1>?snapshot=<64hex>`
- **THEN** each route responds with `302 Found`, `Cache-Control: no-store`, and the exact canonical `Location`: `/payments/tasks/SDD-25?view=docs`, `/payments/tasks/SDD-25`, `/payments/ledger/specs/checkout-api`, `/payments/ledger/specs/checkout-api/revisions/2`, `/payments/adrs/<adr1>`, `/payments/ledger/adrs/<adr2>`, `/payments/proposals/<prop1>`, `/payments/pages/<page1>?return_to=%2Finbox`, and `/payments/reviews/SDD-25?snapshot=<64hex>`.

#### Scenario: Ambiguous legacy /specs/{slug} renders pure-Go templ disambiguation page for accessible specs
- **GIVEN** an authenticated user and two accessible specifications with `slug = "checkout-api"` in `payments/ledger` and `payments/billing`
- **WHEN** the user requests `GET /specs/checkout-api`
- **THEN** the server responds with `200 OK`, `Cache-Control: no-store`, strict CSP, `data-disambiguation="true"`, zero inline `style=""`, and direct links to both `/payments/ledger/specs/checkout-api` and `/payments/billing/specs/checkout-api`.

#### Scenario: Ambiguous legacy /tasks/{ticket} across projects renders disambiguation page
- **GIVEN** an authenticated user and two tasks with identical `ticket_key = "OPS-10"` in two distinct projects `payments` and `core`
- **WHEN** the user requests `GET /tasks/OPS-10`
- **THEN** the server responds with `200 OK` rendering the disambiguation page with direct links to `/payments/tasks/OPS-10` and `/core/tasks/OPS-10`.

#### Scenario: Unauthorized or revoked target returns unified 404 and never leaks in 302 Location or disambiguation
- **GIVEN** a restricted action page `page-secret` in project `payments` accessible only to `admin`, a revoked-material spec `shared-slug` in `payments/secret-repo`, and an active spec `shared-slug` in `payments/public-repo`
- **WHEN** a non-admin member requests `GET /pages/<page-secret>`, `GET /payments/pages/<page-secret>`, `GET /pages/<nonexistent-uuid>`, and `GET /specs/shared-slug`
- **THEN** `GET /pages/<page-secret>`, `GET /payments/pages/<page-secret>`, and `GET /pages/<nonexistent-uuid>` all return identical `404 Not Found` (zero `302` redirects and zero `Location` leakage), and `GET /specs/shared-slug` redirects `302 Found` directly to `/payments/public-repo/specs/shared-slug` without revealing `payments/secret-repo` in any disambiguation list.

## MODIFIED Requirements

### Requirement: Repository Resolution Priority
Hierarchical Web UI routes (`/<project>/...`, `/<project>/<repo>/...`) and direct entity detail links MUST resolve scope exclusively from explicit URL path segments or target entity ownership and MUST NEVER consult or overwrite the `ctx_repo` cookie. Legacy flat list pages (`/tasks`, `/specs`, `/proposals`, `/adrs`, `/architecture`, `/agents`, `/events`, `/timeline`, `/inbox`) MUST continue resolving the active repository with explicit URL query parameter `?repo=` taking precedence over the `ctx_repo` cookie until Wave 3 switchover.

#### Scenario: Hierarchical path scope overrides ctx_repo cookie without mutating it
- **GIVEN** an authenticated user with cookie `ctx_repo=core/gateway` and registered repositories `payments/ledger` and `core/gateway`
- **WHEN** the user requests `GET /payments/ledger/specs`
- **THEN** the page displays only specifications belonging to `payments/ledger` and emits no `Set-Cookie` header changing `ctx_repo`.

#### Scenario: Legacy flat list pages retain ?repo= over ctx_repo resolution priority
- **GIVEN** an authenticated user with cookie `ctx_repo=service-a`
- **WHEN** the user requests `GET /specs?repo=service-b` and `GET /tasks`
- **THEN** `GET /specs?repo=service-b` filters data for `service-b`, while `GET /tasks` filters data for `service-a` and shows `service-a` selected in the sidebar switcher.

### Requirement: Canonical Full URLs for All Web UI Detail Pages
All browser-facing detail pages MUST use unified hierarchical canonical resource URLs (`/<project>/tasks/{key_or_id}`, `/<project>/<repo>/specs/{slug}`, `/<project>/<repo>/specs/{slug}/revisions/{rev}`, `/<project>/pages/{id}`, `/<project>/reviews/{key_or_id}`, `/<project>/proposals/{id}`, `/<project>/adrs/{id}`, `/<project>/<repo>/adrs/{id}`, and `/specs/{slug}` / `/specs/{slug}/revisions/{rev}` for global repo-less specs). Legacy flat detail routes (`/tasks/{id_or_ticket}`, `/specs/{slug_or_uuid}`, `/pages/{id}`, `/reviews/{id}`, `/proposals/{id}`, `/adrs/{id}`) MUST provide `302 Found` canonical redirection (or disambiguation when ambiguous), and legacy single-letter short routes (`/t/{id}`, `/s/{slug}`, `/p/{id}`, `/r/{id}`) MUST NOT be registered on the router.

#### Scenario: Hierarchical detail routes serve 200 OK while legacy flat routes redirect 302 and single-letter routes return 404
- **GIVEN** an authenticated user and project `payments` with repository `payments/ledger` and entities (task `SDD-25`, spec `checkout-api`, action page, review, proposal, ADR)
- **WHEN** the user requests the hierarchical detail routes, the legacy flat detail routes, and removed legacy single-letter routes (`/t/some-task-id`, `/s/some-spec-slug`, `/p/some-page-id`, `/r/some-review-id`)
- **THEN** the hierarchical detail routes respond with `200 OK`, the legacy flat detail routes respond with `302 Found` pointing to the canonical hierarchical paths, and the removed legacy single-letter routes respond with `404 Not Found`.

### Requirement: Styled HTML Error Pages for Browser Routes
The Web UI SHALL render styled, theme-aware, CSP-compliant HTML error pages for HTTP 4xx and 5xx errors on browser routes (including structurally unknown or reserved routes, authenticated requests to missing projects/repositories/resources, forbidden actions, method not allowed, and server errors), while preserving the exact HTTP status code. To prevent an unauthenticated project/repository existence oracle, unauthenticated HTML requests to syntactically valid, non-reserved `/{project}` and `/{project}/{repo}` paths MUST render the isolated login form (`#login-form`) strictly before querying the database, while structurally invalid/reserved paths return `404` HTML immediately and `/api/...` or `Accept: application/json` clients receive `404` JSON.

#### Scenario: Structurally unknown or reserved browser routes and authenticated unknown projects return styled 404 HTML
- **GIVEN** a running CTX Hub server with project `payments`
- **WHEN** an unauthenticated browser requests `/nonexistent/unknown/path`, `/inbox/nonexistent`, and `/t/some-task-id/reply`, an authenticated browser requests `/nonexistent` and `/t/some-task-id`, and an unauthenticated browser requests `/payments` vs `/nonexistent`
- **THEN** the structurally unknown/reserved routes and authenticated unknown project/legacy-short routes return `404` styled Russian HTML with strict CSP and zero inline `style=""`, while unauthenticated HTML requests to `/payments` and `/nonexistent` both render `#login-form` identically without leaking project existence.

#### Scenario: API routes and Accept application/json requests to missing browser paths return 404 JSON
- **GIVEN** a running CTX Hub server
- **WHEN** a client requests `/api/v1/does-not-exist`, `/api/tasks`, or `/nonexistent` with `Accept: application/json`
- **THEN** every request responds with HTTP status `404` and a JSON `Content-Type` (`application/problem+json` or `application/json`) containing valid JSON rather than HTML.
