# Tasks: fix-git-optional-locks

## Phase 1: Implementation

- [x] **1.1 Добавить read-only конструктор и классификатор команд git в `internal/gitops/`**
  - Реализовать `IsReadOnlyGitArgs`, `NewReadOnlyCommand`, `PrepareCommand`, `RunReadOnly` и замену `GIT_OPTIONAL_LOCKS=0` в `internal/gitops/git.go`.
  - Перевести `Run` на `PrepareCommand`, а read-only функции (`CurrentBranch`, `HeadSHA`, `Status`, `Diff`, `MergeTreeCheckRefs`, `IsAncestor`, `ValidateGitBaseRef`, `ResolveGitCommonDir`) на `RunReadOnly`, сохранив штатную блокировку индекса для мутирующих команд (`Commit`, `add`, `merge`, `checkout`, `worktree add/remove`, `stash`, `branch -D`).
  - Проверка: `go test -race ./internal/gitops/...`

- [x] **1.2 Перевести read-only вызовы git в `internal/harness/` на `gitops.NewReadOnlyCommand`**
  - Обновить `runGit` в `internal/harness/stop_gate.go` (покрывает `InspectGit`, `InspectLinkedWorktrees`, `coedit.go:scanWorktreeDirtyHashes`).
  - Обновить `runGitOverlap` в `internal/harness/file_overlap.go` (покрывает `scanWorktreeTouchedFiles`).
  - Обновить `listGitUnmergedPaths` в `internal/harness/leases.go` так, чтобы `--no-optional-locks` передавался первым аргументом до `-C`/субкоманды и выставлялся `GIT_OPTIONAL_LOCKS=0`.
  - Проверка: `go test -race ./internal/harness/...`

## Phase 2: Automated Tests & Verification

- [x] **2.1 Добавить unit-тесты для `internal/gitops/` и `internal/harness/`**
  - Покрыть тестами все сценарии из `specs/harnessd-merge-audit-and-spec-ergonomics/spec.md`: порядок `--no-optional-locks` и `GIT_OPTIONAL_LOCKS=0` для read-only команд, отсутствие отключения блокировок для мутирующих команд, выполнение реальных read-only команд (`gitops.Status`, `harness.InspectGit`, `scanWorktreeDirtyHashes`, `scanWorktreeTouchedFiles`, `listGitUnmergedPaths`) без создания `.git/index.lock` и при наличии чужого `.git/index.lock`.
  - Проверка: `go vet ./... && go test -race ./internal/gitops/... ./internal/harness/...`
