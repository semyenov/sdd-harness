---
owned_paths:
  - internal/ctxclient/worktree.go
  - internal/ctxclient/brief.go
  - internal/ctxclient/brief_perf_test.go
---

# Proposal: Ускорение `ctx agent brief` и `ListWorktrees` при десятках worktree (10s -> <1s)

## Why

При накоплении десятков связанных worktree (в текущем репозитории их 82, преимущественно внешние `subagent-*`) даже компактный `ctx agent brief --dir .` выполняется **~10 секунд**.

Диагностика выявила три причины:
1. `ListWorktrees` (`internal/ctxclient/worktree.go:115-176`) последовательно вызывает `enrichWorktree` на каждом worktree, запуская `git status --porcelain` 82 раза по очереди (~8 секунд).
2. `collectLinkedWorktreeBriefsWithOptions` (`internal/ctxclient/brief.go:399-407`) вызывает `ListOpenSpecChanges` на каждом связанном worktree, а тот запускает полный `openspec.ValidateChange` и рекурсивный `filepath.WalkDir` (`internal/ctxclient/openspec_workflow.go:97-108`), хотя `brief` использует только `Name`, `DoneTasks` и `TotalTasks` из `tasks.md`.
3. В компактном выводе `brief` показываются первые 5 worktree без приоритизации локальных `.worktrees/` и активных фаз (`implement`/`review`) перед внешними субагентными каталогами.

## What Changes

- **`internal/ctxclient/worktree.go`:**
  - Перевести `ListWorktrees` на двухфазную схему: сначала быстро разобрать вывод `git worktree list --porcelain`, затем выполнить `enrichWorktree` **параллельно** в ограниченном пуле (`8` воркеров) с сохранением исходного детерминированного порядка.
  - Добавить внутренний вариант `listWorktreesWithOptions(ctx, repoDir, sockPath, includeGitStatus bool)` (при `includeGitStatus=false` чтение `.ctx/session.json` и `brief.md` происходит без запуска `git status` на каждом worktree).
- **`internal/ctxclient/brief.go`:**
  - Добавить легкий helper `listOpenSpecChangesLight(repoRoot string)` для связанных worktree: читает только имена каталогов в `openspec/changes/` и `tasks.md` (`ParseTasksFile`), полностью исключая дорогой `openspec.ValidateChange` и `filepath.WalkDir`.
  - В компактном режиме (`full=false`):
    - использовать `listWorktreesWithOptions(..., false)` и приоритизировать связанные worktree (сначала локальные `.worktrees/` и активные `implement`/`review`, затем остальные), чтобы в топ-5 всегда попадали самые релевантные рабочие ветки;
    - запускать `GitStatus` параллельно (пул `8` воркеров, таймаут `1s` на worktree) только для приоритетных worktree (все локальные `.worktrees/` и до `16` первых записей), а не для 80+ старых внешних каталогов субагентов (в `--full` `GitStatus` собирается для всех параллельно).
- **`internal/ctxclient/brief_perf_test.go`:**
  - Герметичные unit-тесты (`t.TempDir()`, без хостовых файлов): параллельный `ListWorktrees` сохраняет порядок и корректно заполняет `DirtyCount`/`Session`, `listOpenSpecChangesLight` извлекает `Name`/`DoneTasks`/`TotalTasks` без валидации, а компактный `BuildBriefSummary` приоритизирует локальные `.worktrees/` и активные фазы перед внешними worktree.

## Boundaries & Constraints

- **Always:**
  - Сохранить полную обратную совместимость публичных сигнатур `ListWorktrees`, `BuildBriefSummary`, `BuildBriefSummaryWithOptions` и JSON-схемы `BriefSummary`.
  - Все операции Git выполняются через существующий `runGit` / `os/exec` с явными аргументами.
  - Тесты полностью герметичны (`t.TempDir()`, `GIT_CONFIG_GLOBAL=/dev/null`) и проходят под `go test -race`.
- **Ask First:**
  - Автоматическое удаление чужих/внешних worktree (не выполняется -- только read-only ускорение и приоритизация).
- **Never:**
  - Не терять точный счетчик всех связанных worktree (`len(LinkedWorktrees)`) и не ослаблять существующие тесты `brief_test.go`.

## Non-Goals

- Автоматическая чистка (`git worktree remove`) каталогов `~/.gemini/antigravity-cli/worktrees/...`.
- Изменение API `CTX Hub`.
