# Tasks: Escape Spaces and Non-ASCII Segments in Git Sync viking:// URIs

- [x] 1. Add `escapeVikingRelPath` in `internal/sources/git/sync.go` and use it in `sync.go` and `dry_run.go`.
- [x] 2. Add unit test assertions in `internal/sources/git/sync_cyrillic_test.go` verifying escaped `VikingURI` for Cyrillic/space filenames.
- [x] 3. Run `go vet ./...`, `go test -race ./internal/sources/git/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
