# Design: Fix Cyrillic Path Quoting in Git Sync & Mount Workspace Repos in Docker

## Architecture

- **`internal/sources/git/sync.go`** and **`internal/sources/git/dry_run.go`**:
  - Replace `gitOut(ctx, ..., "ls-tree", "-r", "--name-only", commitSHA)` with `gitOut(ctx, ..., "-c", "core.quotepath=false", "ls-tree", "-r", "--name-only", commitSHA)`.
  - `git show <sha>:<path>` already accepts raw UTF-8 paths cleanly.
- **`deploy/docker/docker-compose.yml`**:
  - Mount `${WORK_REPOS_DIR:-../../..}:/var/lib/sdd/repos:ro` so every sibling repository under `/Users/.../work/` is directly accessible at `/var/lib/sdd/repos/<name>` via `resolveGitSourceLocalPath`.

## Code Map

- `internal/sources/git/sync.go`: add `-c core.quotepath=false` to `ls-tree`.
- `internal/sources/git/dry_run.go`: add `-c core.quotepath=false` to `ls-tree`.
- `internal/sources/git/sync_cyrillic_test.go`: unit test for Cyrillic `.md` / ADR discovery in `DryRun`.
- `deploy/docker/docker-compose.yml`: mount `${WORK_REPOS_DIR:-../../..}:/var/lib/sdd/repos:ro`.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/sources/git/...`
- `ctx agent arch check --dir .`
- `ctx agent spec validate`

## Spec Change Log

## Review Triage Log
