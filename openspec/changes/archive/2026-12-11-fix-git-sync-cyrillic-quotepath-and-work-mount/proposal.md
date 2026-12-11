# Proposal: Fix Cyrillic Path Quoting in Git Sync & Mount Workspace Repos in Docker

## Why

1. `git ls-tree -r --name-only` in `internal/sources/git/sync.go` and `internal/sources/git/dry_run.go` uses git's default `core.quotepath=true`, which wraps non-ASCII (Cyrillic) filenames in quotes with octal escapes (e.g. `"adr/001 ADR \320\236...\321\213.md"`). As a result, `gitsource.Sync` and `ctx repo add --dry-run` silently skip all 27 Cyrillic ADRs in `architecture`, ~439 Russian analytics docs in `analytics`, and 35 docs in `rint-docs`.
2. `deploy/docker/docker-compose.yml` only mounts `sdd-harness` into `/var/lib/sdd/repos/sdd-harness`. Mounting `${WORK_REPOS_DIR:-../../..}:/var/lib/sdd/repos:ro` exposes all sibling RiskInt repositories (`architecture`, `analytics`, `rint-docs`, `ri-*`) to `ctx-serve` automatically.

## What Changes

1. Pass `"-c", "core.quotepath=false"` to `git ls-tree -r --name-only` in both `internal/sources/git/sync.go` and `internal/sources/git/dry_run.go`.
2. Add a unit test in `internal/sources/git/sync_cyrillic_test.go` verifying that a repo with a Cyrillic ADR filename (`adr/001 ADR Тест.md`) is discovered by both `DryRun` and `Sync`.
3. Update `deploy/docker/docker-compose.yml` to mount `${WORK_REPOS_DIR:-../../..}:/var/lib/sdd/repos:ro` (keeping `git_mirrors` at `/var/lib/sdd/repos/extra:ro`).

## Boundaries & Constraints

- **Always:**
  - Use native `git` CLI with explicit argument slices (no shell interpolation).
  - Pure Go 1.26+, hermetically isolated tests (`t.TempDir()`), zero C3 violations.
  - Pass `go vet ./...`, `go test -race ./internal/sources/git/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
- **Ask First:**
  - Changing `DefaultAllowlist` or PII/secret scanning rules.
- **Never:**
  - Weaken existing `internal/sources/git` tests.

## Non-Goals

- Modifying RiskInt repositories themselves in this change.
