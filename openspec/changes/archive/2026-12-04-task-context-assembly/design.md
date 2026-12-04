# Дизайн: Сборка контекста задачи (`task-context-assembly`)

## Обзор архитектуры

Контекст проходит через четыре ограниченных слоя:

1. **Push L0/L1 на `SessionStart` (`internal/harness/engine.go`):**
   - Читает `.context/session.json`, открытые строки `- [ ]` из `tasks.md` активного изменения (до 10) и имена файлов из `.context/materials/`.
   - Инжектирует компактный блок ориентации (<= 1800 байт), напоминающий агенту об ограничениях фазы, открытых задачах, материализованных файлах и доступных MCP-серверах (`sdd-control-plane`, `openviking`).
2. **Гибридный пакет контекста (`POST /api/v1/context/pack` + MCP `sdd_get_context_pack`):**
   - Поля запроса: `query`, `spec_slug`, `pinned_uris`, `include_team_decisions` (по умолчанию true), `limit` (по умолчанию 8, максимум 16), `max_bytes` (по умолчанию 120000).
   - Источники кандидатов объединяются и дедуплицируются по `viking_uri`:
     1. Явные `pinned_uris` (наивысший приоритет)
     2. Активные решения `zone=team` (`ListActiveMaterials([ZoneTeam])`)
     3. Совпадения Postgres FTS + точные совпадения по ID (`SearchMaterials`)
     4. Семантические совпадения OpenViking (`Searcher.Find`, по принципу best-effort с плавным откатом, если OpenViking недоступен или возвращает ошибку), разрешаемые в полные активные материалы в Postgres по `viking_uri`.
   - Применяет строгий лимит количества элементов (`limit`) и суммарный бюджет байт (`max_bytes`) перед возвратом `ContextPack` (`spec`, `materials`, `total_bytes`, `semantic_used`).
3. **Материализация в worktree (`internal/ctxclient/worktree.go`):**
   - Извлекает поисковый запрос задачи из `specSlug`, имени ветки и заголовка/идентификаторов тикетов активного `openspec/changes/*/proposal.md`.
   - Вызывает `Client.BuildContextPack`, когда `control-plane` доступен, и передает полученный `[]harness.ContextMaterial` в `harness.MaterializeContext` (сохраняя чистоту `.git/info/exclude` и автоматическое разбиение по заголовкам H2 для документов >12 КБ).
   - Плавно деградирует в офлайне (сохраняет существующий `.context/spec.md` и записывает `.context/brief.md` без ошибки).
4. **Автоподключение MCP для локальных агентов (`internal/ctxclient/chat.go`):**
   - Записывает исключенные из git конфигурации MCP с правами `0600` рядом с хуками:
     - `agy`: `.agents/mcp_config.json`
     - `codex`: `.codex/config.toml` (только если отсутствует или управляется `sdd-harness`, с использованием `bearer_token_env_var = "CONTROL_PLANE_TOKEN"`, чтобы в TOML не записывался сырой токен)
     - `pigo`: секция `mcp.servers` объединяется в `.pi/config.json`
   - Передает `OPENVIKING_URL`, `OPENVIKING_API_KEY`, `CONTROL_PLANE_URL` и `CONTROL_PLANE_TOKEN` в окружение дочернего процесса.
5. **Just-in-Time поиск тикетов на `BeforeTurn` (`internal/harness/daemon.go`, `internal/harness/engine.go`):**
   - Извлекает уникальные идентификаторы тикетов/ADR (`\b[A-Z]{2,12}-\d+\b`) из `req.Prompt` (не более 3 за ход).
   - Вызывает опциональный callback `OnLookupContext(ctx, query)` со строгим дедлайном 150 ms; если возвращены совпадения, добавляет компактные подсказки `Relevant context for <ID>: <title> (<viking_uri>)` в `InjectContext`.

## Безопасность и инварианты

- `cmd/harness-hook`, `internal/hookwire` и `internal/adapters/*` остаются на 100% написанными на стандартной библиотеке Go.
- Все сгенерированные файлы `.context/`, `.agents/`, `.codex/` и `.pi/` регистрируются в `.git/info/exclude`, чтобы `git status` оставался чистым.
- Сканирование секретов и редактирование PII остаются fail-closed на границах приема данных и промптов; пакеты контекста отдают только активные, уже очищенные материалы `confirmed` и `team`.
