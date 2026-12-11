# Tasks: Fix Project Scope Filtering on /specs

- [ ] 1. Update `internal/api/specs_page.go` to parse `project:<ns>` via `parseActiveScope` and filter `allSpecs` by project repositories.
- [ ] 2. Add a unit test verifying project-scoped `/specs` filtering.
- [ ] 3. Run `go vet ./...`, `go test -race ./internal/api -run TestSpecsProjectScope`, `ctx agent spec validate`, and `ctx agent arch check --dir .`.
