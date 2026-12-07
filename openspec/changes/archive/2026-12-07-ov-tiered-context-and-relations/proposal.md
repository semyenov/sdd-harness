# Proposal: Прогрессивный контекст L0/L1/L2, гибридный RRF, граф Relations и отображение L0/L1

## Why

В `contextpack.Assemble` сейчас всегда загружается полный `BodyText` (L2) и при нехватке байт грубо режется `truncateUTF8`, совпадение директорий `.abstract.md`/`.overview.md` итерирует `map` `byURI` в случайном порядке, жадный FTS-first вытесняет семантические хиты, а `GET /api/v1/search` и MCP `sdd_search_context` не используют семантику. В Web UI `/specs` делает N+1 `GetMaterial`, а на `/s/{slug}` и `/t/{id}` не отображаются уровни L0/L1 и связанные решения.

## What Changes

- **Кэш L0/L1 в PostgreSQL (`material_versions`):** добавить nullable-колонки `abstract_l0 TEXT`, `overview_l1 TEXT`, `tier_synced_at TIMESTAMPTZ` (обратимая миграция Goose + паритет `MemoryStore`), мгновенный детерминированный fallback при ингесте/утверждении и фоновое обновление из OpenViking `Abstract`/`Overview` после `WaitProcessed`.
- **Прогрессивная деградация `L2 -> L1 -> L0` в `contextpack.Assemble`:** добавить опциональные поля `tier` (`auto|l0|l1|l2`), `target_uris`, `score_threshold`, `include_relations` в `contextpack.Request` и `tier`/`abstract`/`overview`/`truncated`/`relations` (`omitempty`) в `MaterialItem` (сохраняя `body_text` для обратной совместимости); запретить подмену live-L0/L1 для закрепленных старых ревизий (`pin.SHA != m.BlobSHA256`).
- **Детерминированный `byDir` + RRF + `TargetURI` + `ScoreThreshold` + `Relations`:** заменить итерацию по `map` `byURI` на отсортированный индекс `byDir`; запускать Postgres FTS и OpenViking `Find` (с `TargetURI` по зонам и порогом `0.35`) параллельно со слиянием по Reciprocal Rank Fusion (RRF); добавить 1-hop расширение `Relations` (`spec <-> decision <-> task <-> source`, 2–3 слота в L1/L0); подключить гибридный поиск к `GET /api/v1/search` и MCP `sdd_search_context`.
- **CLI и Web UI:** добавить флаги `--tier`, `--target-uri`, `--min-score`, `--no-relations` в `ctx agent pack` и `--mode`, `--target-uri`, `--min-score` в `ctx agent search` с выводом L0-аннотации; в Web UI убрать N+1 на `/specs` (чтение `abstract_l0` одним SQL) и добавить `<details>`-блоки L0/L1 обзора и связанных решений на `/s/{slug}` и `/t/{id}`.

## Boundaries & Constraints

- **Always:**
  - Проводить обязательный post-filtering всех хитов и L0/L1 из OpenViking по активным материалам Postgres (`exposure='active' AND zone IN ('confirmed','team')`).
  - Сохранять обратную совместимость Huma v2 / OpenAPI 3.1 (`body_text` всегда заполнен, все новые поля `omitempty` / опциональные).
  - Сохранять деградацию `contextpack.Assemble` <= 2s при недоступном OpenViking (`semantic_used=false`, fallback на Postgres FTS + детерминированный L0/L1).
  - Сохранять чистый Go SSR (`html/template`) в Web UI без Node.js/SPA.
- **Ask First:**
  - Изменение весов RRF или дефолтного `max_bytes` / лимита `SessionStart InjectContext <= 1800` байт.
- **Never:**
  - Не отдавать сырой `h.Abstract` из OpenViking для URI, отсутствующего в активных материалах Postgres.
  - Не подменять текст закрепленной ревизии (`pin.SHA != m.BlobSHA256`) live-обзором из OpenViking.

## Non-Goals

- Миграция транспорта на `sdk/go` (Волна 1: `ov-sdk-transport-and-resilience`).
- Удаление `revoked`-ресурсов из OpenViking (Волна 2: `ov-revocation-cleanup-and-reconcile`).
- Изоляция `agent-host` и серверная подстановка пользовательских ролей OpenViking (Волна 4: `ov-acl-and-proxy-hardening`).
