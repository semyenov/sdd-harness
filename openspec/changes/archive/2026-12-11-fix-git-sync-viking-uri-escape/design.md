# Design: Escape Spaces and Non-ASCII Segments in Git Sync viking:// URIs

## Architecture

- In `internal/sources/git/sync.go`:
  - `escapeVikingRelPath(rel string) string`: splits `path.Clean(rel)` on `/`, applies `url.PathEscape` to each segment, and rejoins with `/`.
  - Use `escapeVikingRelPath(rel)` in `fmt.Sprintf("viking://resources/git/%s/%s", cfg.RepoName, escapeVikingRelPath(rel))` and `escapeVikingRelPath(path.Base(rel))` for spec URIs.
- Apply the same helper in `internal/sources/git/dry_run.go` so dry-run previews match actual sync URIs.

## Code Map

- `internal/sources/git/sync.go`: `escapeVikingRelPath` + usage.
- `internal/sources/git/dry_run.go`: use `escapeVikingRelPath`.
- `internal/sources/git/sync_cyrillic_test.go`: test `escapeVikingRelPath` and verify `DryRun` produces escaped `VikingURI`.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/sources/git/...`
- `ctx agent arch check --dir .`
- `ctx agent spec validate`

## Spec Change Log

## Review Triage Log
