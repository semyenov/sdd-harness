# Tasks: Согласование слияния SDD-101 Wave 2 с main (C1-C4 и task_spec_links)

Все тесты MUST быть герметичными (`t.TempDir()`, `CTX_HOME`/`HOME`, `store.NewMemoryStore()`) и не обращаться к хостовому `~/.ctx` или рабочим `.worktrees/`.

## Вертикальные срезы

### Срез 1: Синхронизация с `main` и разрешение конфликтов в 5 файлах
- [x] Выполнить `ctx agent merge-sync --dir .` для вливания актуального `main` в ветку worktree.
- [x] Разрешить конфликт в `internal/api/architecture_page.go`, сохранив C1-C4 навигацию из `main` и `handleGetArchitectureHTML` с `resolvedRouteScope` для `/<project>/architecture` и `/<project>/<repo>/architecture`.
- [x] Разрешить конфликт в `internal/api/specs_page.go`, объединив загрузку C2/C3/consumers/ADR/`task_spec_links` из `main` с неизменяемым просмотром ревизий, `302 Found`, ACL-фильтрованной дизамбигуацией и изоляцией от `ctx_repo` из Волны 2 (без дублирования маршрутов в роутере).
- [x] Разрешить конфликт в `internal/api/views/spec_detail.templ`, объединив поля и блоки C2/C3/consumers/ADR из `main` с `data-spec-repo-badge`, `data-spec-revision-badge`, `data-spec-revision-banner`, `data-spec-latest-link` и списком ревизий из Волны 2; перегенерировать `internal/api/views/spec_detail_templ.go` через `templ generate -path internal/api/views`.
- [x] Разрешить конфликт в `internal/api/canonical_urls_test.go`, сохранив все тесты из `main` и совместимость с `TestSDD101Wave2_*`.

### Срез 2: Полная верификация после согласования
- [x] Прогнать `go test -race ./internal/api/... ./internal/service/... ./internal/contracts/...` и убедиться в прохождении всех тестов (`TestSDD101Wave2_*`, `TestCanonical*`, `TestSpecDetailShowsOwnerC2C3AndConsumers`, `TestLegacyShortRoutesReturn404`, `TestUIErrorPages_*`).
- [x] Прогнать `go vet ./internal/api/... ./internal/service/... ./internal/contracts/...` и `golangci-lint run ./internal/api/... ./internal/service/... ./internal/contracts/...`.
- [x] Прогнать `ctx agent arch check --dir .` (0 нарушений C3, без изменений `openspec/architecture.yaml`) и `ctx agent spec validate --dir . --change sdd-101-wave2-merge-reconcile`.

## Scenario -> Test Mapping

| Capability | Scenario | Automated Test(s) | Package |
|------------|----------|-------------------|---------|
| `web-ui-and-design-system` | Карточка спецификации и исторической ревизии одновременно отображает контекст ревизии SDD-101 и связи C2/C3/consumers/ADR | `TestSDD101Wave2_SpecRevisionImmutableViewer`, `TestSpecDetailShowsOwnerC2C3AndConsumers`, `TestCanonicalSpecRevisionRoute` | `internal/api` |
| `web-ui-and-design-system` | Иерархическая страница архитектуры сохраняет C1-C4 навигацию и изоляцию от ctx_repo | `TestSDD101Wave2_ProjectsDirectoryAndProjectRoutes`, `TestArchitecturePage*` | `internal/api` |
| `web-ui-and-design-system` | Согласованный роутер сохраняет 302-редиректы, ACL-дизамбигуацию и отсутствие existence oracle без дубликатов маршрутов | `TestSDD101Wave2_LegacyFlatRoutes302AndQueryPreservation`, `TestSDD101Wave2_NoExistenceOracleACLAndRevoked`, `TestLegacyAmbiguousSpecSlugShowsAccessiblePickerOnly`, `TestSpecNotFoundAndInaccessibleDoNotLeakMetadata`, `TestLegacyShortRoutesReturn404` | `internal/api` |
