# C4 SDD OpenSpec, Write-Scope and ContextPack Specification

## Purpose

Связать спецификации OpenSpec с уровнями C2/C3 в `openspec/architecture.yaml`, поддержать стек `rust`, реализовать автоматическое вычисление `AllowedWritePaths` из `C3Component.Packages` (с поддержкой `/...`) в `PolicyEngine`, а также включить системный контекст `C1` и описания C2/C3 в `ArchitectureOverview` пакета контекста `contextpack`.

## ADDED Requirements

### Requirement: Связка C3Component с C2Container и спецификациями OpenSpec

Структура `C3Component` в `openspec/architecture.yaml` MUST поддерживать опциональные поля `container_id` (строка) и `specs` (список slug спецификаций OpenSpec). При валидации манифеста система MUST проверять, что непустой `container_id` ссылается на объявленный `C2Container.ID` того же манифеста, а `specs` нормализуются (обрезка пробелов, дедупликация) и не содержат пробелов или `..`.

#### Scenario: Валидный манифест с container_id и specs проходит валидацию
- GIVEN манифест `openspec/architecture.yaml` с контейнером `id: ctx-cli` и компонентом `id: harness` с `container_id: ctx-cli` и `specs: [c3-write-scope]`
- WHEN вызывается `openspec.ParseArchitecture`
- THEN манифест успешно парсится и валидируется без ошибок, а `C3Component.ContainerID` и `C3Component.Specs` сохраняются

#### Scenario: Несуществующий container_id отклоняется при валидации
- GIVEN манифест `openspec/architecture.yaml` с компонентом `id: harness`, у которого `container_id: missing-container`
- WHEN вызывается `openspec.ValidateArchitecture`
- THEN возвращается ошибка валидации, указывающая на неизвестный `container_id`

#### Scenario: Обратная совместимость для манифестов без container_id и specs
- GIVEN существующий манифест `openspec/architecture.yaml`, в котором у `C3Component` не заданы `container_id` и `specs`
- WHEN вызывается `openspec.ParseArchitecture`
- THEN валидация завершается успешно

### Requirement: Поддержка стека rust в ArchitectureManifest

`validStacks` в `internal/openspec/architecture.go` MUST включать значение `rust`, а `detectRepoStack` MUST определять стек `rust` при наличии файла `Cargo.toml` в корне репозитория.

#### Scenario: Манифест со стеком rust проходит валидацию
- GIVEN манифест `openspec/architecture.yaml` с `stack: rust` (или контейнер C2 с `stack: rust`)
- WHEN вызывается `openspec.ParseArchitecture`
- THEN валидация завершается успешно

#### Scenario: Автодетекция стека rust по Cargo.toml
- GIVEN директория репозитория с файлом `Cargo.toml` и без `go.mod`
- WHEN вызывается `GenerateArchitectureManifest`
- THEN сгенерированный манифест получает `Stack: "rust"`

### Requirement: Поддержка шаблонов /... в C3 write-scope

`normalizeScopePath` и `checkC3WriteScope` в `internal/harness/c3_write_scope.go` MUST поддерживать Go-шаблоны пакетов с суффиксом `/...` (например, `internal/harness/...`, `./internal/harness/...`) и шаблон `...`, трактуя `dir/...` как префикс `dir`, разрешающий запись в саму директорию и все ее поддиректории, но не в соседние директории с общим текстовым префиксом.

#### Scenario: Шаблон с /... разрешает запись в поддиректории и блокирует соседние пакеты
- GIVEN `PolicyEngine` в фазе `implement` с `AllowedWritePaths: ["internal/harness/..."]`
- WHEN агент вызывает `write_file` для `internal/harness/sub/file.go` и `write_file` для `internal/harness2/file.go`
- THEN запись в `internal/harness/sub/file.go` получает `DecisionAllow`, а запись в `internal/harness2/file.go` получает `DecisionDeny` со статусом `c3_write_scope_violation`

### Requirement: Автоматическое заполнение AllowedWritePaths из C3Component.Packages

`internal/harness` MUST предоставлять резолв `AllowedWritePaths` из `openspec/architecture.yaml` на основе `C3Component.Packages` для компонентов, сопоставленных по `PinnedSpecPath` (через `C3Component.Specs`) или явному списку ID компонентов. `PolicyEngine.Evaluate` в фазе `implement` MUST автоматически применять вычисленный C3 write-scope, если `AllowedWritePaths` не задан явно, и сохранять приоритет явно переданного `AllowedWritePaths`.

#### Scenario: Автоматический C3 write-scope по PinnedSpecPath в фазе implement
- GIVEN worktree с `openspec/architecture.yaml`, где компонент `harness` имеет `specs: ["c3-write-scope"]` и `packages: ["internal/harness/..."]`
- WHEN `PolicyEngine.Evaluate` вызывается в фазе `implement` с `PinnedSpecPath: "openspec/specs/c3-write-scope/spec.md"` и пустым `AllowedWritePaths`
- THEN запись в `internal/harness/policy.go` получает `DecisionAllow`, а запись в `internal/store/db.go` получает `DecisionDeny` со статусом `c3_write_scope_violation`

#### Scenario: Явный AllowedWritePaths имеет приоритет над автоматическим резолвом
- GIVEN worktree с `openspec/architecture.yaml`, где компонент `harness` покрывает `internal/harness/...`, и `ToolCheckInput` с явным `AllowedWritePaths: ["internal/contextpack/..."]`
- WHEN агент вызывает `write_file` для `internal/contextpack/pack.go` и `internal/harness/policy.go`
- THEN запись в `internal/contextpack/pack.go` разрешена, а в `internal/harness/policy.go` заблокирована со статусом `c3_write_scope_violation`

#### Scenario: Обратная совместимость при отсутствии openspec/architecture.yaml
- GIVEN worktree без файла `openspec/architecture.yaml` и `ToolCheckInput` с пустым `AllowedWritePaths` и `FreezeContracts: false`
- WHEN агент вызывает `write_file` для `internal/store/db.go` в фазе `implement`
- THEN `PolicyEngine.Evaluate` возвращает `DecisionAllow`

### Requirement: Включение контекста C1 и описаний C2/C3 в ContextPack ArchitectureOverview

Функция `buildC4L1ArchitectureOverview` в `internal/contextpack/pack.go` MUST включать в `Response.ArchitectureOverview` детерминированную секцию `C1 Context` (`system`, `external_actors`, `external_systems`) при наличии хотя бы одного заполненного поля `c1` в `ArchitectureJSON`, а также включать `description` для C2-контейнеров и C3-компонентов при его наличии.

#### Scenario: Вывод C1 Context и описаний C2/C3 в ArchitectureOverview
- GIVEN репозиторий в store с `ArchitectureJSON`, содержащим `c1` (`system`, `external_actors`, `external_systems`), C2-контейнер с `description` и C3-компонент с `description`
- WHEN вызывается `contextpack.Assemble` для этого репозитория
- THEN `Response.ArchitectureOverview` содержит строку `C1 Context:` с отсортированными `actors` и `external_systems`, а также описания C2-контейнера и C3-компонента

#### Scenario: Пустой C1 не добавляет лишнюю секцию
- GIVEN репозиторий в store с `ArchitectureJSON`, в котором блок `c1` пуст
- WHEN вызывается `contextpack.Assemble`
- THEN `Response.ArchitectureOverview` не содержит строку `C1 Context:`
