# Capability: task-context-assembly

## Requirements

### Requirement: API и MCP-инструмент гибридной сборки Task Context Pack
`control-plane` SHALL предоставлять `POST /api/v1/context/pack` и MCP-инструмент `sdd_get_context_pack`, которые собирают дедуплицированный, ограниченный по бюджету байтов набор активных материалов зон `confirmed` и `team`, объединяя закрепленные URI, активные командные решения, поиск Postgres FTS / по точному ID и семантический поиск OpenViking в режиме best-effort.

#### Scenario: Гибридный пакет контекста объединяет командные решения, Postgres FTS и семантические совпадения OpenViking
- **GIVEN** в `control-plane` существуют активные материалы `confirmed` и утвержденное решение `team`, а OpenViking возвращает семантическое совпадение
- **WHEN** аутентифицированный актор вызывает `POST /api/v1/context/pack` с запросом и бюджетом `max_bytes`
- **THEN** `control-plane` возвращает HTTP `200 OK` с дедуплицированными материалами, упорядоченными по приоритету (закрепленные, командные решения, гибридный поиск), суммарный размер которых соблюдает `max_bytes`

#### Scenario: Пакет контекста корректно деградирует при недоступности семантического поиска OpenViking
- **GIVEN** семантический поиск OpenViking возвращает ошибку или не настроен
- **WHEN** аутентифицированный актор вызывает `POST /api/v1/context/pack`
- **THEN** `control-plane` возвращает HTTP `200 OK` с материалами из Postgres FTS и командных решений и устанавливает `semantic_used = false`

### Requirement: Локальная автонастройка MCP в worktree для SDD-агентов
`ctxclient.BuildAgentCommand` SHALL генерировать исключенные из Git конфигурации MCP, указывающие на `control-plane` (`/mcp`) и `OpenViking` (`/mcp`), наряду с конфигурациями хуков для `agy`, `codex` и `pigo` без загрязнения `git status`.

#### Scenario: Запуск agy, codex или pigo настраивает хуки и MCP с исключением из git
- **GIVEN** чистый git worktree и `CONTROL_PLANE_URL`
- **WHEN** `ctxclient.BuildAgentCommand` подготавливает `agy`, `codex` или `pigo`
- **THEN** соответствующий файл конфигурации MCP записывается в `.agents/mcp_config.json`, `.codex/config.toml` или `.pi-go/config.json`, регистрируется в `.git/info/exclude`, и `git status --porcelain` остается пустым

### Requirement: Автоматическая материализация Task Context Pack в worktree
`ctxclient.PrepareWorktree` и `ctxclient.SyncWorktreeContext` SHALL запрашивать Task Context Pack из `control-plane`, когда он доступен, и материализовать его в `.context/{brief.md,spec.md,materials/}` с автоматическим шардированием по заголовкам H2 для крупных документов.

#### Scenario: SyncWorktreeContext наполняет .context/materials/ из пакета контекста control-plane
- **GIVEN** worktree с `.context/session.json` и доступный `control-plane`, содержащий релевантные материалы
- **WHEN** выполняется `SyncWorktreeContext`
- **THEN** `.context/materials/` наполняется очищенными Markdown-файлами, на которые есть ссылки в `.context/brief.md`, при сохранении чистого `git status`

### Requirement: Расширенная сводка SessionStart и оперативные подсказки по тикетам на BeforeTurn
Движок `harnessd` SHALL внедрять ограниченную по размеру ориентировочную сводку на `SessionStart` (фаза, закрепленная спецификация, открытые пункты `tasks.md`, индекс `.context/materials/` и подсказки по MCP) и выполнять ограниченный по времени (<= 150 ms) поиск контекста по ID тикета на `BeforeTurn`, когда в промпте упоминается идентификатор тикета или ADR.

#### Scenario: SessionStart отображает открытые пункты tasks.md и индекс материализованного контекста
- **GIVEN** worktree, содержащий активный OpenSpec-файл `tasks.md` с невыполненными пунктами и материализованные файлы в `.context/materials/`
- **WHEN** срабатывает `SessionStart`
- **THEN** `harnessd` возвращает `InjectContext`, содержащий активную фазу, строки невыполненных задач, имена материализованных файлов и инструкции по MCP в пределах бюджета размера

#### Scenario: BeforeTurn внедряет краткие подсказки контекста для ID тикетов в промпте
- **GIVEN** `harnessd` настроен с обратным вызовом поиска контекста, возвращающим совпадающие материалы для `RISKINT-168`
- **WHEN** `BeforeTurn` получает промпт с упоминанием `RISKINT-168`
- **THEN** `harnessd` внедряет краткие заголовки совпадений и URI `viking://` в `InjectContext` без блокировки хода
