---
name: sdd-verify
description: Use when verifying changes, running Go or OpenTUI test suites, running PostgreSQL integration tests, auditing stack and security invariants, or preparing commits and merges in sdd-harness.
---

# Verification and pre-commit checklist for sdd-harness

Use this procedure before reporting work complete, archiving an OpenSpec change, or committing/merging into `main`.

## 1. Run the repository check matrix

- Full baseline check: `make check`
  - Runs `go vet ./...`, `go test -race ./...`, `go run ./cmd/ctx spec validate --dir .`, and `cd ui/opentui && bun install --frozen-lockfile && bun run typecheck && bun test`.
- Build host binaries when CLI/daemon/hook code changed: `make build` (and `make build-linux` if Docker local images are rebuilt).
- Disposable PostgreSQL 17 integration test when touching `internal/store/`, migrations, `sqlc`, or PostgreSQL-backed API/jobs behavior:
  - Always target a disposable database, never a persistent dev or prod database:
    `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres`
  - Stop and clean up any temporary test container even if the test fails.

## 2. Enforce test hermeticity

- Tests that call `ctxclient.LoadUserConfig()` or `DiscoverManagedTasks()` MUST isolate user config via `t.Setenv("XDG_CONFIG_HOME", t.TempDir())` so they never scan the host machine's real repositories or leak host state.
- Prefer `t.TempDir()` and native `git` test repos; never mutate the caller's checkout or linked `.worktrees/` during tests.

## 3. Audit stack and architecture invariants

Check changed files against `AGENTS.md`:
- **Go stack:** First-party services, hooks, and CLI code are Go (`go 1.26+`, single `go.mod`). Only `ui/opentui/` may use Bun/TypeScript.
- **Fast hook binary:** `cmd/harness-hook` MUST import only the Go standard library (verify with `go list -f '{{join .Deps "\n"}}' ./cmd/harness-hook` -- no third-party modules).
- **Safe Git execution:** All Git/worktree/`merge-tree` calls use native `git` via `os/exec` with explicit argument slices (never shell interpolation and never `go-git`).
- **API and storage:** HTTP contracts use Huma v2 (`humachi` + `huma/v2/sse`); PostgreSQL uses `pgx/v5`, `sqlc`, `goose/v3`, `river`; shared context writes go through `control-plane` governance, never direct writes to `viking://resources/`.
- **Adapter coverage:** If hook or client launch behavior changed, verify automated tests cover `pi-go`, `codex`, and `agy`.

## 4. Pre-commit security and cleanliness check

Before staging or committing:
- Inspect `git status --short` and verify no sensitive or generated local files are untracked or staged:
  - Never commit `.context/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/`, `.env`, tokens, PATs, or raw prompts.
- Verify logs and `audit_events` record hashes, identifiers, paths, and decisions only (no raw PII, credentials, or prompts).
- Verify secret scanning remains fail-closed.
- Use ordinary keyboard punctuation in code, docs, and commit messages; do not add decorative symbols or attribution trailers.
