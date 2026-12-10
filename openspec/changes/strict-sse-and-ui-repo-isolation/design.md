# Design: strict-sse-and-ui-repo-isolation

## Architecture Overview

Every Web UI and live-update surface resolves a single normalized `ActiveScope` from the HTTP request using the existing priority order:

1. Explicit `?repo=` query parameter (highest priority).
2. `ctx_repo` cookie.
3. Empty string `""` (unscoped / all repositories, e.g., when `?repo=all` or no scope is set).

No repository names, organization names, or project namespaces are hardcoded anywhere in code, defaults, or configuration.

## 1. Universal ActiveScope Model (`internal/api/repo_scope.go`)

`ActiveScope` supports two structured scope kinds plus empty (all):

- **Repository scope (`<org>/<repo>` or single-segment `<repo>`)**: Matches entities whose explicit `repo_name` / `repo_id`, linked task repository, or canonical `repos/<org>/<repo>/...` path equals the normalized scope.
- **Project scope (`project:<namespace>`)**: Matches entities whose explicit `project_id` equals `<namespace>` OR whose repository belongs to `<namespace>` (via repository metadata `ProjectID` / namespace mapping in `store.RepositoryRecord`).

### Fixing `extractRepoFromPath`

Previously, `extractRepoFromPath` found `repos/` and returned only the first path segment (`before, _, hasSlash := strings.Cut(rest, "/")`), truncating `repos/<org>/<repo>/specs/...` to `<org>`.

Updated extraction rules:
- Locate `repos/` (case-insensitive).
- Split the remainder into path segments.
- If the first two segments form a valid `<org>/<repo>` (and the second segment is not a reserved non-repo marker such as `specs`, `proposals`, `tasks`, `changes`, `archive`, `docs`), extract `<org>/<repo>` when it matches a known two-segment repo or when the path has at least 2 segments before a known sub-path. Specifically:
  - First check against `knownRepos` (longest prefix match on `rest` at a segment boundary) so both `<org>/<repo>` and single-segment `<repo>` resolve deterministically.
  - If no `knownRepos` list is available or no known repo matches, extract `<seg0>/<seg1>` when `len(segments) >= 2` and `seg1` is not a well-known sub-directory (`specs`, `proposals`, `tasks`, `changes`, `archive`, `docs`), otherwise extract `seg0`.

### Replacing Substring Matching in `ProposalRepo`

Previously, `ProposalRepo` scanned `p.Title` with `strings.Contains(lowerTitle, ...)` against every known repository name and short name. This produced false positives when a proposal title mentioned another repository.

Updated attribution priority in `ProposalRepo` / `MatchesProposal`:
1. Explicit task-to-repository links via `p.TaskUUID` (`TaskRepos(p.TaskUUID)`).
2. Explicit structured fields on the proposal record (`repo_name` / `project_id`, when present on `store.ProposalRecord`).
3. Canonical path extraction from `p.SpecID` via `extractRepoFromPath` (never free-text substring search on `p.Title`).
4. If none of the above yield a repo/project, the proposal is unscoped (`""`) and MUST NOT match a non-empty `ActiveScope`.

## 2. SSE Stream Filtering (`GET /api/v1/events`)

In `internal/api/reliability_recovery.go`:
- Resolve `activeScope := resolveActiveRepo(req)` once at stream setup.
- When `activeScope == ""` (e.g., CLI/daemon clients or "All" scope), preserve existing unfiltered behavior.
- When `activeScope != ""`, filter each candidate `contracts.Event` through `scopeResolver.MatchesStreamEvent(ev, activeScope)` before writing it to the SSE response.
- **Cursor and `recovery.v1` invariant**: Advance the server-side `since` cursor past filtered-out events so the stream does not re-scan them in a loop, while only emitting SSE `event:` frames for events matching `activeScope`. Retention boundary and epoch checks remain unchanged.

## 3. Client-Side SSE & BroadcastChannel Isolation (`30_sse_refresh.js`)

In `internal/api/templates/ui/30_sse_refresh.js`:
- Determine the tab's active scope from the page DOM attribute (e.g., `main[data-active-scope]`) or `?repo=` query parameter (normalized lowercase; `"all"` or empty maps to `"all"`).
- Pass the active scope to `GET /api/v1/events` (when non-empty, append `?repo=<encodedScope>` alongside `since`).
- Partition both the Web Lock name and the `BroadcastChannel` name by the active scope (e.g., `ctx-sse-leader:<scope>` and `ctx-sse-bus:<scope>`), and include `scope` in every broadcast payload.
- On receiving a broadcast message, ignore any message whose `scope` does not match the current tab's active scope.
- When the user switches scope (e.g., via `POST /ui/repo`), the page reloads with the new `data-active-scope`, automatically migrating the tab to the new scope's lock and channel.

## 4. UI Search (`GET /api/v1/ui/search`)

In `internal/api/ui_search.go`:
- Accept optional `repo` query parameter in `UISearchInput` and read `ctx_repo` cookie fallback via `resolveActiveRepo` (propagated through request context or Huma input header/cookie).
- When `activeScope != ""`:
  - Filter `NextInboxItem` using `MatchesInboxItem(item, activeScope)`.
  - Filter tasks, proposals, action pages, reviews, specs, and semantic search results so only entities matching `activeScope` are returned.
  - Preserve existing ACL checks (`ViewerActorID`, `ViewerIsAdmin`, `EnforceACL`); scope filtering is applied in addition to ACL, never relaxing ACL.

## 5. UI Notifications (`GET /api/v1/ui/notifications`)

In `internal/api/ui_notifications.go`:
- Resolve `activeScope` from `?repo=` or `ctx_repo` cookie.
- When `activeScope != ""`, filter unified inbox items through `MatchesInboxItem(item, activeScope)` before computing `Items` and `UnreadCount`.
- Scoped `POST /api/v1/ui/notifications/read-all` marks only items visible in the active scope as read (when scoped) and returns the scoped `UnreadCount`.

## 6. Decision Queue Isolation (`resolveDecisionQueue`)

In `internal/api/decision_queue.go`, `internal/api/action_pages_ssr.go`, and `internal/api/review_page.go`:
- Pass `activeScope` (resolved via `resolveActiveRepo(req)`) into `resolveDecisionQueue`.
- When `activeScope != ""`, filter the candidate inbox items through `MatchesInboxItem(item, activeScope)` before selecting `NextURL`, `NextTitle`, and `Remaining`.
- This guarantees that navigating "Next decision" on `/pages/{id}` or `/reviews/{id}` never jumps into a decision belonging to a different repository or project.
