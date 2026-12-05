# Проектирование: Неймспейс `ctx agent` и эргономика SDD-цикла

## Архитектура

### 1. Операции `ctxclient` (`internal/ctxclient/agent_ops.go` и `brief.go`)

- `FinishChange(ctx, client, FinishChangeOptions) (*FinishChangeResult, error)`:
  1. Проверяет, что в целевом worktree нет неразрешенного `LOCAL SPEC CHANGED` (если сессия в `implement` закреплена за `ChangeName` и live SHA-256 отличается от `SpecSHA256` -> ошибка с подсказкой `ctx agent spec repin`).
  2. Вызывает `ArchiveChange(ctx, client, ArchiveChangeOptions{WorktreeDir, ChangeName, NoSync: opts.Merge || opts.NoSync})` (при `--merge` синхронизация `control-plane` запускается **после** слияния в `main`, чтобы проиндексировался актуальный `main`).
  3. Повторно проверяет `openspec.ValidateAllActive(worktreeDir)`.
  4. Если `opts.Merge`:
     - Определяет ветку worktree (`GitCurrentBranch`) и основной worktree репозитория (`ListWorktrees` -> `IsMain`).
     - Проверяет, что сам feature worktree чист (`GitStatus` == 0, иначе возвращает понятную ошибку с подсказкой закоммитить архив перед `--merge`) и основной worktree чист и на `main`/`master`.
     - Выполняет нативный `git -C <mainRoot> merge --no-edit <branch>` (без shell).
     - Если `!opts.NoSync && client != nil`, вызывает `client.SyncSources(ctx, SyncSourcesRequest{})` и `SyncWorktreeContext(ctx, client, mainRoot, "")`.
     - Если `opts.Cleanup`: удаляет чистый связанный worktree (`RemoveWorktree(ctx, mainRoot, worktreeDir, false)`) и ветку (`git -C <mainRoot> branch -d <branch>`).
- `CleanReviewDiff(ctx, worktreeDir, baseRef string) (string, error)`:
  - Вычисляет базу (`baseRef`, иначе `merge-base HEAD main`/`master`, иначе `HEAD`).
  - Вызывает нативный `git diff <base> -- . :(exclude).context :(exclude).pi-go :(exclude).codex :(exclude).agents/hooks.json :(exclude).agents/mcp_config.json` плюс краткий список новых untracked-файлов вне исключенных каталогов.
- `BuildBrief`:
  - Для каждого связанного worktree вычисляет `BehindMain` через `git rev-list --count HEAD..main` (best-effort, 0 если `main` отсутствует).
  - При доступном `control-plane` выставляет `ControlPlane.WebUIURL = client.BaseURL`.

### 2. Командное дерево `ctx agent` (`cmd/ctx/agent_cmd.go` + `cmd/ctx/main.go`)

- В `CLI` добавляется `Agent AgentCmd \`cmd:"" help:"Единый неинтерактивный интерфейс команд для ИИ-агентов (SDD-цикл и контекст)"\``.
- `AgentCmd` содержит только агентские подкоманды (`brief`, `start`, `phase`, `task`, `spec`, `pack`, `search`, `proposal`, `check`, `diff`, `finish`, `sync`, `audit`) -- **физически без** `tui`, `go`, `chat`, `spec approve`, `proposal approve/reject`, `audit reconcile`.
- В `ctx agent search`, `ctx agent spec list`, `ctx agent proposal list` по умолчанию выводится компактный человекочитаемый формат (экономия токенов без `"$schema"`), а флаг `--json` возвращает полный JSON.

### 3. Укрепление `harnessd` (`internal/harness/`)

- `internal/harness/policy.go`:
  - `reInteractiveTTYCmd` блокирует для агента `ctx tui`, `ctx go`, `ctx chat` и `ctx start ... --open`.
  - `isOrchestrationTool` включает `subagent`, `invoke_subagent`, `ask_question`, `update_steps`, `manage_task`.
- `internal/harness/engine.go`:
  - `refreshSessionFromDisk` синхронизирует очищенные `SpecSlug`, `SpecID`, `SpecSHA256`, `PinnedSpecPath` с диска, а не игнорирует пустые строки.
  - `buildGuidanceBlock` выводит `CLI (ctx agent): brief | start | phase | task | spec | pack | search | proposal | check | diff | finish | sync.` (в пределах 1800 байт).

## Стратегия верификации

- Модульные тесты:
  - `internal/harness/harness_test.go`: `refreshSessionFromDisk` очищает `SpecSlug` после архивации; `PolicyEngine` блокирует `ctx tui`/`ctx go`/`ctx chat`/`ctx start --open`; `ask_question` не создает crash-маркер; `buildGuidanceBlock` содержит `CLI (ctx agent):`.
  - `cmd/ctx/main_test.go`: `ctx agent brief`, `ctx agent task list/done`, `ctx agent search`/`spec list`/`proposal list` (компактный и `--json`), `ctx agent diff`, `ctx agent finish` (в том числе блокировка при `LOCAL SPEC CHANGED` и успешный `--merge --cleanup`).
- Полный прогон `make check` и `go test -race -count=1 ./cmd/harness-hook/...`.
