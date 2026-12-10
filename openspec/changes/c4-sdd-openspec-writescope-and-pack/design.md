# Design: C4 в SDD -- связка OpenSpec <-> C2/C3, автоматический C3 write-scope и C1 в contextpack

## 1. Модель `ArchitectureManifest` (`internal/openspec/architecture.go`)

### Расширение `C3Component`

```go
type C3Component struct {
	ID             string   `yaml:"id" json:"id"`
	ContainerID    string   `yaml:"container_id,omitempty" json:"container_id,omitempty"`
	Description    string   `yaml:"description,omitempty" json:"description,omitempty"`
	Packages       []string `yaml:"packages" json:"packages"`
	Specs          []string `yaml:"specs,omitempty" json:"specs,omitempty"`
	AllowedImports []string `yaml:"allowed_imports,omitempty" json:"allowed_imports,omitempty"`
	StdlibOnly     bool     `yaml:"stdlib_only,omitempty" json:"stdlib_only,omitempty"`
}
```

### Нормализация и валидация

1. `validStacks`: добавить `"rust": true`.
2. `detectRepoStack`: добавить ветку `case exists("Cargo.toml"): return "rust"` (до `default: return "docs"`).
3. `normalizeManifest`:
   - Для каждого `C3Component`:
     - `ContainerID = strings.TrimSpace(c3.ContainerID)`
     - `Specs`: trim каждого элемента, удаление пустых строк и дубликатов (с сохранением детерминированного порядка -- сортировка `sort.Strings`).
4. `ValidateArchitecture`:
   - Если `c3.ContainerID != ""` и `len(m.Containers) > 0`, проверить `seenContainers[c3.ContainerID]`. Если контейнер с таким ID не найден, вернуть ошибку `component %q references unknown container_id %q`.
   - Если `c3.ContainerID != ""` и `len(m.Containers) == 0`, вернуть ошибку `component %q references unknown container_id %q` (нельзя ссылаться на несуществующий контейнер).
   - Для `c3.Specs`: каждый элемент после `TrimSpace` не должен содержать пробелов или `..` (допустимы slug-идентификаторы спецификаций, например `c3-write-scope` или `auth`).
5. `CanonicalArchitectureSHA256`:
   - Глубокое копирование `Specs` в `cp.Components` и сортировка гарантируют детерминированный SHA-256 при изменении порядка `specs`.

## 2. Автоматический C3 write-scope (`internal/harness/c3_write_scope.go`, `internal/harness/policy.go`)

### Поддержка шаблонов `/...`

В `openspec/architecture.yaml` пакеты C3 часто записываются в стиле Go-шаблонов: `internal/harness/...`, `./internal/harness/...`, `cmd/ctx/...` или `...`.

В `normalizeScopePath(p string) string`:
- После `TrimSpace`, `filepath.ToSlash`, удаления ведущего `./` и `/`:
  - Если путь равен `"..."` или `"./..."` -- вернуть `"."` (означает корень worktree).
  - Если путь оканчивается на `"/..."` -- отрезать суффикс `"/..."` перед `path.Clean` и финальной очисткой.
- В результате `internal/harness/...` нормализуется в `internal/harness`, а `matchesScopePrefix` уже корректно сопоставляет `internal/harness/foo.go` и `internal/harness/sub/bar.go`, не пропуская `internal/harness2/bar.go`.

### Резолв `AllowedWritePaths` из `openspec/architecture.yaml`

Добавляем чистую функцию в `internal/harness/c3_write_scope.go`:

```go
// ResolveC3WriteScopeFromManifest вычисляет список разрешенных путей записи из C3Component.Packages.
// Выбор компонентов идет по явно указанным ID (explicitComponents) и/или по совпадению
// slug из pinnedSpecPath с C3Component.Specs.
func ResolveC3WriteScopeFromManifest(m *openspec.ArchitectureManifest, pinnedSpecPath string, explicitComponents []string) []string
```

Алгоритм извлечения slug из `pinnedSpecPath`:
- Нормализовать `pinnedSpecPath` через `filepath.ToSlash` и `strings.TrimPrefix(..., "./")`.
- Поддержать оба канонических формата:
  - `openspec/specs/<slug>/spec.md` -> `<slug>`
  - `openspec/changes/<change>/specs/<slug>/spec.md` -> `<slug>`
  - Или прямой slug, если передана строка без `/` (например `c3-write-scope`).
- Сопоставить извлеченный slug с `c3.Specs` (сравнение без учета регистра после `TrimSpace`).
- Также включить компоненты, чей `c3.ID` входит в `explicitComponents`.
- Собрать все `c3.Packages` совпавших компонентов, нормализовать через `normalizeScopePath`, дедуплицировать и отсортировать.

