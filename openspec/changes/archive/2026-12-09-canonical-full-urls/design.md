# Design: canonical-full-urls

## Architecture

All browser-facing detail routes in `internal/api` are standardized under their full resource nouns:
- Tasks: `/tasks/{id}` (including sub-actions such as `/tasks/{id}/messages`, `/tasks/{id}/handoff`, etc.)
- Specs: `/specs/{slug}` (including `/specs/{slug}/open-decision`)
- Action/Decision Pages: `/pages/{id}` (including `/pages/{id}/respond`, `/pages/{id}/close`, etc.)
- Reviews: `/reviews/{id}` (including `/reviews/{id}/approve`, `/reviews/{id}/request-changes`, etc.)
- Proposals: `/proposals/{id}` (unchanged)

Old short prefixes `/t/{id}`, `/s/{slug}`, `/p/{id}`, `/r/{id}` are removed from the Chi router so requests to them return `404 Not Found`.

## Code Map

- `internal/api/` -- router registrations, SSR handlers, link builders, SVG links, search results, decision queue, and tests.
- `internal/api/templates/` -- HTML templates and `ui_enhance.js` referencing detail URLs.
- `cmd/ctx/`, `internal/ctxclient/`, `internal/harness/` -- CLI link formatting, help text, notifications, and tests.
- `AGENTS.md`, `.agents/skills/ctx/SKILL.md` -- documentation references to browser page routes.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `ctx agent spec validate --dir .worktrees/feat-canonical-full-urls --change canonical-full-urls`
- `go vet ./...`
- `go test -race ./...`
- `ctx agent arch check --dir .worktrees/feat-canonical-full-urls`
