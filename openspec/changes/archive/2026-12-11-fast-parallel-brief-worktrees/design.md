# Design: Ускорение `ctx agent brief` и `ListWorktrees` при десятках worktree

## Architecture

### 1. Параллельный `ListWorktrees` (`internal/ctxclient/worktree.go`)

- `ListWorktrees(ctx, repoDir, sockPath)` делегирует в `listWorktreesWithOptions(ctx, repoDir, sockPath, true)`.
- `listWorktreesWithOptions`:
  1. Выполняет один вызов `git worktree list --porcelain` и собирает слайс `list []WorktreeInfo` в исходном порядке.
  2. Запускает `enrichWorktree(ctx, &list[i], includeGitStatus)` параллельно в ограниченном пуле `sem := make(chan struct{}, 8)` через `sync.WaitGroup` (каждый воркер пишет строго в свой слот `&list[i]` -- без гонок и с сохранением порядка).
  3. При `includeGitStatus == true` вызывается `GitStatus` с per-worktree таймаутом (`2s`), чтобы один «тяжелый» или поврежденный worktree не вешал весь список.

### 2. Легкое чтение задач OpenSpec и приоритизация в `brief.go` (`internal/ctxclient/brief.go`)

- `listOpenSpecChangesLight(repoRoot string) []OpenSpecChangeInfo`:
  - Выполняет только `os.ReadDir(filepath.Join(repoRoot, "openspec", "changes"))`, пропускает `archive` и скрытые каталоги, и для каждой папки читает `ParseTasksFile(filepath.Join(cDir, "tasks.md"))`.
  - Не вызывает `openspec.ValidateChange` и `filepath.WalkDir`.
- `collectLinkedWorktreeBriefsWithOptions(ctx, currentRoot, currentBranch, full)`:
  1. В режиме `full == false` вызывает `listWorktreesWithOptions(ctx, currentRoot, "", false)` (без 82-кратного `git status`), в режиме `full == true` -- `listWorktreesWithOptions(ctx, currentRoot, "", true)`.
  2. Сортирует связанные worktree функцией `prioritizeLinkedWorktrees(currentRoot, filtered)`:
     - Приоритет 0: локальные worktree внутри `<repo>/.worktrees/` в активной фазе (`implement` / `review`) или с активным `SpecSlug`.
     - Приоритет 1: остальные локальные worktree внутри `<repo>/.worktrees/`.
     - Приоритет 2: внешние worktree в активной фазе (`implement` / `review`) или с `SpecSlug`.
     - Приоритет 3: остальные внешние worktree (например, старые `subagent-*` в `phase=spec`).
     - Внутри одного приоритета сохраняется стабильный порядок (`sort.SliceStable`).
  3. В параллельном пуле (`8` воркеров):
     - Для всех записей (при `full || wt.Session != nil`) собирает прогресс задач через легкий `listOpenSpecChangesLight(wt.Path)`.
     - В компактном режиме (`!full`) запускает `GitStatus` (таймаут `1s`) только для локальных `.worktrees/` и первых `16` приоритетных записей (сохраняя 100% точность для реальных веток и всех тестов, но избегая 65+ лишних форков `git status` на старых внешних worktree).

## Code Map

- `internal/ctxclient/worktree.go` — параллельный `listWorktreesWithOptions` + `enrichWorktree(..., includeGitStatus)`.
- `internal/ctxclient/brief.go` — `listOpenSpecChangesLight`, `prioritizeLinkedWorktrees`, выборочный `GitStatus` в компактном режиме.
- `internal/ctxclient/brief_perf_test.go` — unit-тесты параллельности, легкого чтения задач и приоритизации.

## Verification Strategy

1. `GIT_CONFIG_GLOBAL=/dev/null go test -race ./internal/ctxclient/...`
2. `go vet ./internal/ctxclient/...`
3. `ctx agent spec validate --dir <wt> --change fast-parallel-brief-worktrees`
4. `ctx agent arch check --dir <wt>`

## Spec Change Log

## Review Triage Log

- 2026-12-11 (pass 1/5, self-review blind+edge): intent_gap=0, bad_spec=0, patch=1, defer=0, reject=0; addressed_findings=[internal/ctxclient/brief_perf_test.go:39 добавлен .gitignore (.ctx/, .worktrees/) в тестовый git-репозиторий для точного подсчета DirtyCount]. Проверены отсутствие гонок в параллельном ListWorktrees (запись по индексу &list[i]), сохранение порядка, отсутствие ValidateChange в listOpenSpecChangesLight и корректная приоритизация локальных .worktrees/.
