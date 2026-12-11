# Tasks: Fix Cyrillic Path Quoting in Git Sync & Mount Workspace Repos in Docker

- [x] 1. Pass `-c core.quotepath=false` to `git ls-tree` in `internal/sources/git/sync.go` and `internal/sources/git/dry_run.go`.
- [x] 2. Add unit test `TestDryRun_IndexesCyrillicPaths` in `internal/sources/git/sync_cyrillic_test.go`.
- [x] 3. Update `deploy/docker/docker-compose.yml` to mount `${WORK_REPOS_DIR:-../../..}:/var/lib/sdd/repos:ro`.
- [x] 4. Run `go vet ./...`, `go test -race ./internal/sources/git/...`, `ctx agent arch check --dir .`, and `ctx agent spec validate`.
