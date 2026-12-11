# Tasks: wave2-merge-reconcile

- [ ] Rename `internal/store/migrations/20261211120000_task_spec_links_and_admission_task_id.sql` to `internal/store/migrations/20261211130000_task_spec_links_and_admission_task_id.sql`.
- [ ] Run `ctx agent merge-sync --dir .` and resolve conflicts in `internal/store/interface.go`, `internal/api/tasks.go`, and `internal/store/schema/schema.sql`, preserving all `sdd-101-unified-urls-wave1`, Wave 1, Wave 2, and Wave 3 changes.
- [ ] Regenerate `api/openapi.json` and `internal/hubclient/client_gen.go` via `make gen-hubclient`.
- [ ] Run `go vet`, `go test -race` (`contracts`, `service`, `store`, `api`, `hubclient`), disposable PostgreSQL 17 tests (`TestTaskSpecLinksAndAdmissionsPostgres|TestSchemaSQLMatchesMigrationsCatalog|TestSDD101`), `ctx agent spec validate --dir .`, and `ctx agent arch check --dir .`, then finish the merge commit on the feature branch.
