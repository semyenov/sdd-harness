# Capability Delta: tui-cli

## ADDED Requirements

### Requirement: Однострочный L0-журнал `ctx agent log` и автоматический fail-open пульс вех жизненного цикла
The `ctx agent` CLI namespace SHALL provide `ctx agent log "<text>"` (with alias `ctx agent note`) that automatically resolves `task_id` and `SessionID` from `.ctx/session.json` in `--dir` (default `.`), supports `--body-file`, `--task-id`, `--ref`, `--version`, `--audience`, and `--json`, and posts a non-blocking `L0` `status_note` via `POST /api/v1/tasks/{task_id}/messages`. In addition, `ctx agent start`, `ctx agent phase`, `ctx agent check`, and `ctx agent finish` SHALL emit concise, metadata-only fail-open `L0` `status_note` milestones into the bound task thread unless `--no-log` is specified, without leaking raw test stdout/stderr or failing the command when `control-plane` is offline or `task_id` is absent.

#### Scenario: Однострочный `ctx agent log` автоматически подхватывает task_id и SessionID из worktree
- **GIVEN** worktree с `.ctx/session.json` (`task_id=T1`, `agent_conversation_id=sess-log-1`) и доступный `control-plane`
- **WHEN** агент выполняет `ctx agent log --dir <wt> "Реализована фильтрация L0"` (или `ctx agent note --dir <wt> --body-file note.md`)
- **THEN** клиент отправляет `POST /api/v1/tasks/T1/messages` с `kind=status_note`, заголовками `X-Executor-Kind: agent` и `X-Agent-Session: sess-log-1` и выводит компактное подтверждение (или JSON при `--json`).

#### Scenario: Автоматические L0-вехи при phase/check/finish работают fail-open и отключаются через `--no-log`
- **GIVEN** worktree с привязанным `task_id=T1` и `.harness/checks.json`
- **WHEN** выполняются `ctx agent check --dir <wt>` (при доступном и при недоступном `control-plane`) и `ctx agent check --dir <wt> --no-log`
- **THEN** при доступном сервере отправляется метаданно-чистый `status_note` со статусом и длительностью проверок, при недоступном сервере команда завершается успешно по результату локальных проверок, а при `--no-log` сетевая отправка L0-заметки не выполняется.

### Requirement: Однострочная публикация предложений `ctx agent propose` и автопривязка `ProposalCreateCmd`
The `ctx agent` CLI namespace SHALL provide `ctx agent propose "<title>" [--kind note|decision|spec_delta] [--body ... | --body-file ...] [--dir .] [--task-id ...] [--spec-id ...] [--json]`, and existing `ProposalCreateCmd` (`ctx proposal create` / `ctx agent proposal create`) SHALL support `--dir` and `--body-file`, resolve `task_id` and `SessionID` from `.ctx/session.json` when `--task-uuid` is omitted, and post to `POST /api/v1/proposals` with `ExecutorIdentity` headers.

#### Scenario: Агент публикует находку в /proposals одной командой `ctx agent propose` с автоподхватом task_id
- **GIVEN** worktree с `.ctx/session.json` (`task_id=T1`, `agent_conversation_id=sess-prop-1`) и доступный `control-plane`
- **WHEN** агент выполняет `ctx agent propose --dir <wt> "Инвариант L0-якоря" --kind decision --body "Всегда выбирать status_note при gate=L0"`
- **THEN** запрос `POST /api/v1/proposals` отправляется с `task_uuid=T1`, `kind=decision`, заголовками `ExecutorIdentity` и возвращает идентификатор, статус `pending` и ссылку `/proposals`.

### Requirement: Автоматическая сборка полных документов OpenSpec в `ctx agent checkpoint create`
The `ctx agent` CLI namespace SHALL provide `ctx agent checkpoint create --stage plan|review [--change <slug>] [--dir .] [--to <actor>] [--gate L2] [--checks-summary "..."] [--wait] [--timeout 2h] [--json]`, which SHALL automatically assemble the complete, untruncated contents of `proposal.md`, `design.md`, `tasks.md`, and all `specs/*/spec.md` files for the active OpenSpec change (plus `diff --stat`, `ReviewSnapshot` SHA, and verification summary when `--stage review`), publish an idempotent `ActionPage` via `POST /api/v1/pages` with auto-bound `task_id` and `ExecutorIdentity`, and optionally wait over SSE for the human response when `--wait` is passed.

