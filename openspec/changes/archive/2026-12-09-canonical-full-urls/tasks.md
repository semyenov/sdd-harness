# Tasks: canonical-full-urls

## Phase 1: Implementation

- [x] **1.1 Update HTTP router, SSR handlers, and templates to canonical full URLs**
  - Replace `/t/{id}` with `/tasks/{id}`, `/s/{slug}` with `/specs/{slug}`, `/p/{id}` with `/pages/{id}`, and `/r/{id}` with `/reviews/{id}` across `internal/api/` and `internal/api/templates/`.
  - Remove old short routes from the router without backward compatibility.
- [x] **1.2 Update CLI, client helpers, notifications, and documentation**
  - Update URL construction and references in `cmd/ctx/`, `internal/ctxclient/`, `internal/harness/`, `AGENTS.md`, and `.agents/skills/ctx/SKILL.md`.
- [x] **1.3 Update automated tests and verify**
  - Update all tests in `internal/...` and `cmd/...` to assert canonical full URLs.
  - Run `go vet ./...`, `go test -race ./...`, and `ctx agent arch check`.
