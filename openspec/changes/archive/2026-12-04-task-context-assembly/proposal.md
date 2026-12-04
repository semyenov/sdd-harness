# Предложение: Сборка контекста задачи для SDD-агентов

## Зачем

Агенты, запускаемые локально через `ctx chat` или `ctx tui` (`agy`, `codex`, `pigo`), сейчас стартуют с минимальным контекстом:

1. **Нет автоподключения MCP для локальных агентов:** `ctxclient.BuildAgentCommand` записывает файлы хуков (`.agents/hooks.json`, `.codex/hooks.json`, `.pi/config.json`), но не подключает MCP-серверы `control-plane` (`/mcp`) или `OpenViking` (`/mcp`) для локальных запусков в worktree.
2. **Пустой `.context/materials/`:** `harness.MaterializeContext` поддерживает детерминированное шардирование по H2 внутри `.context/materials/`, но `PrepareWorktree`, `UpdateWorktreePhase` и `SyncWorktreeContext` никогда не собирают и не материализуют релевантные документы задачи.
3. **Скудная ориентация в хуках:** `SessionStart` выдает одну строку без открытых пунктов `tasks.md`, индекса материализованных материалов или подсказок по MCP-инструментам, а `BeforeTurn` не подсвечивает подходящие документы, когда пользователь упоминает новый идентификатор тикета (например, `RISKINT-168`).

## Что меняется

Ввести четырехслойный конвейер доставки контекста "Push L0/L1 + Pull L2" (`task-context-assembly`):

1. **Гибридный API и MCP для пакета контекста задачи (`internal/openviking`, `internal/api`, `internal/mcp`):**
   - Добавить семантический поиск `Find(ctx, query, limit)` в `internal/openviking/client.go`, вызывающий `POST /api/v1/search/find` в OpenViking (векторы `bge-m3`).
   - Открыть `POST /api/v1/context/pack` в `control-plane`, собирающий дедуплицированный пакет в пределах бюджета из: закрепленной спецификации, активных решений `zone=team`, поиска Postgres FTS/exact-ID и семантического поиска OpenViking (с плавной деградацией до одного Postgres, когда OpenViking недоступен).
   - Открыть инструмент `sdd_get_context_pack` на `/mcp`, чтобы агенты могли запрашивать свежий пакет задачи по требованию.
2. **Автоподключение локального MCP (`internal/ctxclient/chat.go`):**
   - Автоматически генерировать исключенные из git конфигурации MCP рядом с хуками для `agy` (`.agents/mcp_config.json`), `codex` (`.codex/config.toml`) и `pigo` (`.pi/config.json`) с правами `0600` и без отслеживаемых секретов.
3. **Материализация в worktree (`internal/ctxclient/worktree.go`):**
   - Собирать и материализовать `.context/{brief.md,spec.md,materials/}` (включая шарды по H2 для крупных документов) в `PrepareWorktree`, `SyncWorktreeContext` и `UpdateWorktreePhase`, используя slug спецификации, имя ветки, сводку/идентификаторы тикетов из локального `proposal.md` и закрепленные URI.
4. **Насыщенный `SessionStart` и Just-in-Time хук `BeforeTurn` (`internal/harness/engine.go`, `internal/harness/daemon.go`):**
   - Обогатить `InjectContext` в `SessionStart` (с ограничением <= 1800 байт) фазой, SHA закрепленной спецификации, открытыми пунктами `tasks.md`, индексом `.context/materials/` и подсказками по MCP.
   - Добавить ограниченный по времени (таймаут <= 150 ms) поиск по идентификатору тикета (`[A-Z]{2,12}-\d+`, `ADR-\d+`) в `BeforeTurn`, выводящий релевантные `viking://` URI при упоминании в пользовательском промпте.

## Вне рамок (Non-Goals)

- Прямая инжекция полных тел документов L2 в системные промпты (L2 живет на диске в `.context/materials/` или за MCP-инструментами).
- Модификация upstream-кода OpenViking или Bifrost.
- Добавление сторонних зависимостей в `cmd/harness-hook`.
