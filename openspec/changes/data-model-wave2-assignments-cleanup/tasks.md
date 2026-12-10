# Tasks: Data Model Wave 2

- [x] Create OpenSpec change `data-model-wave2-assignments-cleanup`
- [x] Add Goose migration `20261210030000_data_model_wave2_project_key_and_assignments.sql`
- [x] Update `internal/store/schema/schema.sql`
- [x] Switch `project_task.go` and `tasks_sessions_postgres.go` to `tasks.project_key`
- [x] Sync `task_assignments` and `task_subscriptions` in `PGStore.WriteWorkflow`
- [x] Switch `MyProjectAssignments`, `ListTaskMessages`, and `ListActionPages` off `jsonb_each`
- [x] Add PostgreSQL 17 integration test `TestPGStoreDataModelWave2`
- [x] Run `go test -race ./internal/store/... ./internal/api/...`, `ctx agent spec validate`, `ctx agent arch check --dir .`, and PG17 container tests
