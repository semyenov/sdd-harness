# Proposal: fix-agy-hooks-json-schema

## Why

Официальная спецификация Antigravity CLI (`hooks.md`) строго разделяет формат массивов обработчиков в `.agents/hooks.json` по типу события:

- **Grouped-формат** (`[{"matcher": "*", "hooks": [{"type": "command", "command": "...", "timeout": N}]}]`): только для tool-событий `PreToolUse` и `PostToolUse`.
- **Flat-формат** (`[{"type": "command", "command": "...", "timeout": N}]`, без обертки `matcher`/`hooks`): для событий жизненного цикла `SessionStart`, `PreInvocation`, `PostInvocation` и `Stop`.

В текущей реализации `internal/ctxclient/init_repo.go` (`runInitHooksStep`) вспомогательная функция `agyHookEntry` оборачивает в Grouped-формат (`matcher` + `hooks`) **все** события, включая `SessionStart`, `PreInvocation` и `Stop`. Из-за этого сгенерированный командой `ctx init` файл `.agents/hooks.json` нарушает схему Antigravity CLI, что приводит к ошибкам десериализации или игнорированию lifecycle-хуков при запуске `agy`. При этом `internal/ctxclient/chat.go` (`WriteWorktreeHooks`) уже использует корректное разделение Flat/Grouped, но не разделяет общую схему с `ctx init` и не покрыт единым автотестом валидации схемы `hooks.json`.

## What Changes

1. Исправить генерацию `.agents/hooks.json` в `internal/ctxclient/init_repo.go` (`runInitHooksStep`) под официальную спецификацию Antigravity CLI:
   - `PreToolUse` и `PostToolUse` генерируются в Grouped-формате (`matcher: "*"` + массив `hooks` с `type: "command"`, `command`, `timeout`).
   - `SessionStart`, `PreInvocation`, `PostInvocation` (при наличии) и `Stop` генерируются в Flat-формате (массив объектов `{"type": "command", "command": "...", "timeout": N}` без обертки `matcher`/`hooks`).
2. Синхронизировать генерацию `.agents/hooks.json` между `ctx init` (`internal/ctxclient/init_repo.go`) и `WriteWorktreeHooks` (`internal/ctxclient/chat.go`), обеспечив единый контракт схемы для обоих путей.
3. Обновить локальный `.agents/hooks.json` в репозитории (при его наличии / через `ctx init`) до актуальной схемы.
4. Добавить автоматизированные тесты, строго проверяющие JSON-схему сгенерированного `.agents/hooks.json` (наличие `matcher`/`hooks` строго для `PreToolUse`/`PostToolUse` и отсутствие `matcher`/`hooks` для `SessionStart`/`PreInvocation`/`PostInvocation`/`Stop`).

## Boundaries & Constraints

- Чистый Go 1.26+, единый `go.mod`, без внешних зависимостей для `internal/adapters/agy`.
- Затрагиваемые пути реализации: `internal/ctxclient/` (`init_repo.go`, `chat.go`, тесты), при необходимости `internal/adapters/agy/`, `cmd/ctx/`, `.agents/hooks.json`.
- Не затрагиваются: `internal/api/`, `internal/store/`, `internal/sources/`, `cmd/ctx-serve`, схема PostgreSQL и протокол OpenViking.
- Все тесты должны быть герметичными (`t.TempDir()`, `CTX_HOME`/`HOME`) и не обращаться к хостовому `~/.ctx` или рабочим `.worktrees/`.

## Non-Goals

- Изменение формата `.codex/hooks.json` или `.pi-go/config.json`.
- Изменение wire-протокола `internal/hookwire` или обработчиков событий `ctx daemon`.
- Добавление новых типов хуков или изменение таймаутов/команд `ctx hook --agent=agy`.
