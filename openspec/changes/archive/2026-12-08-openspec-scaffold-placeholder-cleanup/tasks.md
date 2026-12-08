# Tasks: openspec-scaffold-placeholder-cleanup

- [x] 1. Добавить `IsScaffoldSpecPlaceholder` и двухпроходную фильтрацию заглушек в `ArchiveChange` в `internal/openspec/openspec.go`.
- [ ] 2. Очистить 21 чисто-шаблонную заглушку в `openspec/specs/` и убрать шаблонный блок из 2 смешанных файлов (`harnessd-merge-audit-and-spec-ergonomics/spec.md` и `ov-sdk-transport-and-resilience/spec.md`).
- [x] 3. Добавить юнит-тесты в `internal/openspec/openspec_test.go` и прогнать `go test -race ./internal/openspec/...` и `go vet ./...`.
