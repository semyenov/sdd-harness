# Tasks: trajectory-diagnostics

- [x] Author OpenSpec proposal, design, tasks, and capability spec in `openspec/changes/trajectory-diagnostics/`.
- [x] Implement `TrajectoryEvent`, `AntiPatternFinding`, `TrajectoryDiagnosis`, and `DiagnoseTrajectory` in `internal/contracts/trajectory_diagnose.go`.
- [x] Add unit tests covering every scenario in `internal/contracts/trajectory_diagnose_test.go`.
- [x] Verify with `go test -race ./internal/contracts/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`.
