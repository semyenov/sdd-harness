# Design: Поддержка семантических флагов в `ctx agent search` (`ctx-agent-search-semantic-flags`)

## Архитектурное решение

- `SearchCmd` (`cmd/ctx/core_cmd.go:482-514`) и `AgentSearchCmd` (`cmd/ctx/agent_cmd.go:218-240`) имеют идентичный вывод (`--json` и `printCompactSearchHits`) и отличаются только тем, что `SearchCmd` поддерживает `--mode` (`default:"hybrid"`), `--target-uri` и `--min-score` и вызывает `cli.client().SearchWithOptions(...)`.
- В `cmd/ctx/agent_cmd.go:29` заменить `Search AgentSearchCmd` на `Search SearchCmd` (сохраняя help-текст команды) и удалить дублирующий тип `AgentSearchCmd` (`cmd/ctx/agent_cmd.go:218-240`), как уже сделано для `Pack PackCmd` (`cmd/ctx/agent_cmd.go:28`).

## Тестирование

- Добавить юнит-тест в `cmd/ctx/main_test.go` с `httptest.Server`, который:
  1. Вызывает `ctx agent search "openviking" --mode semantic --target-uri viking://resources/specs/ --min-score 0.5 --limit 5` и проверяет query-параметры `q=openviking`, `mode=semantic`, `target_uri=viking://resources/specs/`, `score_threshold=0.500`, `limit=5`.
  2. Вызывает `ctx agent search "openviking"` без флагов и проверяет `mode=hybrid` и отсутствие `target_uri` и `score_threshold`.
