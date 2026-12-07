# Tasks: ov-tiered-context-and-relations

- [x] 1. Добавить миграцию Goose Up/Down и обновить `internal/store/` (`materials.sql`, `interface.go`, `postgres.go`, `memory.go`) для колонок `abstract_l0`, `overview_l1`, `tier_synced_at` с детерминированным fallback-экстрактором и чтением `abstract_l0` для `/specs` без N+1.
- [x] 2. Обновить `internal/contextpack/pack.go`: прогрессивная деградация `L2 -> L1 -> L0` (`tier=auto|l0|l1|l2`), защита старых `pin.SHA`, детерминированный `byDir`, параллельный RRF (FTS + OpenViking `Find` с `TargetURI`/`ScoreThreshold`), 1-hop `Relations` и строгий post-filtering по активным материалам Postgres.
- [x] 3. Подключить гибридный поиск и новые опциональные поля (Huma v2, обратная совместимость) в `internal/api/server.go` (`POST /api/v1/context/pack`, `GET /api/v1/search`) и `internal/mcp/server.go` (`sdd_get_context_pack`, `sdd_search_context`).
- [x] 4. Обновить `cmd/ctx/` (`pack`, `search`, `brief`): добавить флаги `--tier`, `--mode`, `--target-uri`, `--min-score`, `--no-relations` и вывод L0-аннотации в компактном режиме.
- [x] 5. Обновить Web UI (`internal/api/inbox_page.go`, `templates/specs.html`, `templates/spec_detail.html`, `templates/thread.html`): убрать N+1 на `/specs`, добавить `<details>` L0/L1 обзор и связанные решения на `/s/{slug}` и «Контекст задачи (L0/L1)» на `/t/{id}`.
- [x] 6. Добавить автотесты в `internal/contextpack/pack_test.go`, `internal/api/editorial_ui_test.go`, `internal/mcp/` и `cmd/ctx/`, затем выполнить `ctx agent check`.
