# Tasks: Service Layer and River Periodic Workers

- [x] 1. Create OpenSpec change artifacts in `openspec/changes/service-layer-and-river-periodic/`
- [x] 2. Register `service` C3 component in `openspec/architecture.yaml` and allow imports from `api` and `mcp`
- [x] 3. Implement `internal/service/proposal_service.go` and unit tests in `internal/service/proposal_service_test.go`
- [x] 4. Implement `WatchdogPeriodicWorker` and `BackupPeriodicWorker` in `internal/jobs/periodic_workers.go` and unit tests in `internal/jobs/periodic_workers_test.go`
- [x] 5. Verify with `go vet`, `go test -race`, and `ctx agent arch check --dir .`
