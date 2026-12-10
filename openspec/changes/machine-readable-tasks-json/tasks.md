# Tasks: Machine-Readable `tasks.json` Registry and Append-Only `progress.jsonl`

- [x] Create OpenSpec change `openspec/changes/machine-readable-tasks-json/` with proposal, design, tasks, and delta spec.
- [x] Implement `TaskRegistry`, `ScenarioTask`, `ProgressEntry`, `GenerateTaskRegistryFromSpecs`, and `RecordScenarioVerification` in `internal/openspec/tasks_registry.go`.
- [x] Add unit tests in `internal/openspec/tasks_registry_test.go` covering deterministic generation, atomic updates, append-only `progress.jsonl`, and error cases.
- [x] Run `go test -race ./internal/openspec/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`.
