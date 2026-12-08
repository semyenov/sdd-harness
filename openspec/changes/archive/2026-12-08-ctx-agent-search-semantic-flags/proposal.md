# Proposal: Поддержка семантических флагов в `ctx agent search` (`ctx-agent-search-semantic-flags`)

## Why

Команда `ctx search` поддерживает флаги `--mode` (`hybrid`/`fts`/`semantic`), `--target-uri` и `--min-score`, передавая их через `ctxclient.SearchWithOptions`. В то же время `ctx agent search` (`AgentSearchCmd` в `cmd/ctx/agent_cmd.go`) принимает только `--zone`, `--limit` и `--json`, отклоняя `--mode` ошибкой `unknown flag --mode`. В результате агенты и операторы, использующие пространство имен `ctx agent`, не могут управлять режимом и порогом семантического поиска OpenViking.

## What Changes

- В `cmd/ctx/agent_cmd.go` перевести `AgentCmd.Search` на `SearchCmd` (по аналогии с `Pack PackCmd` строкой выше) либо добавить те же флаги `--mode`, `--target-uri`, `--min-score` и вызов `SearchWithOptions` с удалением дублирующего `AgentSearchCmd`.
- В `cmd/ctx/main_test.go` добавить тест, проверяющий проброс `--mode`, `--target-uri` и `--min-score` из `ctx agent search` в query-параметры `GET /api/v1/search` (`mode`, `target_uri`, `score_threshold`), а также значение по умолчанию `mode=hybrid`.

## Non-Goals

- Изменение HTTP API `/api/v1/search` или клиента `internal/ctxclient` (они уже полностью поддерживают `SearchParams`).
