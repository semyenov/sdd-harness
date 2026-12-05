# Проектирование: Максимально простой интерфейс команд ctx для человека

## Context

После выделения `ctx agent ...` интерфейс для ИИ-агентов стал строгим и неинтерактивным, а верхний уровень `ctx` остался перегруженным техническими командами и ручными флагами. Упрощение человеческого `ctx` строится поверх существующих `internal/ctxclient` операций без изменения HTTP-контрактов `control-plane`.

## Code Map

- `internal/ctxclient/brief.go` — `BriefControlPlaneSummary` и `BuildBrief` (добавляется подсчет `PendingProposals` с коротким таймаутом).
- `internal/ctxclient/agent_ops.go` — `FinishChange` и `ResolveActiveChangeName`.
- `cmd/ctx/human_cmd.go` — человеческие команды `GoCmd`, `DoneCmd` (алиас `finish`), `ApproveCmd`, `RejectCmd`, `WebCmd`, плюс помощник открытия URL в браузере и интерактивного подтверждения `[y/N]`.
- `cmd/ctx/main.go` — обновленные `CLI` (группы и `hidden:""` на plumbing-командах), `StatusCmd`, `SyncCmd`, `SearchCmd`, короткие флаги `-o` на `StartCmd.Open` и `-r` на `NextCmd.RunStep`, и обновленный `conciseUsage`.
- `internal/harness/policy.go` — расширение `reGovernanceBypassCmd` (`ctx approve|reject`) и `reInteractiveTTYCmd` (`ctx web`, `ctx start ... -o`).

## Decisions

1. **`ctx go [agent]`**: выделенная структура `GoCmd` с опциональным позиционным аргументом `AgentArg` (в дополнение к флагу `--agent`), делегирующая в `ChatCmd`.
2. **`ctx status`**: единая человекочитаемая сводка на базе `ctxclient.BuildBrief` (с показом `PendingProposals` и `Web Portal`), плюс `--json` для скриптов.
3. **`ctx done [change]`** (алиас `finish`): если `[change]` не указан, вызывает `ResolveActiveChangeName(dir)`. При `-m`/`--merge` выполняет архивацию, слияние в `main`, sync и очистку worktree/ветки по умолчанию (флаг `--no-cleanup` оставляет worktree).
4. **`ctx approve [target]` и `ctx reject <id> [reason]`**:
   - Без аргументов `ctx approve` загружает pending proposals и draft specs и печатает чистый список с ID/slug, типом, заголовком и коротким SHA.
   - С аргументом `ctx approve <target>` ищет pending proposal по точному ID или уникальному префиксу ID, либо draft spec по slug; печатает заголовок, короткий SHA-256 и предпросмотр текста; запрашивает подтверждение `Утвердить? [y/N]: ` из `cli.in` (если не передан `-y`/`--yes`) и вызывает `ApproveProposal` или `ApproveSpec` с точным `expected_sha256` (+ `expected_revision`).
   - `ctx reject <id> [reason]` находит pending proposal по точному ID или уникальному префиксу ID, спрашивает подтверждение (если не передан `-y`/`--yes`) и вызывает `RejectProposal` с точным `expected_sha256`.
5. **`ctx sync`**: вызывает `SyncSources` на control-plane, а затем (если не указан `--no-local` и не `--republish-openviking`) обновляет локальный `.context/` через `SyncWorktreeContext`.
6. **`ctx web`**: вычисляет `WebUIURL` из `cli.effectiveURL()`, печатает URL и (если не `--print` / `-p` и терминал интерактивный) открывает браузер через `open` (macOS) / `xdg-open` (Linux) через `exec.Command` с явным списком аргументов.
7. **Скрытие служебных команд**: в `CLI` команды `Brief`, `Pack`, `Check`, `Spec`, `Proposal`, `Worktree`, `Audit`, `Chat`, `Tui` помечаются `hidden:""` — они полностью работают при вызове, но не загромождают `ctx --help`.

## Spec Change Log

- Исходная версия спецификации `simplify-human-ctx-cli`.

## Review Triage Log

- Будет заполнен по результатам проверки.
