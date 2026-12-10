# Capability: ui-sse-repo-isolation

Strict, universal repository and project scope isolation (`ActiveScope`: `<org>/<repo>` and `project:<namespace>`) across SSE event streaming, browser `BroadcastChannel` refresh coordination, Cmd+K global search, UI notifications, decision queue navigation, and path/proposal attribution.

## ADDED Requirements

### Requirement: Universal ActiveScope resolution for org/repo and project:<namespace>

`resolveActiveRepo` and `repoScopeResolver` MUST resolve the active operational scope using the priority order `?repo=` query parameter > `ctx_repo` cookie > empty (unscoped), supporting both repository scopes (`<org>/<repo>` or `<repo>`) and project namespace scopes (`project:<namespace>`) without hardcoding any specific repository or project names.

#### Scenario: Explicit query parameter overrides ctx_repo cookie
- **GIVEN** an HTTP request with cookie `ctx_repo=org-a/repo-a` and query parameter `?repo=org-b/repo-b`
- **WHEN** the active scope is resolved
- **THEN** the active scope is `org-b/repo-b`

#### Scenario: Project namespace scope matches repositories belonging to that project
- **GIVEN** repositories `org-a/repo-a` (with `project_id: alpha`) and `org-b/repo-b` (with `project_id: beta`)
- **WHEN** the active scope is `project:alpha`
- **THEN** entities belonging to `org-a/repo-a` or `project_id: alpha` match the active scope, and entities belonging to `org-b/repo-b` or `project_id: beta` do not match

#### Scenario: Explicit all scope disables filtering
- **GIVEN** an HTTP request with cookie `ctx_repo=org-a/repo-a` and query parameter `?repo=all`
- **WHEN** the active scope is resolved
- **THEN** the active scope is empty and entities from all repositories and projects match

### Requirement: Scope-filtered SSE stream on GET /api/v1/events

`GET /api/v1/events` MUST filter emitted SSE events by the caller's active `ctx_repo` / `?repo=` scope (supporting `<org>/<repo>` and `project:<namespace>`). When a scope is active, events belonging to another repository or project MUST NOT be emitted to the stream, while the server cursor MUST still advance past skipped events without breaking `recovery.v1` epoch or retention boundary checks. When no scope is set, all ACL-permitted events MUST continue to be emitted.

#### Scenario: Scoped SSE stream excludes events from another repository
- **GIVEN** events exist for `org-a/repo-a` and `org-b/repo-b`
- **WHEN** a client requests `GET /api/v1/events?once=true&repo=org-a/repo-a` (or sends cookie `ctx_repo=org-a/repo-a`)
- **THEN** the SSE stream emits only events matching `org-a/repo-a` and omits events from `org-b/repo-b`

#### Scenario: Scoped SSE stream supports project namespace filtering
- **GIVEN** events exist for `project:alpha` (`org-a/repo-a`) and `project:beta` (`org-b/repo-b`)
- **WHEN** a client requests `GET /api/v1/events?once=true&repo=project:alpha`
- **THEN** the SSE stream emits only events matching `project:alpha` and omits events from `project:beta`

#### Scenario: Unscoped SSE stream preserves unfiltered behavior for daemons
- **GIVEN** events exist for `org-a/repo-a` and `org-b/repo-b`
- **WHEN** a client requests `GET /api/v1/events?once=true` without `?repo=` or `ctx_repo`
- **THEN** the SSE stream emits ACL-permitted events from both repositories

### Requirement: Scope-isolated BroadcastChannel and SSE refresh in 30_sse_refresh.js

`internal/api/templates/ui/30_sse_refresh.js` MUST bind its SSE subscription URL, Web Lock name, and `BroadcastChannel` channel/payload to the active scope (`org/repo`, `project:<namespace>`, or `all`) so that events from another repository or project never trigger soft-refreshes, counter updates, or toast notifications in a tab scoped to a different repository or project.

#### Scenario: BroadcastChannel isolates tabs with different active scopes
- **GIVEN** Tab A is rendered with active scope `org-a/repo-a` and Tab B is rendered with active scope `org-b/repo-b`
- **WHEN** an SSE event arrives in Tab B for `org-b/repo-b` and is broadcast on its `BroadcastChannel`
- **THEN** Tab A does not receive or process the broadcast and does not trigger a soft-refresh or toast

#### Scenario: SSE client propagates active scope to /api/v1/events
- **GIVEN** a page rendered with active scope `project:alpha`
- **WHEN** `30_sse_refresh.js` opens the SSE connection
- **THEN** the request URL includes `repo=project%3Aalpha` (in addition to cursor parameters)

### Requirement: Scope-aware UI global search on GET /api/v1/ui/search

