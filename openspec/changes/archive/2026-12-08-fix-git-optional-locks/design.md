# Design: fix-git-optional-locks

## Architecture

### Причина проблемы

`git` при выполнении ряда read-only команд (в первую очередь `git status`, `git diff`, `git ls-files`) по умолчанию выполняет опциональное обновление stat-кэша в `.git/index`, захватывая `.git/index.lock`. В `harnessd` вызовы `runGit` (`coedit.go:61`, `stop_gate.go:34-42,180`), `runGitOverlap` (`file_overlap.go:462,496,499`) и `listGitUnmergedPaths` (`leases.go:104`) выполняются с короткими таймаутами (`400ms`, `500ms`, `1500ms`). При истечении `context.WithTimeout` стандартный `exec.CommandContext` завершает процесс сигналом `SIGKILL`, поэтому `git` не успевает удалить временный `.git/index.lock`.

### Решение

1. **Единый конструктор read-only команд в `internal/gitops/git.go`**:
   - Вводится вспомогательная функция `NewReadOnlyCommand(ctx context.Context, dir string, args ...string) *exec.Cmd`:
     - Формирует срез аргументов с `--no-optional-locks` строго на первой позиции (`cmd.Args[1]`, до `-C`, `--literal-pathspecs`, `-c` и субкоманды). Если `--no-optional-locks` уже присутствует первым аргументом, дубликат не добавляется.
     - Задает `cmd.Dir = dir` (если `dir != ""`).
     - Выставляет `cmd.Env = setEnvVar(os.Environ(), "GIT_OPTIONAL_LOCKS", "0")`, заменяя существующую запись `GIT_OPTIONAL_LOCKS=...`, если она присутствовала в окружении, чтобы исключить дубликаты и гарантировать наследование `GIT_OPTIONAL_LOCKS=0` любыми дочерними процессами `git`.
   - Вводится `RunReadOnly(ctx context.Context, dir string, args ...string) (string, string, error)`, использующая `NewReadOnlyCommand` и возвращающая `(stdout, stderr, err)`.
   - Вводится `PrepareCommand(ctx context.Context, dir string, args ...string) *exec.Cmd`, используемая внутри `Run(ctx, dir, args...)`:
     - Если `IsReadOnlyGitArgs(args)` возвращает `true`, делегирует в `NewReadOnlyCommand`.
     - В противном случае (мутирующие и любые неизвестные команды -- fail-safe default) создает обычный `exec.CommandContext(ctx, "git", args...)` с `cmd.Dir = dir`, не добавляя `--no-optional-locks` и не выставляя `GIT_OPTIONAL_LOCKS=0`.

2. **Классификатор `IsReadOnlyGitArgs(args []string) bool`**:
   - Пропускает ведущие глобальные опции `git`:
     - Опции со значением в следующем аргументе: `-C`, `-c`, `--git-dir`, `--work-tree`, `--namespace`, `--config-env`, `--super-prefix`.
     - Булевы опции и формы `--opt=val`: `--no-optional-locks`, `--literal-pathspecs`, `--glob-pathspecs`, `--noglob-pathspecs`, `--icase-pathspecs`, `--no-pager`, `-p`, `--paginate`, `--bare`, `--no-replace-objects`, а также `--git-dir=...`, `--work-tree=...`, `--namespace=...`, `--config-env=...`, `--super-prefix=...`.
   - Первая найденная субкоманда проверяется по строгому allowlist:
     - Безусловно read-only: `status`, `diff`, `rev-parse`, `log`, `merge-tree`, `merge-base`, `show`, `ls-files`, `cat-file`.
     - `worktree`: только если следующий аргумент равен `list` (для `add`, `remove`, `prune`, `move`, `lock`, `unlock`, `repair` возвращается `false`).
     - `branch`: только в read-only режиме (нет аргументов после `branch`, либо все флаги относятся к read-only: `--list`, `-l`, `--show-current`, `--all`, `-a`, `--remotes`, `-r`, `-v`, `-vv`, `--verbose`, `--contains`, `--no-contains`, `--merged`, `--no-merged`, `--points-at`, `--sort`, `--format`, `--color`, `--no-color`, `--abbrev`, `--no-abbrev`, `--column`, `--no-column`, и отсутствуют мутирующие флаги `-d`, `-D`, `-m`, `-M`, `-c`, `-C`, `-f`, `-u`, `--delete`, `--move`, `--copy`, `--force`, `--set-upstream-to`, `--unset-upstream`, `--edit-description`, `--track`, `--no-track`, а также позиционные аргументы создания ветки без `--list`).
   - Любая другая субкоманда (`add`, `commit`, `merge`, `checkout`, `switch`, `stash`, `reset`, `revert`, `rebase`, `cherry-pick`, `init`, `config`, `clean`, `rm`, `mv`, `tag`, `fetch`, `pull`, `push` и неизвестные команды) возвращает `false`.

