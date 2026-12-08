# Proposal: fix-git-optional-locks

## Why

Фоновые и хук-вызовы `git` в `internal/harness/` (например, `scanWorktreeDirtyHashes` в `coedit.go`, `InspectGit` и `InspectLinkedWorktrees` в `stop_gate.go` / `engine_guidance.go`, `scanWorktreeTouchedFiles` в `file_overlap.go`, `listGitUnmergedPaths` в `leases.go`) и read-only обертки в `internal/gitops/` (`git.go`, `diff_report.go`, `merge_lock.go`) запускаются с жесткими таймаутами (`400ms`--`1500ms`). При вызове read-only команд вроде `git status` или `git diff` без флага `--no-optional-locks` и переменной `GIT_OPTIONAL_LOCKS=0` Git по умолчанию пытается обновить stat-кэш индекса, создавая файл `.git/index.lock`. Если контекст истекает во время обновления кэша, Go завершает процесс по `SIGKILL`, оставляя в репозитории 0-байтный `.git/index.lock`, который блокирует последующие `git add` / `git commit` / `git merge` в worktree.

## What Changes

- В `internal/gitops/git.go` добавляется единый механизм безопасного запуска read-only команд `git`:
  - `NewReadOnlyCommand` / `RunReadOnly`, который всегда передает `--no-optional-locks` первым аргументом `git` (до `-C`, `--literal-pathspecs`, `-c` и субкоманды, без дублирования) и выставляет `GIT_OPTIONAL_LOCKS=0` в `cmd.Env`.
  - Классификатор `IsReadOnlyGitArgs`, который автоматически применяет `--no-optional-locks` и `GIT_OPTIONAL_LOCKS=0` в `gitops.Run` только для заведомо read-only команд (`status`, `diff`, `rev-parse`, `log`, `worktree list`, `merge-tree`, `merge-base`, `show`, `ls-files`, `cat-file`, read-only `branch`) и оставляет штатную блокировку индекса нетронутой для мутирующих и неизвестных команд (`add`, `commit`, `merge`, `checkout`, `worktree add/remove`, `stash`, `branch -D` и др.).
- Все read-only обертки в `internal/gitops/` (`CurrentBranch`, `HeadSHA`, `Status`, `Diff`, `MergeTreeCheckRefs`, `IsAncestor`, `ValidateGitBaseRef`, `ResolveGitCommonDir`) переводятся на `RunReadOnly`.
- Все read-only вызовы `git` в `internal/harness/` (`stop_gate.go:runGit`, `file_overlap.go:runGitOverlap`, `leases.go:listGitUnmergedPaths`) переводятся на единый read-only конструктор команд `gitops.NewReadOnlyCommand` (с `--no-optional-locks` первым аргументом и `GIT_OPTIONAL_LOCKS=0` в `cmd.Env`).
- Добавляются автоматизированные unit-тесты в `internal/gitops/` и `internal/harness/`, проверяющие аргументы/переменные окружения для read-only и мутирующих команд, а также выполнение реального `git status` / `InspectGit` / `listGitUnmergedPaths` без создания `.git/index.lock`.

## Boundaries & Constraints

- **Always:** Сохранять нативный вызов `git` через `os/exec` с явными срезами аргументов (без shell-интерполяции и без `go-git`). Сохранять штатную блокировку индекса для всех мутирующих команд `git`.
- **Ask First:** Любое изменение публичного контракта `gitops.Run` или расширение области изменений за пределы `internal/gitops/` и `internal/harness/`.
- **Never:** Не отключать блокировку индекса для мутирующих команд (`add`, `commit`, `merge`, `checkout`, `worktree add/remove`, `stash`, `branch -D` и др.); не обходить SDD-гейты.

## Non-Goals

- Изменение таймаутов хуков или переписывание логики `coedit` / `file_overlap` / `leases`.
- Автоматическое удаление чужих `.git/index.lock` файлов.
- Изменение тестовых хелперов, создающих фикстуры репозиториев (`init`, `add`, `commit`).
