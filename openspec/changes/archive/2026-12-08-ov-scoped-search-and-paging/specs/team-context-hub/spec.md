# Capability: team-context-hub

## ADDED Requirements

### Requirement: Проброс `TargetURIs` и `ScoreThreshold` в OpenViking при сборке пакета и гибридном поиске
When `contextpack.Assemble` или `contextpack.HybridSearch` выполняет семантический поиск с `Publisher`, реализующим `openviking.ScopedSearcher`, система SHALL передавать `TargetURIs`/`TargetURI` и `ScoreThreshold` напрямую в `FindScoped` (с fallback на `Searcher.Find`), сохраняя пост-фильтрацию по авторитетному состоянию PostgreSQL (исключение `revoked` и внеобластных материалов).

#### Scenario: `Assemble` и `HybridSearch` используют `ScopedSearcher` и сохраняют fail-closed фильтрацию
- **GIVEN** `control-plane` с `ScopedSearcher` и активными/отозванными материалами в PostgreSQL
- **WHEN** вызываются `Assemble` с `TargetURIs: ["viking://resources/specs"]` и `ScoreThreshold: 0.45` или `HybridSearch` с `TargetURI: "viking://resources/specs"`
- **THEN** в `FindScoped` передаются заданные `TargetURIs` и `ScoreThreshold`, а отозванные материалы исключаются из результата даже если их вернул семантический поиск
