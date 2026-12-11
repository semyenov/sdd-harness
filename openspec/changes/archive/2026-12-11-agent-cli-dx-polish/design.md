# Design: Полировка Agent DX для команд `ctx agent`

## Architecture

1. **Компактный `page wait` (`cmd/ctx/agent_page.go`):**
   - `AgentPageWaitCmd` получает `Full bool` (`name:"full"`).
   - Хелпер `formatPageWaitEnvelope(env actionPageEnvelope, full bool) actionPageEnvelope` при `!full` выставляет `env.Page.BodyMarkdown = ""`.
2. **Быстрый и компактный `brief` (`internal/ctxclient/brief.go`, `cmd/ctx/core_cmd.go`):**
   - `BriefOptions{Full bool}` + `BuildBriefWithOptions(ctx, client, worktreeDir, opts)`.
   - `BuildBrief` вызывает `BuildBriefWithOptions(ctx, client, worktreeDir, BriefOptions{Full: true})`.
   - `collectLinkedWorktreeBriefsWithOptions(ctx, currentRoot, currentBranch, full)`:
     - Собирает метаданные worktrees параллельно (worker pool `sem := make(chan struct{}, 6)`).
     - Если `!full`: проверяет `git merge-tree` только для `currentBranch` (против `baseBranch` и до 6 активных не-main веток) и пропускает `O(N^2)` попарную проверку между чужими ветками; при `currentBranch == baseBranch` не запускает `merge-tree` вовсе.
   - HTTP-вызовы `ListProposals`, `/api/v1/inbox`, `/api/v1/leases` выполняются параллельно через `sync.WaitGroup`.
   - `BriefCmd` получает `Full bool` (`name:"full"`):
     - Если `!c.Full && !c.JSON`, передает `Full: false`, ограничивает отображение `LinkedWorktrees` до 5 самых релевантных (приоритет: `ChangeName != ""`, `DirtyCount > 0`, `feat/*`), сворачивает `WavePlan` в 1 строку.
     - Хелпер `formatBriefCLIHint(cmd string, isAgent bool)` преобразует операторские подсказки (`ctx start ...`, `ctx worktree sync`, `ctx spec validate/repin`) в `ctx agent ...` при `cli.executorKind == "agent"`.
3. **Явный `--capability` в `start` (`internal/ctxclient/workflow.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/core_cmd.go`):**
   - `StartFeatureOptions.Capability` пробрасывается в `ScaffoldOpenSpecChange(prep.TargetDir, slug, opts.Capability, rawName, opts.Why)`.
4. **`maintainers` вывод (`cmd/ctx/maintainers.go`):**
   - `MaintainersListCmd` выводит текст по умолчанию и JSON только при `c.JSON`.
   - Хелпер `stripJSONSchema(raw []byte) []byte` удаляет `"$schema"` при JSON-выводе `maintainers list|resolve`.
5. **Алиасы флагов:**
   - `--task-id` <-> `--task` в `AgentPageCreateCmd`, `AgentMailReplyCmd`, `AgentMailThreadCmd`, `AgentMailWaitCmd`, `AgentMailSubscribeCmd`, `AgentMailUnsubscribeCmd`, `AgentCloseCmd`, `AgentLeaseRegisterCmd`.
   - `--repo` <-> `--dir` в `AgentCloseCmd`.

## Code Map

- `cmd/ctx/agent_page.go` — `--full` для `page wait`, `aliases:"task"` для `page create`.
- `internal/ctxclient/brief.go` — `BriefOptions`, `BuildBriefWithOptions`, параллелизация worktrees/HTTP, отключение `O(N^2)` `merge-tree` при `!Full`.
- `cmd/ctx/core_cmd.go` — `--full` для `BriefCmd`, компактный рендер worktrees/waves, агентские подсказки `ctx agent ...`, `--capability` для `StartCmd`.
- `cmd/ctx/agent_cmd.go` — `--capability` (`aliases:"cap"`) для `AgentStartCmd`.
- `internal/ctxclient/workflow.go` — `StartFeatureOptions.Capability`.
- `cmd/ctx/maintainers.go` — текст по умолчанию в `MaintainersListCmd`, удаление `"$schema"` из JSON.
- `cmd/ctx/agent_mail.go`, `cmd/ctx/agent_close.go`, `cmd/ctx/agent_lease.go` — унификация алиасов `--task`/`--task-id` и `--dir`.
- `cmd/ctx/agent_dx_polish_test.go` — тесты на все 5 сценариев.

## Verification Strategy

- `go test -race ./cmd/ctx/... ./internal/ctxclient/...`
- `ctx agent spec validate --dir <wt> --change agent-cli-dx-polish`
- `ctx agent arch check --dir <wt>`

## Spec Change Log

## Review Triage Log

- 2026-12-11: self-review + race/lint triage: `intent_gap=0, bad_spec=0, patch=2, defer=0, reject=0`; `addressed_findings`:
  1. `cmd/ctx/core_cmd.go:64` (`revive`: заменено `s += 1` на `s++`).
  2. `internal/ctxclient/brief.go` (устранен data race в `TestBriefMergeTreeConflictRadarAndAgentLeaseCLI` возвратом последовательных локальных HTTP-вызовов к `CTX Hub` при сохранении параллельного обхода worktrees).
