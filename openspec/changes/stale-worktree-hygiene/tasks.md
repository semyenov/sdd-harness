# Tasks: Stale Worktree Hygiene Detector (SDD-25)

- [x] Create OpenSpec change `openspec/changes/stale-worktree-hygiene/` with `proposal.md`, `design.md`, `tasks.md`, and `specs/worktree-hygiene/spec.md`.
- [x] Implement `WorktreeInfo`, `StaleWorktreeReport`, and `ClassifyStaleWorktrees` in `internal/gitops/stale_worktrees.go`.
- [x] Add unit tests covering all OpenSpec scenarios in `internal/gitops/stale_worktrees_test.go`.
- [x] Verify with `go test -race ./internal/gitops/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`.
