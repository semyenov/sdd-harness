# Proposal: auto-repo-id-cli-and-mcp

## Problem Statement

В многорепозиторной инсталляции CTX Hub пользователи и агенты запускают CLI-команды (`ctx pack`, `ctx search`, `ctx agent propose`, `ctx agent page`, `ctx agent team-task`) и вызывают MCP-инструменты (`sdd_get_spec`, `sdd_search_context`, `sdd_list_decisions`, `sdd_get_context_pack`, `sdd_propose_note`) внутри конкретного git-репозитория или worktree. Сейчас:

1. `ctxclient.Client` не определяет автоматически текущий репозиторий и не передает заголовок `X-CTX-Repo-ID` в запросы к control-plane.
2. CLI-команды (`ctx pack`, `ctx search`, `ctx agent propose`, `ctx agent page`, `ctx agent team-task`) требуют ручного указания `--repo` (либо вообще не поддерживают `--repo` / `--all-repos`, как `ctx search`), из-за чего запросы и создаваемые сущности оказываются без привязки к репозиторию или смешивают контекст разных репозиториев.
3. MCP-инструменты `sdd_get_spec`, `sdd_list_decisions`, `sdd_propose_note` не принимают `repo_id`, а `sdd_search_context` и `sdd_get_context_pack` не поддерживают fallback на HTTP-заголовок `X-CTX-Repo-ID`, что нарушает изоляцию при работе агентов через Streamable HTTP MCP.

## Proposed Solution

1. Добавить детерминированный резолвер `ResolveRepoID(dir, explicit string) string` в пакет `internal/ctxclient` со строгим приоритетом источников:
   - явный параметр `explicit` (флаг `--repo`);
   - поле `repo_id` из `openspec/architecture.yaml` в корне репозитория/worktree;
   - привязка из `.ctx/session.json` (если задана);
   - имя корневого каталога git-репозитория (`git rev-parse --show-toplevel` / `filepath.Base`).
2. Добавить поле `RepoID` в `ctxclient.Client` и автоматическую отправку HTTP-заголовка `X-CTX-Repo-ID` (при непустом `RepoID`) в `DoJSON` и SSE-запросах, а также явный opt-out через флаг `--all-repos` в CLI.
3. Обеспечить авто-подстановку `repo_id` и поддержку `--repo` / `--all-repos` в CLI-командах: `ctx pack`, `ctx search`, `ctx agent propose`, `ctx agent page`, `ctx agent team-task`.
4. Обеспечить поддержку параметра `repo_id` (с fallback на HTTP-заголовок `X-CTX-Repo-ID` из контекста запроса) во всех 5 MCP-инструментах (`sdd_get_spec`, `sdd_search_context`, `sdd_list_decisions`, `sdd_get_context_pack`, `sdd_propose_note`).
5. Покрыть функциональность герметичными тестами CLI (`t.TempDir()`, без обращения к `~/.ctx` и хостовым worktree) и тестами MCP на строгую изоляцию двух репозиториев.

## Non-Goals

- Изменение схемы БД PostgreSQL или миграций `internal/store/` (колонки `repo_id` / `repo_name` и методы репозитория уже существуют или расширяются только в рамках существующих контрактов).
- Изменение веб-интерфейса `/specs`, `/architecture` или `/inbox`.
- Автоматическая регистрация новых репозиториев в CTX Hub при вызове read-only команд.

## Acceptance Criteria

- `ctxclient.ResolveRepoID(dir, explicit)` детерминированно возвращает идентификатор репозитория по цепочке приоритетов `explicit -> openspec/architecture.yaml -> .ctx/session.json -> git root`.
- `ctxclient.Client` передает `X-CTX-Repo-ID` при непустом `RepoID` и не передает заголовок при явном opt-out `--all-repos`.
- `ctx pack`, `ctx search`, `ctx agent propose`, `ctx agent page`, `ctx agent team-task` автоматически подставляют `repo_id` и поддерживают `--repo` / `--all-repos`.
- Все 5 MCP-инструментов поддерживают `repo_id` и fallback на `X-CTX-Repo-ID`, строго изолируя данные двух разных репозиториев.
- `make check` и `ctx agent arch check --dir .` проходят без ошибок.