3. **Применение в `internal/gitops/`**:
   - `CurrentBranch`, `HeadSHA`, `Status`, `Diff`, `MergeTreeCheckRefs`, `IsAncestor` в `internal/gitops/git.go` вызывают `RunReadOnly`.
   - `ValidateGitBaseRef` в `internal/gitops/diff_report.go` и `ResolveGitCommonDir` в `internal/gitops/merge_lock.go` вызывают `RunReadOnly`.
   - `Commit` в `internal/gitops/git.go` продолжает вызывать `Run` для `add` и `commit` (мутирующие команды, сохраняют штатную блокировку индекса) и `HeadSHA` (read-only) для чтения SHA.

4. **Применение в `internal/harness/`**:
   - `stop_gate.go:runGit` использует `gitops.NewReadOnlyCommand(ctx, dir, args...)`, что автоматически защищает:
     - `InspectGit` (`rev-parse HEAD`, `rev-parse --abbrev-ref HEAD`, `status --porcelain`), вызываемый из `engine_guidance.go` и `engine_hooks.go`;
     - `InspectLinkedWorktrees` (`worktree list --porcelain`), вызываемый из `engine_guidance.go`;
     - `scanWorktreeDirtyHashes` в `coedit.go` (`status --porcelain=v1 -z -uall`).
   - `file_overlap.go:runGitOverlap` использует `gitops.NewReadOnlyCommand(ctx, dir, args...)`, что защищает все вызовы `scanWorktreeTouchedFiles` (`status --porcelain=v1 -z -uall`, `rev-parse --verify --quiet`, `diff --name-only -z`).
   - `leases.go:listGitUnmergedPaths` использует `gitops.NewReadOnlyCommand(ctx, "", "-C", worktreeRoot, "diff", "--name-only", "--diff-filter=U", "-z")` (либо `gitops.NewReadOnlyCommand(ctx, worktreeRoot, "diff", "--name-only", "--diff-filter=U", "-z")`), гарантируя `--no-optional-locks` перед `-C`/субкомандой и `GIT_OPTIONAL_LOCKS=0` в `cmd.Env`.

### Режимы отказов и откат

- Если в окружении пользователя уже установлено `GIT_OPTIONAL_LOCKS=1`, read-only хелпер явно заменяет значение на `GIT_OPTIONAL_LOCKS=0` в `cmd.Env` только для этого дочернего процесса, не изменяя окружение родительского процесса.
- Если в репозитории уже существует `.git/index.lock` (например, параллельный `git commit`), read-only команды с `--no-optional-locks` и `GIT_OPTIONAL_LOCKS=0` продолжают выполняться без ошибок и без попытки захватить блокировку.
- Изменение полностью локализовано в `internal/gitops/` и `internal/harness/`; откат сводится к реверту коммита.

## Code Map

