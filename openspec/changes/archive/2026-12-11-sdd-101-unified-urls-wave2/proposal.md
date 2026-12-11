# Proposal: SDD-101 Unified CTX Hub URLs -- Wave 2 (Hierarchical Routing, SDD-97 Cookie Isolation, Spec Revisions, 302 Redirects, and Disambiguation)

## Why

Wave 1 (`sdd-101-unified-urls-wave1`, merged to `main`) established the zero-collision Level-1/Level-2 reserved segment registries, the canonical pure-Go URL builder in `internal/contracts`, the pre-migration collision audit, and PostgreSQL 17 / `MemoryStore` persistence for `repositories.project_id`/`repo_slug`, `spec_revisions`, `specs.project_id`/`repo_id`, and `tasks.project_key` with case-insensitive `ticket_key` lookup.

However, the CTX Hub HTTP router (`internal/api`) still exposes only flat global SSR routes (`/tasks/{id}`, `/specs/{slug}`, `/adrs/{id}`, `/proposals/{id}`, `/pages/{id}`, `/reviews/{id}`) and resolves `/specs/{slug}` using the `ctx_repo` cookie. This leaves four user-visible and security gaps documented in `SDD-101` (`d09807e9-eead-4f21-804e-867b839cbf7e`) and `SDD-97` (`2fa3768c`):

1. **No hierarchical project or repository browser routes.** Users cannot navigate directly to `/projects`, `/<project>/...`, or `/<project>/<repo>/...`, cannot address tasks by human-readable case-insensitive `ticket_key` (such as `/<project>/tasks/SDD-25`), and cannot open a shared multi-repository task at a single canonical project URL from either repository's task list.
2. **Direct links still depend on implicit `ctx_repo` cookie state (`SDD-97`).** Opening a shared specification link while another project or repository is selected in `ctx_repo` can fail with `404` or resolve the wrong document, and unauthenticated users following deep links must land back on the exact direct URL after in-place login without being sent to `/inbox`.
3. **Immutable historical spec revisions are not browser-addressable.** Wave 1 persists immutable snapshots in `spec_revisions`, but there are no SSR routes (`/<project>/<repo>/specs/<slug>/revisions/<rev>` and `/specs/<slug>/revisions/<rev>`) or revision banner UI to inspect pinned versions alongside their source repository badge and a link to the latest head version.
4. **Legacy flat links lack safe canonical redirects and ACL-filtered disambiguation.** Existing bookmarks and links (`/tasks/{id_or_ticket}`, `/specs/{slug_or_uuid}`, `/adrs/{id}`, `/proposals/{id}`, `/pages/{id}`, `/reviews/{id}`) need deterministic `302 Found` redirection to canonical URLs, a pure-Go `templ` disambiguation picker when a slug or ticket is ambiguous across accessible objects, and a unified `404 Not Found` response when an object does not exist or is denied by ACL so no existence oracle is exposed.

This change implements **Wave 2 of 3** for `SDD-101`: activating hierarchical chi/SSR routing, `SDD-97` direct-link cookie isolation, immutable spec revision viewing, compatibility `302` redirects, and ACL-filtered disambiguation while preserving legacy flat list pages until Wave 3 performs full UI/API/CLI/MCP link switchover.

## Three-Wave Delivery Map

| Wave | Change Slug | Scope | Dependencies |
|------|-------------|-------|--------------|
| **Wave 1 (merged)** | `sdd-101-unified-urls-wave1` | Reserved L1/L2 segment registries, canonical URL builder in `internal/contracts`, collision audit, PG 17 migration + `sqlc` + `MemoryStore` parity for `repositories.repo_slug`, `spec_revisions`, `specs.project_id`/`repo_id`, and `tasks.project_key`. | None |
| **Wave 2 (this change)** | `sdd-101-unified-urls-wave2` | Hierarchical chi/SSR routes (`/<project>/...`, `/<project>/<repo>/...`, `/projects`, global `/specs/{slug}/revisions/{rev}`), `SDD-97` direct-link isolation from `ctx_repo`, in-place login reload on deep links, immutable spec revision viewer with repo/revision badges and latest-version banner, legacy flat `302 Found` redirects with query preservation, and pure-Go `templ` disambiguation without existence oracle. | Wave 1 |
| **Wave 3 (planned)** | `sdd-101-unified-urls-wave3` | Full switchover of global Web UI templates, sidebar navigation, HTMX links, Cmd+K search, REST API path fields, CLI/TUI output, MCP responses, and outbound notifications to unified URLs; deprecation of cookie-driven flat list routing. | Wave 2 |

## What Changes (Wave 2)

