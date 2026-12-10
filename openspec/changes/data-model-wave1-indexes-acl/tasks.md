# Tasks: Data Model Wave 1

- [x] Author OpenSpec proposal, design, tasks, and delta spec in `openspec/changes/data-model-wave1-indexes-acl/`.
- [x] Add Goose migration `internal/store/migrations/20261210020000_data_model_wave1_indexes_and_acl.sql`.
- [x] Update `internal/store/schema/schema.sql` and regenerate `sqlc` if needed.
- [x] Update `PGStore.CreateTask`, `PGStore.UpdateTask`, and `PGStore.CreateActionPage` to auto-subscribe participants in `task_subscriptions`.
- [x] Update `PGStore.ListTaskMessages` and `PGStore.ListActionPages` to use `search_vec @@ plainto_tsquery('simple', $q)` with substring fallback and `task_subscriptions` ACL checks.
- [x] Add automated tests covering the new indexes, FTS search, and `task_subscriptions` ACL behavior.
- [x] Run `make check`, `ctx agent arch check --dir .`, and PostgreSQL 17 tests (`make test-postgres`).