`GET /api/v1/ui/search` (Cmd+K) MUST respect the active `ctx_repo` / `?repo=` scope (supporting `<org>/<repo>` and `project:<namespace>`) for `next_inbox_item` and all returned search groups, in addition to existing actor ACL enforcement.

#### Scenario: Cmd+K search returns only items in active repository scope
- **GIVEN** tasks and proposals matching query `"deploy"` exist in both `org-a/repo-a` and `org-b/repo-b`
- **WHEN** an authenticated actor calls `GET /api/v1/ui/search?q=deploy` with cookie `ctx_repo=org-a/repo-a` (or `?repo=org-a/repo-a`)
- **THEN** `next_inbox_item` and every group in the response contain only items belonging to `org-a/repo-a`

#### Scenario: Cmd+K search respects project namespace scope
- **GIVEN** tasks matching query `"audit"` exist in `project:alpha` and `project:beta`
- **WHEN** an authenticated actor calls `GET /api/v1/ui/search?q=audit&repo=project:alpha`
- **THEN** the response contains only items belonging to `project:alpha`

### Requirement: Scope-aware UI notifications on GET /api/v1/ui/notifications

`GET /api/v1/ui/notifications` and `POST /api/v1/ui/notifications/read-all` MUST respect the active `ctx_repo` / `?repo=` scope so that notification items and `unread_count` reflect only the active repository or project.

#### Scenario: Notification list and unread count are filtered by active scope
- **GIVEN** an actor has 1 unread notification in `org-a/repo-a` and 2 unread notifications in `org-b/repo-b`
- **WHEN** the actor calls `GET /api/v1/ui/notifications` with cookie `ctx_repo=org-a/repo-a`
- **THEN** `unread_count` is `1` and `items` contains only the notification from `org-a/repo-a`

### Requirement: Scope-aware decision queue in resolveDecisionQueue

`resolveDecisionQueue` (used by `/pages/{id}` and `/reviews/{id}`) MUST respect the active `ctx_repo` / `?repo=` scope so that `NextURL`, `NextTitle`, and `Remaining` only include actionable decisions from the active repository or project.

#### Scenario: Decision queue on /pages/{id} skips decisions from other repositories
- **GIVEN** an actor has open action pages in `org-a/repo-a` (`page-a1`, `page-a2`) and in `org-b/repo-b` (`page-b1`)
- **WHEN** `resolveDecisionQueue` is evaluated while viewing `page-a1` with active scope `org-a/repo-a`
- **THEN** `Remaining` is `1` and `NextURL` points to `page-a2`, excluding `page-b1`

#### Scenario: Decision queue on /reviews/{id} respects project namespace scope
- **GIVEN** an admin has pending reviews in `project:alpha` and `project:beta`
- **WHEN** `resolveDecisionQueue` is evaluated with active scope `project:alpha`
- **THEN** only pending reviews and open action pages in `project:alpha` are counted and linked

### Requirement: Accurate org/repo extraction in extractRepoFromPath

`extractRepoFromPath` MUST preserve two-segment `<org>/<repo>` identifiers when parsing `repos/<org>/<repo>/...` paths instead of truncating at the first slash after `repos/`.

#### Scenario: Two-segment org/repo path is preserved
- **GIVEN** a canonical path `viking://resources/repos/org-a/repo-a/specs/auth/spec.md`
- **WHEN** `extractRepoFromPath` is called
- **THEN** it returns `org-a/repo-a`

#### Scenario: Single-segment repo path continues to work
- **GIVEN** a canonical path `viking://resources/repos/solo-repo/specs/auth/spec.md`
- **WHEN** `extractRepoFromPath` is called
- **THEN** it returns `solo-repo`

### Requirement: Explicit proposal attribution without title substring matching

`ProposalRepo` MUST NOT perform substring matching against `ProposalRecord.Title`. Proposal scope attribution MUST use explicit task-to-repository links, explicit `repo_name` / `project_id` metadata, or canonical `SpecID` path extraction.

#### Scenario: Proposal title mentioning another repo does not misattribute scope
- **GIVEN** known repositories `org-a/repo-a` and `org-b/repo-b`, and a proposal with `repo_name: "org-a/repo-a"` (or linked to a task in `org-a/repo-a`) whose title is `"Sync contract with repo-b"`
- **WHEN** `ProposalRepo` and `MatchesProposal` are evaluated
- **THEN** the proposal is attributed to `org-a/repo-a` and does NOT match `org-b/repo-b`

#### Scenario: Unlinked proposal without explicit repo_name/project_id or canonical SpecID is not matched by title substring
- **GIVEN** a known repository `org-b/repo-b` and a proposal with empty `TaskUUID`, empty `repo_name`, empty `project_id`, non-repo `SpecID`, and title `"Notes about repo-b"`
- **WHEN** `ProposalRepo` is called
- **THEN** it returns `""` and `MatchesProposal` returns `false` for active scope `org-b/repo-b`
