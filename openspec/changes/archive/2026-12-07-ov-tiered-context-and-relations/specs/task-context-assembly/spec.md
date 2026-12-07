# Capability: task-context-assembly

## ADDED Requirements

### Requirement: Прогрессивная сборка L0/L1/L2, гибридный RRF и граф связей в contextpack
When `POST /api/v1/context/pack`, `GET /api/v1/search`, or MCP `sdd_get_context_pack`/`sdd_search_context` assembles context, `control-plane` SHALL degrade non-pinned materials progressively (`L2 -> L1 -> L0`) using PostgreSQL-cached `abstract_l0`/`overview_l1` with bounded best-effort OpenViking `Abstract`/`Overview` fallback instead of truncating blindly, SHALL resolve directory hits deterministically via sorted `byDir`, SHALL merge parallel Postgres FTS and scoped OpenViking semantic search (`TargetURI`, `ScoreThreshold`) via Reciprocal Rank Fusion (RRF) plus 1-hop `Relations`, and SHALL post-filter every OpenViking URI/abstract against active `confirmed`/`team` materials in PostgreSQL while degrading to FTS within `<= 2s` if OpenViking is unavailable.

#### Scenario: Прогрессивная деградация L2->L1->L0 и защита закрепленной ревизии
- **GIVEN** пакет контекста с ограниченным `max_bytes`, закрепленный материал со старой ревизией (`pin.SHA != current.SHA`) и несколько крупных материалов с кэшированными `overview_l1` и `abstract_l0`
- **WHEN** вызывается `POST /api/v1/context/pack` с `tier="auto"`
- **THEN** закрепленный материал сохраняет точный текст своей ревизии без подмены live-L0/L1, остальные материалы при нехватке бюджета деградируют в `l1` или `l0` с заполненным `body_text` и `tier`, а `total_bytes <= max_bytes`.

#### Scenario: Гибридный RRF, детерминированный byDir и post-filtering отозванных URI
- **GIVEN** OpenViking возвращает `.abstract.md` директории, `revoked` URI и релевантный `confirmed` URI со score выше `score_threshold`
- **WHEN** выполняется `contextpack.Assemble` и `GET /api/v1/search?mode=hybrid`
- **THEN** `revoked` URI и его `abstract` отбрасываются post-filter'ом, директория разрешается детерминированно в одном и том же порядке, а FTS и semantic хиты объединяются по RRF; при таймауте OpenViking ответ возвращается через FTS за `<= 2s` с `semantic_used=false`.
