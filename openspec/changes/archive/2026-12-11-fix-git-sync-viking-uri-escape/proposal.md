# Proposal: Escape Spaces and Non-ASCII Segments in Git Sync viking:// URIs

## Why

`internal/sources/git/sync.go` and `dry_run.go` build `viking://resources/git/<repo>/<rel>` directly from raw Git paths. When repository files contain spaces or Cyrillic characters (e.g., `adr/001 ADR Определить нефункциональные требования системы.md`), OpenViking's `/api/v1/content/batch-write` rejects the unescaped URI with `HTTP 400 INVALID_ARGUMENT`, aborting `gitsource.Sync` for `architecture`, `analytics`, and `rint-docs`.

## What Changes

1. Add `escapeVikingRelPath(rel string) string` in `internal/sources/git/sync.go` that applies `url.PathEscape` per `/`-separated segment (leaving plain ASCII paths untouched while escaping spaces and non-ASCII bytes).
2. Use `escapeVikingRelPath` when building `vikingURI` in `internal/sources/git/sync.go` and `internal/sources/git/dry_run.go`.
3. Add a unit test in `internal/sources/git/sync_cyrillic_test.go` verifying `escapeVikingRelPath` produces RFC-3986-safe URIs for Cyrillic/space filenames while preserving plain ASCII paths.

## Boundaries & Constraints

- **Always:**
  - Keep `source_path` in PostgreSQL as the original UTF-8 `rel` path; only escape `vikingURI`.
  - Pure Go 1.26+, zero C3 violations.
  - Pass `go vet ./...`, `go test -race ./internal/sources/git/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
- **Ask First:**
  - Changing `viking://resources/git/` prefix structure.
- **Never:**
  - Weaken existing `internal/sources/git` tests.

## Non-Goals

- Changing OpenViking server URI validation.
