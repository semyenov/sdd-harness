# Proposal: C4 в SDD -- связка OpenSpec <-> C2/C3, автоматический C3 write-scope и C1 в contextpack

## Why

Сейчас модель C4 в `openspec/architecture.yaml` и ее потребители (`internal/harness`, `internal/contextpack`) имеют три функциональных разрыва:

1. В `C3Component` (`internal/openspec/architecture.go`) отсутствуют опциональные поля `container_id` (привязка C3-компонента к C2-контейнеру) и `specs` (список slug спецификаций OpenSpec, относящихся к компоненту), а `validStacks` не поддерживает стек `rust` (и `detectRepoStack` не распознает `Cargo.toml`). Из-за этого невозможно трассировать связь `OpenSpec <-> C2/C3` и описывать Rust-репозитории.
2. В `internal/harness/c3_write_scope.go` и `internal/harness/policy.go` проверка `AllowedWritePaths` уже реализована, но отсутствует автоматическое разрешение `AllowedWritePaths` из `C3Component.Packages` (включая Go-шаблоны вида `internal/foo/...` и сопоставление по `PinnedSpecPath` / `C3Component.Specs` или явному списку компонентов).
3. В `internal/contextpack/pack.go` функция `buildC4L1ArchitectureOverview` выводит `C2 Containers` и `C3 Components`, но пропускает контекст уровня `C1` (`c1.system`, `c1.external_actors`, `c1.external_systems`) и краткие описания (`description`) у контейнеров и компонентов, лишая агента системного контекста при сборке ContextPack.

## What Changes

- **Схема `openspec/architecture.yaml` (`internal/openspec/architecture.go`)**:
  - Добавить в `C3Component` опциональные поля `ContainerID string` (`yaml:"container_id,omitempty" json:"container_id,omitempty"`) и `Specs []string` (`yaml:"specs,omitempty" json:"specs,omitempty"`).
  - Добавить валидацию: если `ContainerID` задан и в манифесте объявлены `Containers`, `ContainerID` должен ссылаться на существующий `C2Container.ID`; `Specs` нормализуются (trim, дедупликация, сортировка при канонизации SHA-256).
  - Добавить `"rust": true` в `validStacks` и поддержку `Cargo.toml` в `detectRepoStack`.
- **Автоматический C3 write-scope (`internal/harness/c3_write_scope.go`, `internal/harness/policy.go`)**:
  - Добавить поддержку суффикса `/...` (и одиночного `...`) в `normalizeScopePath` / `matchesScopePrefix`, чтобы паттерны из `C3Component.Packages` (например, `internal/harness/...`) корректно разрешали запись в пакет и его поддиректории.
  - Добавить функцию резолва `ResolveC3WriteScope(worktreeRoot string, pinnedSpecPath string, explicitComponents []string) ([]string, error)` (и вспомогательную `ResolveC3WriteScopeFromManifest`), которая извлекает `AllowedWritePaths` из `C3Component.Packages` по совпадению `Specs` с `pinnedSpecPath` (или по явным ID компонентов) и используется при оценке `ToolCheckInput` в `PolicyEngine.Evaluate`, если `AllowedWritePaths` не задан явно.
- **Контекст C1 и описания в ContextPack (`internal/contextpack/pack.go`)**:
  - Расширить внутренние DTO (`archManifestL1DTO`, `archC1L1DTO`, `archContainerL1DTO`, `archComponentL1DTO`) полями `C1` (`system`, `external_actors`, `external_systems`) и `Description`.
  - В `buildC4L1ArchitectureOverview` детерминированно выводить блок `C1 Context` (если заполнено хотя бы одно поле C1), а также `description` для C2-контейнеров и C3-компонентов (при наличии).

## Scope & Owned Paths

Изолированная зона изменения (без пересечения с другими C4-задачами):
- `internal/openspec/architecture.go` (и unit-тесты `internal/openspec/*_test.go`)
- `internal/harness/c3_write_scope.go`, `internal/harness/policy.go` (и unit-тесты `internal/harness/*_test.go`)
- `internal/contextpack/pack.go` (и unit-тесты `internal/contextpack/*_test.go`)

## Impact

- Обратная совместимость: все новые поля в `openspec/architecture.yaml` опциональны; существующие манифесты без `container_id`, `specs` и `c1` продолжают валидироваться без ошибок.
- Безопасность: автоматический C3 write-scope не ослабляет `FreezeContracts`, `checkProtectedPathWrite` и границы worktree; при отсутствии `openspec/architecture.yaml` или отсутствии совпавших компонентов сохраняется режим обратной совместимости (пустой `AllowedWritePaths`).
- Стек: чистый Go (`go 1.26+`), без новых зависимостей и без изменений схемы БД.
