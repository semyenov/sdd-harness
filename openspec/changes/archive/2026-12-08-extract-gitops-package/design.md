# Design: Вынос `internal/gitops`

## Architecture

- `internal/gitops` — самодостаточный листовой пакет (только stdlib Go + нативный `git` через `os/exec`).
- `internal/ctxclient` импортирует `internal/gitops` и предоставляет type aliases (`GitFileStatus = gitops.FileStatus`, `MergeTreeResult = gitops.MergeTreeResult`, `RepoMergeLock = gitops.RepoMergeLock`, `ReviewDiffFile = gitops.ReviewDiffFile`, `ReviewDiffReport = gitops.ReviewDiffReport`) и тонкие функции-обертки.

## Code Map

- `internal/gitops/git.go` — `Run`, `CurrentBranch`, `HeadSHA`, `Status`, `Diff`, `Commit`, `MergeTreeCheck`, `MergeTreeCheckRefs`, `IsAncestor`.
- `internal/gitops/merge_lock.go` — `RepoMergeLock`, `ResolveGitCommonDir`, `AcquireRepoMergeLock`.
- `internal/gitops/diff_report.go` — `ReviewDiffFile`, `ReviewDiffReport`, `BuildReviewDiffReport`, `ValidateGitBaseRef`, `FormatRefDisplay`.
- `internal/gitops/git_test.go` — прямые тесты `internal/gitops`.
- `internal/ctxclient/git.go`, `merge_lock.go`, `diff_report.go` — тонкие делегаты в `internal/gitops`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- Проверка графа зависимостей: `internal/gitops` не импортирует другие пакеты `github.com/sdd-harness/sdd-harness/...`.
- `go build ./...`, `go vet ./...`, `go test -race ./internal/gitops/... ./internal/ctxclient/...`.
- `ctx agent spec validate --dir <wt> --change extract-gitops-package`.
