# Project Rules (sdd-harness)

## Interactive session startup

On the first interactive turn in this repository or its worktrees, read `.agents/skills/sdd-harness/SKILL.md` and follow its read-only briefing procedure before continuing the user's request. Do not wait for a separate status request. Skip the greeting for scripted exact-output requests and subagent runs.

## Spec-Driven Development

- Every capability change begins in `openspec/changes/<change-name>/` with `proposal.md`, `design.md`, `tasks.md`, and delta specs under `specs/<capability>/spec.md`.
- Do not write or modify production code in `cmd/` or `internal/` without an approved specification covering the capability.
- When behavior diverges from a specification, resolve the specification first rather than silently adapting code or tests.

## Architecture and Stack Invariants

- First-party services, hooks, and CLI code are Go (`go 1.26+`, single `go.mod`). `ui/opentui/` is the approved exception for the optional OpenTUI presentation client and its build tooling. Do not introduce Node.js, TypeScript, or Python runtimes for first-party services or hooks.
- HTTP API uses `github.com/danielgtaylor/huma/v2` (`humachi` + `huma/v2/sse`) for OpenAPI 3.1 and schema-validated contracts.
- Primary database is PostgreSQL 17 (`pgvector/pgvector:pg17`) accessed via `jackc/pgx/v5`, `sqlc`, `pressly/goose/v3`, and `riverqueue/river`.
- Shared hierarchical context is served via OpenViking (`viking://`); agents must never write directly into `viking://resources/` -- shared writes pass through `control-plane` governance (PII redaction, fail-closed secret scan, SHA-256 approval).
- `cmd/harness-hook` MUST depend only on the Go standard library so hook invocations complete in under 5 ms. Heavy dependencies (`cel-go`, `gitleaks/v8/detect`, SSE client) live in `cmd/harnessd` and `cmd/control-plane`.
- Git and worktree operations use the native `git` binary via `os/exec` with explicit argument slices (never shell interpolation and never `go-git` for worktrees or `merge-tree`).

## Security and Verification

- Never log raw PII, credentials, Confluence PATs, or model prompts in ordinary logs or `audit_events`. Record hashes, identifiers, paths, and decisions only.
- Secret detection is fail-closed: detected secrets block OpenViking ingestion and prompt submission.
- Every hook adapter (`pi-go`, `codex`, `agy`) and every OpenSpec `Scenario:` must have automated tests before a change is archived.
- Use ordinary keyboard punctuation in code, docs, and commits. Do not add decorative symbols or attribution trailers.
