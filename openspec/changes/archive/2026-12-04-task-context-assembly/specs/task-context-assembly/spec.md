# Capability: task-context-assembly

## ADDED Requirements

### Requirement: Гибридный API сборки пакета контекста задачи и MCP-инструмент
`control-plane` SHALL предоставлять `POST /api/v1/context/pack` и MCP-инструмент `sdd_get_context_pack`, которые собирают дедуплицированный, ограниченный по байтовому бюджету набор активных материалов `confirmed` и `team`, объединяя закрепленные URI, активные командные решения, поиск Postgres FTS/exact-ID и семантический поиск OpenViking в режиме best-effort.

#### Scenario: Гибридный пакет контекста объединяет командные решения, Postgres FTS и семантические совпадения OpenViking
- **GIVEN** в `control-plane` существуют активные материалы `confirmed` и одобренное решение `team`, а OpenViking возвращает семантическое совпадение
- **WHEN** аутентифицированный актор вызывает `POST /api/v1/context/pack` с запросом и бюджетом `max_bytes`
- **THEN** `control-plane` возвращает HTTP `200 OK` с дедуплицированными материалами, упорядоченными по приоритету (закрепленные, командные решения, гибридный поиск), чей суммарный размер соблюдает `max_bytes`

#### Scenario: Пакет контекста корректно деградирует при недоступности семантического поиска OpenViking
- **GIVEN** семантический поиск OpenViking возвращает ошибку или не настроен
- **WHEN** аутентифицированный актор вызывает `POST /api/v1/context/pack`
- **THEN** `control-plane` возвращает HTTP `200 OK` с материалами из Postgres FTS и командных решений и устанавливает `semantic_used = false`

### Requirement: Автоподключение MCP в локальном worktree для SDD-агентов
`ctxclient.BuildAgentCommand` SHALL генерировать исключенные из git конфигурации MCP, указывающие на `control-plane` (`/mcp`) и `OpenViking` (`/mcp`), рядом с конфигурациями хуков для `agy`, `codex` и `pigo`, не загрязняя `git status`.

#### Scenario: Запуск agy, codex или pigo настраивает хуки и MCP с исключением из git
- **GIVEN** чистый git worktree и `CONTROL_PLANE_URL`
- **WHEN** `ctxclient.BuildAgentCommand` подготавливает `agy`, `codex` или `pigo`
- **THEN** соответствующий файл конфигурации MCP записывается по пути `.agents/mcp_config.json`, `.codex/config.toml` или `.pi-go/config.json`, регистрируется в `.git/info/exclude`, и `git status --porcelain` остается пустым

### Requirement: Автоматическая материализация пакета контекста задачи в worktree
`ctxclient.PrepareWorktree` и `ctxclient.SyncWorktreeContext` SHALL запрашивать пакет контекста задачи у `control-plane`, когда он доступен, и материализовать его в `.context/{brief.md,spec.md,materials/}` с автоматическим шардированием по H2 для крупных документов.

#### Scenario: SyncWorktreeContext заполняет .context/materials/ из пакета контекста control-plane
- **GIVEN** worktree с `.context/session.json` и доступный `control-plane`, содержащий релевантные материалы
- **WHEN** выполняется `SyncWorktreeContext`
- **THEN** `.context/materials/` заполняется очищенными Markdown-файлами, на которые есть ссылки в `.context/brief.md`, при сохранении чистого `git status`

### Requirement: Насыщенная ориентация SessionStart и Just-in-Time подсказки по тикетам в BeforeTurn
Движок `harnessd` SHALL инжектировать ограниченную сводку ориентации `SessionStart` (фаза, закрепленная спецификация, открытые пункты `tasks.md`, индекс `.context/materials/` и подсказки MCP) и выполнять ограниченный по времени (<= 150 ms) поиск контекста по ID тикета на `BeforeTurn`, когда промпт упоминает идентификатор тикета или ADR.

#### Scenario: SessionStart выводит открытые пункты tasks.md и индекс материализованного контекста
- **GIVEN** worktree, содержащий активный OpenSpec `tasks.md` с невыполненными пунктами и материализованные файлы в `.context/materials/`
- **WHEN** срабатывает `SessionStart`
- **THEN** `harnessd` возвращает `InjectContext`, содержащий активную фазу, строки невыполненных задач, имена материализованных файлов и подсказки MCP в пределах бюджета размера

#### Scenario: BeforeTurn инжектирует краткие подсказки контекста для идентификаторов тикетов в промпте
- **GIVEN** `harnessd` настроен с callback-функцией поиска контекста, возвращающей подходящие материалы для `RISKINT-168`
- **WHEN** `BeforeTurn` получает промпт с упоминанием `RISKINT-168`
- **THEN** `harnessd` инжектирует краткие подходящие заголовки и `viking://` URI в `InjectContext` без блокирования хода