1. **Hierarchical Chi/SSR Routes and Projects Directory (`internal/api`, `internal/api/views`):**
   - Register `GET /projects` directory listing accessible projects with direct links to `/<project>` and `/<project>/<repo>`.
   - Register project-scoped routes: `/<project>`, `/<project>/tasks`, `/<project>/tasks/{key_or_id}` (case-insensitive `ticket_key` -> `302` to canonical casing; UUID -> `302` to `ticket_key` when present), `/<project>/architecture`, `/<project>/specs`, `/<project>/adrs`, `/<project>/adrs/{id}`, `/<project>/proposals`, `/<project>/proposals/{id}`, `/<project>/pages/{id}`, `/<project>/reviews/{key_or_id}`, `/<project>/agents`, `/<project>/events`, `/<project>/timeline`.
   - Register repository-scoped routes: `/<project>/<repo>`, `/<project>/<repo>/architecture`, `/<project>/<repo>/specs`, `/<project>/<repo>/specs/{slug}`, `/<project>/<repo>/specs/{slug}/revisions/{rev}`, `/<project>/<repo>/adrs`, `/<project>/<repo>/adrs/{id}`, `/<project>/<repo>/tasks` (linking shared tasks to `/<project>/tasks/<ticket_or_uuid>`), `/<project>/<repo>/proposals`, `/<project>/<repo>/agents`, `/<project>/<repo>/events`.
   - Support global repo-less specifications at `GET /specs/{slug}` and `GET /specs/{slug}/revisions/{rev}`.
   - Enforce fail-closed Level-1/Level-2 reserved segment guards (`contracts.ValidateProjectSegment`, `contracts.ValidateRepoSlug`) so system routes (`/api/...`, `/mcp`, `/assets/...`, `/inbox`, `/install.sh`, `/downloads/...`) can never be shadowed and reserved/unknown segments return `404 Not Found`.
2. **Direct-Link Cookie Isolation and In-Place Login Reload (`SDD-97`):**
   - Ensure all hierarchical routes and all legacy flat detail routes NEVER consult `ctx_repo` to resolve target entities and NEVER overwrite `ctx_repo` via `Set-Cookie`.
   - Authenticate strictly before database reads on all browser routes and serve in-place `renderLoginPage` (`#login-form`) so after login the browser reloads the exact requested direct URL without redirecting to `/inbox`.
3. **Immutable Spec Revision Viewer (`internal/api/specs_page.go`, `internal/api/views/spec_detail.templ`):**
   - Render immutable snapshots from `spec_revisions` (`GetSpecRevision`) on `/<project>/<repo>/specs/{slug}/revisions/{rev}` and `/specs/{slug}/revisions/{rev}`.
   - Display explicit source repository badge, spec ID/slug, and pinned revision indicator in the spec card and Passport sidebar, plus an immutable revision banner linking to the latest current version (and disabling head-only mutation buttons on historical revisions).
4. **Backward Compatibility: `302 Found` Redirects and ACL-Filtered Disambiguation (`internal/api`, `internal/api/views/disambiguation.templ`):**
   - Resolve legacy flat detail routes (`/tasks/{id_or_ticket}`, `/specs/{slug_or_uuid}`, `/specs/{slug_or_uuid}/revisions/{rev}`, `/adrs/{id}`, `/proposals/{id}`, `/pages/{id}`, `/reviews/{id}`, `/review/{id}`) without `ctx_repo`.
   - Emit `302 Found` to canonical `internal/contracts` URLs (preserving query params such as `?snapshot=...` and `?view=...`) when an accessible object is uniquely resolved.
   - Render a pure-Go `templ` disambiguation screen (`views.DisambiguationPage`) listing only actor-accessible candidates when a legacy `/specs/{slug}` (or `/specs/{slug}/revisions/{rev}` or `/tasks/{ticket}`) is ambiguous across repositories or projects.
   - Return unified `404 Not Found` for nonexistent, ACL-denied, revoked, or quarantined objects (zero existence oracle).
5. **Minor Builder Helpers (`internal/contracts/weburl.go`):**
   - Add thin stdlib-only helpers `URLProjectADRs`, `URLProjectProposals`, and `URLRepoADRs` matching Wave 1's fail-closed builder pattern.

## Boundaries & Constraints

- **Pure Go 1.26+ single `go.mod`:** All routing, handlers, and SSR pages (`a-h/templ`) are pure Go with zero Node.js, Bun, TypeScript, or Python runtimes.
- **Two binaries preserved:** `cmd/ctx` and `cmd/ctx-serve` architecture remains unchanged; `cmd/ctx-serve`'s `registerDistributionRoutes` (`/install.sh`, `/downloads/{file}`, `/api/v1/version`) remains fully intact and unshadowed.
- **C3 architectural boundaries (`openspec/architecture.yaml`):** Zero edits to `openspec/architecture.yaml`. Routing and `templ` views remain inside component `api` (`internal/api`, `internal/api/views`); URL builders remain inside stdlib-only leaf `contracts` (`internal/contracts`).
- **PostgreSQL 17 & `MemoryStore` parity:** Wave 2 builds directly on Wave 1's `PGStore`/`MemoryStore` methods (`GetRepositoryByProjectSlug`, `ListRepositoriesByProject`, `GetSpecRevision`, `ListSpecRevisions`, `GetTaskByProjectTicket`) without requiring new database migrations.
- **OpenViking AGPL-3.0 boundary:** Unchanged; agents never write directly to `viking://resources/`, and all shared context publication continues through `control-plane` governance.
- **Security, CSP, and privacy:** Strict `Content-Security-Policy`, `Cache-Control: no-store`, zero inline `style=""`, auth strictly before DB queries, zero existence oracle, and zero raw PII/credentials/prompts in logs or audit events.

## Non-Goals (Deferred to Wave 3)

- Replacing all global list-page links, sidebar links, Cmd+K search result URLs, REST API response fields (`thread_path`, `page_path`), CLI/TUI output, MCP tool URLs, and outbound notification templates across the entire codebase (Wave 3).
- Removing legacy flat list routes (`/tasks`, `/specs`, `/proposals`, `/adrs`, `/architecture`, `/agents`, `/events`, `/timeline`) or removing `POST /ui/repo` cookie switching on flat list pages (Wave 3).
- Adding new PostgreSQL schema migrations (all required tables, columns, and indexes were delivered in Wave 1).
