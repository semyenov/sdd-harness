# Proposal: strict-sse-and-ui-repo-isolation

## Summary

Enforce strict, universal repository and project scope isolation (`ActiveScope`: `<org>/<repo>` and `project:<namespace>`) across live SSE event streams, browser `BroadcastChannel` refresh coordination, global UI search (Cmd+K), UI notifications, decision queue navigation, and repository path/proposal attribution.

## Motivation

When multiple repositories or project namespaces share a single CTX Hub instance, switching the active scope (`ctx_repo` cookie or explicit `?repo=` query parameter) currently leaves several operational surfaces leaking cross-scope data or triggering spurious refreshes:

1. `GET /api/v1/events` streams events across all repositories without filtering by the caller's active `ctx_repo` / `?repo=` scope.
2. `internal/api/templates/ui/30_sse_refresh.js` broadcasts SSE updates over a single global `BroadcastChannel`, causing tabs scoped to one repository or project to soft-refresh or show toasts when another repository emits events.
3. `GET /api/v1/ui/search` (Cmd+K), `GET /api/v1/ui/notifications` (and its read/read-all actions), and `resolveDecisionQueue` (used by `/reviews/{id}` and `/pages/{id}`) do not apply the active `ctx_repo` / `?repo=` scope.
4. `extractRepoFromPath` truncates two-segment `<org>/<repo>` identifiers to `<org>` because it splits on the first `/` after `repos/`.
5. `ProposalRepo` falls back to fragile substring matching against `p.Title`, which causes false positives whenever a proposal title mentions an unrelated repository name.

All isolation rules must remain completely generic and data-driven, with zero hardcoded repository or project names.

## Scope

- `openspec/changes/strict-sse-and-ui-repo-isolation/`: OpenSpec proposal, design, tasks, and capability specification (`ui-sse-repo-isolation`).
- `internal/api/repo_scope.go`: Universal `ActiveScope` parsing/matching (`<org>/<repo>` and `project:<namespace>`), `extractRepoFromPath` fix for `<org>/<repo>`, and removal of substring title matching in `ProposalRepo` in favor of explicit `repo_name` / `project_id` metadata and task-repo links.
- `internal/api/reliability_recovery.go`: Scope-aware event filtering in `GET /api/v1/events` when `ctx_repo` or `?repo=` is active (while preserving unfiltered behavior for CLI/daemon clients without a scope filter and preserving `recovery.v1` cursor/epoch semantics).
- `internal/api/templates/ui/30_sse_refresh.js`: Scope-partitioned `BroadcastChannel` and SSE URL propagation of the active scope so cross-scope events never trigger soft-refresh or notifications in another tab.
- `internal/api/ui_search.go`: Active scope filtering for `GET /api/v1/ui/search` (Cmd+K) across inbox items, tasks, proposals, specs, and semantic results.
- `internal/api/ui_notifications.go`: Active scope filtering for `GET /api/v1/ui/notifications` and scoped unread counts.
- `internal/api/decision_queue.go`, `internal/api/action_pages_ssr.go`, `internal/api/review_page.go`: Active scope filtering in `resolveDecisionQueue` for `/pages/{id}` and `/reviews/{id}`.
- Automated unit and HTTP integration tests covering every scenario in `specs/ui-sse-repo-isolation/spec.md`.