#### Scenario: `ctx agent checkpoint create` включает все документы OpenSpec без обрезки и поддерживает `--wait`
- **GIVEN** worktree с валидным изменением OpenSpec (`proposal.md`, `design.md`, `tasks.md`, `specs/tui-cli/spec.md`) и доступный `control-plane`
- **WHEN** агент выполняет `ctx agent checkpoint create --stage plan --change demo --dir <wt> --json` (и `ctx agent checkpoint create --stage review --change demo --dir <wt> --checks-summary "go-test PASS"`)
- **THEN** опубликованная страница `ActionPage` содержит полные тексты всех четырех документов OpenSpec без обрезки, детерминированный `idempotency_key`, стандартные варианты выбора A/B/C, а в режиме `review` дополнительно содержит `ReviewSnapshot` SHA и сводку измененных файлов.

### Requirement: Компактные режимы `ctx agent diff` (`--stat`, `--sha-only`, `--json`) и алиас `ctx agent checklist`
`ctx agent diff` SHALL support `--stat`, `--sha-only`, and `--json` flags that record the exact same canonical `.ctx/review-snapshot.json` as full `ctx agent diff` while outputting only the file summary, snapshot SHA-256, or structured JSON report instead of the full patch text. `ctx agent` SHALL also expose `checklist` as an alias for `ctx agent task` (`tasks.md` checklist operations).

#### Scenario: `ctx agent diff --sha-only` и `--stat` фиксируют снимок ревью без дампа патча, а `ctx agent checklist` работает с `tasks.md`
- **GIVEN** worktree с измененным Go-файлом и активным `tasks.md`
- **WHEN** агент запускает `ctx agent diff --dir <wt> --sha-only`, `ctx agent diff --dir <wt> --stat`, `ctx agent diff --dir <wt> --json` и `ctx agent checklist list --dir <wt>`
- **THEN** `.ctx/review-snapshot.json` записывается на диск, `--sha-only` выводит только 64-символьный SHA-256, `--stat` выводит список файлов без текста патча, `--json` выводит валидный JSON со списком файлов и SHA, а `ctx agent checklist list` выводит пункты из `tasks.md`.

### Requirement: Команды оркестрации параллельных волн `ctx wave plan|status|up|merge`
The `ctx` CLI SHALL provide `ctx wave plan`, `ctx wave status`, `ctx wave up`, and `ctx wave merge` (and read-only `ctx agent wave plan|status`) built on `openspec.AnalyzeActiveWaves`, `GitMergeTreeCheckRefs`, and `ctxclient.FinishChange --merge` (`sdd-merge.lock`). `ctx wave up` SHALL enforce a maximum batch concurrency of 4 parallel waves and fail-closed on `owned_paths` overlaps between target waves, and `ctx wave merge` SHALL merge waves sequentially while stopping fail-closed on the first error without bypassing `ReviewSnapshot` or `sdd-merge.lock`.

#### Scenario: `ctx wave plan`, `ctx wave status` и `ctx wave up` контролируют лимит параллелизма и пересечения `owned_paths`
- **GIVEN** репозиторий с двумя независимыми активными волнами (`wave-a`, `wave-b`) без пересечения `owned_paths`
- **WHEN** оператор запускает `ctx wave plan --json`, `ctx wave status --json`, `ctx wave up w1 w2 w3 w4 w5` (5 волн > лимита 4) и `ctx wave up wave-c`
- **THEN** `plan` и `status` возвращают граф готовности и конфликты, попытка поднять 5 волн одновременно отклоняется с ошибкой лимита concurrency, а `ctx wave up wave-c` создает связанный worktree `feat/wave-c` в фазе `spec`.
