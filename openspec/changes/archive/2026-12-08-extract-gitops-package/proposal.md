---
wave: 1
depends_on: []
owned_paths:
  - internal/gitops/
  - internal/ctxclient/
---

# Proposal: Вынос нативных Git-операций, merge-lock и diff-отчетов в `internal/gitops` (`extract-gitops-package`)

## Why

`internal/ctxclient` (11k LOC) смешивает HTTP/SSE-клиент `control-plane`, оркестрацию SDD и низкоуровневый слой работы с нативным бинарником `git` (`git.go`, `merge_lock.go`, `diff_report.go`). Вынос чистых Git-операций в отдельный пакет `internal/gitops` без внутренних зависимостей упрощает архитектуру, делает Git-слой переиспользуемым и готовит дальнейшее разделение `ctxclient` и `workflow`.

## What Changes

1. Создать пакет `internal/gitops` (зависит только от стандартной библиотеки Go):
   - `internal/gitops/git.go` — `Run`, `CurrentBranch`, `HeadSHA`, `Status`, `Diff`, `Commit`, `MergeTreeCheck`, `MergeTreeCheckRefs`, `IsAncestor`, `FileStatus`, `MergeTreeResult`.
   - `internal/gitops/merge_lock.go` — `RepoMergeLock`, `ResolveGitCommonDir`, `AcquireRepoMergeLock`.
   - `internal/gitops/diff_report.go` — `ReviewDiffFile`, `ReviewDiffReport`, `BuildReviewDiffReport`, `ValidateGitBaseRef`, `FormatRefDisplay`.
   - `internal/gitops/git_test.go` — unit-тесты нативного Git-слоя.
2. В `internal/ctxclient/git.go`, `internal/ctxclient/merge_lock.go`, `internal/ctxclient/diff_report.go` оставить тонкие type aliases и делегаты в `internal/gitops`, сохраняя 100% обратную совместимость для всех существующих вызовов `ctxclient.*`.

## Boundaries & Constraints

- **Always:** использовать только нативный бинарник `git` через `os/exec` с явными срезами аргументов (без shell-интерполяции и без `go-git`); строго нулевое изменение поведения и всех экспортируемых сигнатур `internal/ctxclient`; `internal/gitops` MUST иметь 0 внутренних импортов репозитория.
- **Ask First:** любое изменение формата `ReviewDiffReport` или семантики `AcquireRepoMergeLock`.
- **Never:** не использовать `go-git` и не ослаблять проверки ref/путей в `ValidateGitBaseRef`.

## Non-Goals

- Перенос `worktree.go` или `agent_ops.go` (выполняется на следующих шагах).
