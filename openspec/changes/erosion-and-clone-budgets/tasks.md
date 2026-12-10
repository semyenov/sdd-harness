# Tasks: Erosion and Clone Fitness Budgets

- [x] Create OpenSpec change `openspec/changes/erosion-and-clone-budgets/` (`proposal.md`, `design.md`, `tasks.md`, `specs/erosion-budgets/spec.md`)
- [x] Implement `CheckErosionBudgets` and supporting types in `internal/openspec/erosion_fitness.go`
- [x] Add unit tests covering all scenarios in `internal/openspec/erosion_fitness_test.go`
- [x] Verify with `go test -race ./internal/openspec/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`
