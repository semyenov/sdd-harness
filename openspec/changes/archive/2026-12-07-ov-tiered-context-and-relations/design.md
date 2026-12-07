# Design: ov-tiered-context-and-relations

## Architecture

1. **Слой хранения L0/L1 (`internal/store/`)**:
   - Миграция Goose Up/Down добавляет `abstract_l0 TEXT`, `overview_l1 TEXT`, `tier_synced_at TIMESTAMPTZ` в `material_versions`.
   - При `UpsertMaterial` сразу заполняются детерминированные `abstract_l0` (заголовок + первый абзац) и `overview_l1` (TOC + ведущие секции), если не переданы явно; в фоновых воркерах River (`sync_worker.go`) после `WaitProcessed` они обновляются из `TieredReader.Abstract` / `Overview`.
   - В `ListSpecs` / `handleGetSpecsHTML` чтение `abstract_l0` выполняется в одном SQL-запросе без N+1 `GetMaterial`.
2. **Прогрессивный `contextpack.Assemble` (`internal/contextpack/pack.go`)**:
   - В режиме `tier=auto`: `L2` (если влезает в бюджет и не превышает 40% для не-pinned) -> `L1` (`overview_l1` из PG -> best-effort `TieredReader.Overview` <= 400ms -> fallback) -> `L0` (`abstract_l0` из PG -> `TieredReader.Abstract` -> fallback); `truncateUTF8` только как крайний fallback (включая старые закрепленные ревизии `pin.SHA != m.BlobSHA256`).
   - Отсортированный индекс `byDir` (`openspec/specs/` выше -> `UpdatedAt DESC` -> `VikingURI ASC`) заменяет случайную итерацию по `map` `byURI`.
   - Параллельный запуск Postgres FTS и `Searcher.Find` (с `TargetURI` по зонам и `ScoreThreshold=0.35`), слияние по RRF (`w_fts/(60+rank_fts) + w_sem/(60+rank_sem) + exact_boost`), 1-hop расширение `Relations` (2–3 слота в L1/L0) с обязательным post-filtering по активным материалам Postgres.
3. **API, MCP, CLI и Web UI**:
   - `POST /api/v1/context/pack` и `GET /api/v1/search` (Huma v2) + MCP `sdd_get_context_pack`/`sdd_search_context` получают опциональные параметры `tier`/`mode`/`target_uris`/`score_threshold`/`include_relations` и `omitempty` поля ответа.
   - `cmd/ctx`: флаги `--tier`, `--mode`, `--target-uri`, `--min-score`, `--no-relations` и вывод L0-аннотации в компактном режиме `pack` и `search`.
   - Web UI (`internal/api/inbox_page.go`, `templates/specs.html`, `templates/spec_detail.html`, `templates/thread.html`): карточки `/specs` из `abstract_l0`, `<details>` блок L0/L1 и связанных решений на `/s/{slug}` и `<details>` «Контекст задачи (L0/L1)» на `/t/{id}`.

## Code Map

- `internal/store/migrations/` + `internal/store/queries/materials.sql` + `internal/store/{interface,postgres,memory}.go` -- колонки `abstract_l0`, `overview_l1`, `tier_synced_at` и детерминированный экстрактор.
- `internal/contextpack/pack.go` + `internal/contextpack/pack_test.go` -- `tier=auto|l0|l1|l2`, `byDir`, RRF, `TargetURI`, `ScoreThreshold`, `Relations`, post-filtering.
- `internal/api/server.go`, `internal/mcp/server.go` -- гибридный `/api/v1/search`, `sdd_search_context` и новые опциональные поля Huma v2.
- `cmd/ctx/{main,agent_cmd,human_cmd}.go` -- флаги и компактный вывод L0/tier в `pack` и `search`.
- `internal/api/inbox_page.go`, `internal/api/templates/{specs,spec_detail,thread}.html`, `internal/api/editorial_ui_test.go` -- L0/L1 в Web UI без N+1.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->

## Verification Strategy

- `go test -race ./internal/contextpack/... ./internal/mcp/... ./internal/api/... ./cmd/ctx/...` -- тесты деградации L2->L1->L0, `byDir`, RRF, `Relations`, отсутствия утечки `revoked`/`private`, деградации <= 2s, CLI-флагов и SSR Web UI.
- Интеграционный тест PostgreSQL (миграция Up/Down + паритет сторов) и `ctx agent check --dir <wt>`.
