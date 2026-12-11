# Tasks: Automatic Container Mount Fallback for Git Source Sync

- [x] 1. Add `resolveGitSourceLocalPath` in `internal/sources/git/sync.go` and use it in `Sync`.
- [x] 2. Add unit test `TestResolveGitSourceLocalPath` in `internal/sources/git/sync_path_fallback_test.go`.
- [x] 3. Run `go vet ./...`, `go test -race ./internal/sources/git/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