- `internal/gitops/git.go` -- добавить `IsReadOnlyGitArgs`, `NewReadOnlyCommand`, `PrepareCommand`, `RunReadOnly`, `setEnvVar`; перевести `Run` на `PrepareCommand`, а read-only обертки (`CurrentBranch`, `HeadSHA`, `Status`, `Diff`, `MergeTreeCheckRefs`, `IsAncestor`) на `RunReadOnly`.
- `internal/gitops/diff_report.go` -- перевести `ValidateGitBaseRef` на `RunReadOnly`.
- `internal/gitops/merge_lock.go` -- перевести `ResolveGitCommonDir` на `RunReadOnly`.
- `internal/harness/stop_gate.go` -- перевести `runGit` на `gitops.NewReadOnlyCommand`.
- `internal/harness/file_overlap.go` -- перевести `runGitOverlap` на `gitops.NewReadOnlyCommand`.
- `internal/harness/leases.go` -- перевести `listGitUnmergedPaths` на `gitops.NewReadOnlyCommand` (с `--no-optional-locks` первым аргументом до `-C`/субкоманды и `GIT_OPTIONAL_LOCKS=0`).
- `internal/gitops/git_test.go` -- добавить unit-тесты для `IsReadOnlyGitArgs`, `NewReadOnlyCommand`, `PrepareCommand` (read-only vs mutating) и реального `Status` / `Diff` с проверкой отсутствия создания `.git/index.lock` даже после `os.Chtimes` и при наличии предсозданного `.git/index.lock`.
- `internal/harness/coedit_test.go` (или `internal/harness/stop_gate_test.go`) -- добавить unit-тесты для `InspectGit`, `InspectLinkedWorktrees`, `scanWorktreeDirtyHashes`, `scanWorktreeTouchedFiles`, `listGitUnmergedPaths`, проверяющие отсутствие создания `.git/index.lock` и корректную работу при существующем `.git/index.lock`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- Pass 1: intent_gap=0, bad_spec=0, patch=2, defer=0, reject=0.
  - Patch 1 (`internal/gitops/git.go`): дедупликация `--no-optional-locks` в префиксе глобальных флагов `NewReadOnlyCommand` (`stripLeadingNoOptionalLocks`), чтобы `--no-optional-locks` всегда был ровно один и строго в `cmd.Args[1]` даже после `-C` или `--literal-pathspecs`.
  - Patch 2 (`internal/gitops/git_test.go`, `internal/harness/git_optional_locks_test.go`): расширены edge-case тесты для `IsReadOnlyGitArgs`, `NewReadOnlyCommand` (`cmd.Dir`, дедупликация после глобальных флагов) и добавлена явная проверка отсутствия ошибки у `gitops.NewReadOnlyCommand(..., "-C", repo, "diff", "--name-only", "--diff-filter=U", "-z").Output()` при существующем `.git/index.lock`.

## Verification Strategy

- Unit-тесты классификации `IsReadOnlyGitArgs` и формирования аргументов/env в `NewReadOnlyCommand` / `PrepareCommand` (включая порядок `--no-optional-locks` перед `-C` и `--literal-pathspecs`, отсутствие дублирования, переопределение `GIT_OPTIONAL_LOCKS=1` -> `0`, и сохранение штатной блокировки для мутирующих команд `add`, `commit`, `merge`, `checkout`, `worktree add/remove`, `stash`, `branch -D`).
- Интеграционные unit-тесты на реальном временном git-репозитории: изменение `mtime` отслеживаемого файла (`os.Chtimes`) и запуск read-only функций (`gitops.Status`, `harness.InspectGit`, `scanWorktreeDirtyHashes`, `scanWorktreeTouchedFiles`, `listGitUnmergedPaths`) с проверкой, что `.git/index.lock` не создается и чтение не блокируется при наличии чужого `.git/index.lock`.
- Полная проверка: `go vet ./...` и `go test -race ./internal/gitops/... ./internal/harness/...`.
