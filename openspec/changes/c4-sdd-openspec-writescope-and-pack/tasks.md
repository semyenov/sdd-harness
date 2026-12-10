# Tasks: C4 в SDD -- связка OpenSpec <-> C2/C3, автоматический C3 write-scope и C1 в contextpack

## 1. Расширение модели архитектуры (`internal/openspec/architecture.go`)

- [ ] 1.1 Добавить `"rust": true` в `validStacks` и детекцию `Cargo.toml` в `detectRepoStack`.
- [ ] 1.2 Добавить опциональные поля `ContainerID` и `Specs` в `C3Component`.
- [ ] 1.3 Обновить `normalizeManifest`, `ValidateArchitecture` (проверка ссылки `ContainerID` на существующий `C2Container.ID` и валидация `Specs`) и `CanonicalArchitectureSHA256`.
- [ ] 1.4 Добавить unit-тесты в `internal/openspec/architecture_test.go` на `ContainerID`, `Specs`, `rust` и обратную совместимость.

## 2. Автоматический C3 write-scope (`internal/harness/c3_write_scope.go`, `internal/harness/policy.go`)

- [ ] 2.1 Поддержать суффикс `/...` и `...` в `normalizeScopePath` в `internal/harness/c3_write_scope.go`.
- [ ] 2.2 Реализовать `ResolveC3WriteScopeFromManifest` и `ResolveC3WriteScope` для извлечения `AllowedWritePaths` из `C3Component.Packages` по `PinnedSpecPath` и/или `explicitComponents`.
- [ ] 2.3 Подключить автоматический резолв `AllowedWritePaths` в `PolicyEngine.Evaluate` (`internal/harness/policy.go`) в фазе `implement`, когда `AllowedWritePaths` не задан явно.
- [ ] 2.4 Добавить unit-тесты в `internal/harness/c3_write_scope_test.go`, покрывающие `/...`, резолв из манифеста, приоритет явного `AllowedWritePaths`, `FreezeContracts` и обратную совместимость.

## 3. Контекст C1 и описания в ContextPack (`internal/contextpack/pack.go`)

- [ ] 3.1 Расширить DTO (`archManifestL1DTO`, `archC1L1DTO`, `archContainerL1DTO`, `archComponentL1DTO`) полями `C1` и `Description`.
- [ ] 3.2 Обновить `buildC4L1ArchitectureOverview` для детерминированного вывода `C1 Context` и описаний C2/C3.
- [ ] 3.3 Добавить unit-тесты в `internal/contextpack/pack_test.go` на вывод C1 и описаний C2/C3.

## 4. Верификация

- [ ] 4.1 Выполнить `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
