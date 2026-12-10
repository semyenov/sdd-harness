# Capability: harness-daemon-and-hooks

## ADDED Requirements

### Requirement: Соответствие генерируемого `.agents/hooks.json` официальной схеме Antigravity CLI

Генераторы конфигурации хуков Antigravity CLI (`ctx init` в `internal/ctxclient/init_repo.go` и `WriteWorktreeHooks` в `internal/ctxclient/chat.go`) MUST формировать `.agents/hooks.json` в строгом соответствии с официальной спецификацией Antigravity CLI (`hooks.md`). Для tool-событий `PreToolUse` и `PostToolUse` каждый элемент массива MUST иметь Grouped-формат (`{"matcher": "*", "hooks": [{"type": "command", "command": "...", "timeout": <int>}]}`). Для lifecycle-событий `SessionStart`, `PreInvocation`, `PostInvocation` и `Stop` каждый элемент массива MUST иметь Flat-формат (`{"type": "command", "command": "...", "timeout": <int>}`) без обертки `matcher` и `hooks`. Повторный запуск `ctx init` SHALL автоматически обновлять существующий `.agents/hooks.json`, если его содержимое расходится с канонической схемой, и оставлять файл без изменений (`unchanged`), если схема уже актуальна.

#### Scenario: `ctx init` генерирует `.agents/hooks.json` с Grouped-форматом для tool-событий и Flat-форматом для lifecycle-событий
- **GIVEN** валидный Git-репозиторий без `.agents/hooks.json`
- **WHEN** выполняется `ctx init --dir <repo>`
- **THEN** создается `.agents/hooks.json` с объектом `"sdd-harness"` (`"enabled": true`)
- **AND** массивы `PreToolUse` и `PostToolUse` содержат элементы с `"matcher": "*"` и массивом `"hooks"`, где каждый обработчик имеет `"type": "command"`, непустой `"command"` и `"timeout" > 0`
- **AND** массивы `SessionStart`, `PreInvocation` и `Stop` содержат плоские объекты обработчиков (`"type": "command"`, `"command"`, `"timeout" > 0`) без ключей `"matcher"` и `"hooks"`

#### Scenario: `WriteWorktreeHooks` для `agy` формирует идентичную валидную схему `.agents/hooks.json`
- **GIVEN** временный каталог worktree с Git-репозиторием
- **WHEN** вызывается `WriteWorktreeHooks(workDir, "agy", hookBin, sockPath)`
- **THEN** записанный `.agents/hooks.json` проходит ту же проверку схемы: Grouped-формат для `PreToolUse`/`PostToolUse` и Flat-формат без `matcher`/`hooks` для `SessionStart`/`PreInvocation`/`Stop`

#### Scenario: Устаревший `.agents/hooks.json` с оберткой `matcher`/`hooks` на lifecycle-событиях обновляется при `ctx init`
- **GIVEN** Git-репозиторий с существующим `.agents/hooks.json`, в котором `SessionStart`, `PreInvocation` и `Stop` ошибочно обернуты в `{"matcher": "*", "hooks": [...]}`
- **WHEN** выполняется `ctx init --dir <repo>`
- **THEN** `.agents/hooks.json` перезаписывается валидной схемой (Flat для `SessionStart`/`PreInvocation`/`Stop`, Grouped для `PreToolUse`/`PostToolUse`)
- **AND** повторный запуск `ctx init --dir <repo>` возвращает для шага `agent_hooks` статус `unchanged`

#### Scenario: Валидатор схемы отклоняет нарушенный формат событий `hooks.json` (negative)
- **GIVEN** JSON-документ `.agents/hooks.json`, в котором `SessionStart` (или `PreInvocation`, `PostInvocation`, `Stop`) содержит обертку `matcher`/`hooks`, либо `PreToolUse` (или `PostToolUse`) записан в Flat-формате без `matcher`/`hooks`
- **WHEN** документ проверяется валидатором схемы Antigravity CLI `hooks.json`
- **THEN** валидация завершается ошибкой с указанием имени некорректного события

## Scenario -> Test Mapping

| Scenario | Automated Test |
| --- | --- |
| `ctx init` генерирует `.agents/hooks.json` с Grouped-форматом для tool-событий и Flat-форматом для lifecycle-событий | `internal/ctxclient/init_repo_test.go::TestInitRepoAgyHooksSchema` |
| `WriteWorktreeHooks` для `agy` формирует идентичную валидную схему `.agents/hooks.json` | `internal/ctxclient/chat_test.go::TestWriteWorktreeHooksAgySchema` |
| Устаревший `.agents/hooks.json` с оберткой `matcher`/`hooks` на lifecycle-событиях обновляется при `ctx init` | `internal/ctxclient/init_repo_test.go::TestInitRepoMigratesLegacyAgyHooksSchema` |
| Валидатор схемы отклоняет нарушенный формат событий `hooks.json` (negative) | `internal/ctxclient/init_repo_test.go::TestValidateAgyHooksSchemaRejectsInvalidFormats` |