Обвязка с файловой системой:
```go
// ResolveC3WriteScope загружает openspec/architecture.yaml из worktreeRoot и вычисляет AllowedWritePaths.
// Если файл отсутствует, возвращает nil, nil (режим обратной совместимости).
func ResolveC3WriteScope(worktreeRoot, pinnedSpecPath string, explicitComponents []string) ([]string, error)
```

### Интеграция в `PolicyEngine.Evaluate` (`internal/harness/policy.go`)

- В `ToolCheckInput` при `isWrite` в фазе `implement`:
  - Если `len(in.AllowedWritePaths) > 0`, используется явно переданный список (приоритет явной конфигурации).
  - Если `len(in.AllowedWritePaths) == 0`, `in.WorktreeRoot != ""` и `in.PinnedSpecPath != ""`, `PolicyEngine.Evaluate` вызывает `ResolveC3WriteScope(in.WorktreeRoot, in.PinnedSpecPath, nil)`.
  - Если резолв вернул непустой список путей, он передается в `checkC3WriteScope(relPath, resolvedPaths, in.FreezeContracts)`.
  - При ошибке парсинга `openspec/architecture.yaml` или отсутствии файла: отсутствие файла (`os.IsNotExist`) трактуется как пустой список (обратная совместимость); явная ошибка чтения/парсинга не должна ломать чтение или не-write инструменты.
  - Запись в `openspec/changes/...` и `docs/...` при необходимости в фазе `implement` не обходит `FreezeContracts` и `checkProtectedPathWrite`.

## 3. Контекст C1 и описания в ContextPack (`internal/contextpack/pack.go`)

### Расширение DTO

В `internal/contextpack/pack.go`:
```go
type archC1L1DTO struct {
	System          string   `json:"system"`
	ExternalActors  []string `json:"external_actors"`
	ExternalSystems []string `json:"external_systems"`
}
```
- В `archManifestL1DTO` добавить `C1 archC1L1DTO` (`json:"c1"`).
- В `archContainerL1DTO` добавить `Description string` (`json:"description"`).
- В `archComponentL1DTO` добавить `Description string` (`json:"description"`).

### Форматирование в `buildC4L1ArchitectureOverview`

Для каждого целевого репозитория (когда `hasManifest == true`), сразу после строки `Repo: <id> (<kind>/<stack>)`:

1. Если заполнено хотя бы одно из полей `manifest.C1.System`, `manifest.C1.ExternalActors`, `manifest.C1.ExternalSystems`:
   - Вывести строку `C1 Context:` с компактными частями:
     - `system=<System>` (если не пусто)
     - `actors=[a1, a2]` (через `sortedUniqueArchStrings`, если не пусто)
     - `external_systems=[s1, s2]` (через `sortedUniqueArchStrings`, если не пусто)
   - Пример: `C1 Context: system=SDD Harness actors=[Developer, Team Lead] external_systems=[Confluence, GitHub]`
2. Для каждого `C2Container`:
   - Если `strings.TrimSpace(c2.Description) != ""`, добавить ` -- <description>` в конце строки контейнера (или перед `exposes=` / `depends_on=`, единообразно и компактно).
3. Для каждого `C3Component`:
   - Если `strings.TrimSpace(c3.Description) != ""`, добавить ` -- <description>` в конце строки компонента.

Весь вывод остается детерминированным (отсортированным) и компактным, чтобы не раздувать бюджет токенов `ContextPack`.

## 4. Тестирование и верификация

- Unit-тесты в `internal/openspec/architecture_test.go`:
  - Валидация `C3Component.ContainerID` (валидный ID, несуществующий ID, пустой `Containers`).
  - Нормализация и канонический SHA-256 с `C3Component.Specs`.
  - Поддержка `stack: rust` и `detectRepoStack` с `Cargo.toml`.
- Unit-тесты в `internal/harness/c3_write_scope_test.go`:
  - Паттерны с `/...` (`internal/harness/...`, `./internal/harness/...`, `...`).
  - `ResolveC3WriteScopeFromManifest` и `ResolveC3WriteScope` по `PinnedSpecPath` (`openspec/specs/<slug>/spec.md`, `openspec/changes/<chg>/specs/<slug>/spec.md`) и `explicitComponents`.
  - Интеграция с `PolicyEngine.Evaluate` в фазе `implement`: автоматическое заполнение `AllowedWritePaths` из `openspec/architecture.yaml`, приоритет явного `AllowedWritePaths`, обратная совместимость без манифеста.
- Unit-тесты в `internal/contextpack/pack_test.go`:
  - Вывод `C1 Context` (system, external_actors, external_systems) в `ArchitectureOverview`.
  - Вывод `description` для C2-контейнеров и C3-компонентов.
  - Отсутствие пустой секции `C1 Context`, когда `c1` не заполнен.
