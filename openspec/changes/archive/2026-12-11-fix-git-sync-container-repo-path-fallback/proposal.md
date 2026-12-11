# Proposal: Automatic Container Mount Fallback for Git Source Sync

## Why

When `ctx repo add <host-path>` is executed from a developer workstation (e.g., `/Users/.../sdd-harness`), `ctx-serve` stores that host path in `sources.config_json`. Inside the Docker container `ctx-serve`, repositories are mounted under `/var/lib/sdd/repos/<repo-name>` (`SDD_REPOS_DIR`), causing `git.Sync` to fail with `chdir /Users/...: no such file or directory` and leaving `/adrs` and `/specs` un-synced.

## What Changes

1. Add `resolveGitSourceLocalPath(localPath string) string` in `internal/sources/git/sync.go`:
   - If `localPath` exists on disk, use it directly.
   - Otherwise, check `filepath.Join(reposRoot, filepath.Base(localPath))` (where `reposRoot` defaults to `/var/lib/sdd/repos` or `SDD_REPOS_DIR` env var); if that directory exists, use it transparently.
2. Add a hermetically isolated unit test in `internal/sources/git/sync_path_fallback_test.go`.

## Boundaries & Constraints

- **Always:**
  - Never mutate `sources.config_json`; resolve fallback cleanly at sync time.
  - Pure Go 1.26+, hermetically isolated tests (`t.TempDir()`, `t.Setenv`), zero C3 violations.
  - Pass `go vet ./...`, `go test -race ./internal/sources/git/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
- **Ask First:**
  - Changing `docker-compose.yml` volume mounts.
- **Never:**
  - Allow path traversal (`..`) in fallback resolution (`filepath.Base` only).

## Non-Goals

- Changing `ctx repo add` CLI flags.
