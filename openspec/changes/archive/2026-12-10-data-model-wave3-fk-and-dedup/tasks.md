# Tasks: Data Model Wave 3 -- Remove Cyclic FKs and pinned_uris_json

- [x] Add OpenSpec artifacts in `openspec/changes/data-model-wave3-fk-and-dedup/`
- [x] Add Goose migration `internal/store/migrations/20261210040000_data_model_wave3_fk_and_dedup.sql`
- [x] Update `internal/store/schema/schema.sql`, `internal/store/queries/*.sql`, and `internal/store/dbgen/*.go`
- [x] Update `internal/store/` (`tasks_sessions_postgres.go`, `task_mail_postgres.go`, `task_subscriptions_postgres.go`, `sqlc_adoption_test.go`)
- [x] Add PostgreSQL 17 integration test `TestPGStoreDataModelWave3`
- [x] Run `go test -race ./internal/store/... ./internal/api/...`, `ctx agent spec validate`, `ctx agent arch check --dir .`, and PostgreSQL 17 tests on a disposable container
- [x] Commit to `main`, rebuild `ctx-serve` in Docker, and verify `GET http://127.0.0.1:8799/health`
