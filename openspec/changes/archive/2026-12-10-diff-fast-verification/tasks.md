# Tasks: Differential Fast Verification

- [x] 1. Создать OpenSpec-изменение `openspec/changes/diff-fast-verification/` (`proposal.md`, `design.md`, `tasks.md`, `specs/diff-check/spec.md`).
- [x] 2. Реализовать `ResolveChangedGoPackages(changedFiles []string) []string` в `internal/openspec/diff_packages.go`.
- [x] 3. Добавить unit-тесты в `internal/openspec/diff_packages_test.go`, покрывающие все сценарии спецификации.
- [x] 4. Проверить `go test -race ./internal/openspec/...`, `go run ./cmd/ctx agent spec validate` и `go run ./cmd/ctx agent arch check --dir .`.
