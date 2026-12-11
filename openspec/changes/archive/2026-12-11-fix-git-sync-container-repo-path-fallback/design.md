# Design: Automatic Container Mount Fallback for Git Source Sync

## Architecture

- In `internal/sources/git/sync.go`:
  - `resolveGitSourceLocalPath(localPath string) string`:
    1. If `os.Stat(localPath)` succeeds (is dir), return `localPath`.
    2. Compute `base := filepath.Base(filepath.Clean(localPath))`; if empty, `.`, or `..`, return `localPath`.
    3. Check `reposDir := strings.TrimSpace(os.Getenv("SDD_REPOS_DIR"))` (default `/var/lib/sdd/repos`).
    4. Candidate `filepath.Join(reposDir, base)`: if `os.Stat(candidate)` succeeds and is a directory, return `candidate`.
    5. Otherwise return `localPath` (so the original error is preserved).
  - Use `localPath := resolveGitSourceLocalPath(cfg.LocalPath)` throughout `Sync`.

## Code Map

- `internal/sources/git/sync.go`: `resolveGitSourceLocalPath` + usage in `Sync`.
- `internal/sources/git/sync_path_fallback_test.go`: unit test covering direct path, `SDD_REPOS_DIR` fallback, and non-existent path.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/sources/git/...`
- `ctx agent arch check --dir .`
- `ctx agent spec validate`

## Spec Change Log

## Review Triage Log
