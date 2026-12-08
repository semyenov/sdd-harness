# Capability: c4-architecture-manifest-and-fitness

## ADDED Requirements

### Requirement: Единый манифест `openspec/architecture.yaml` и канонизация `repo_id`
When репозиторий содержит `openspec/architecture.yaml`, `internal/openspec` SHALL валидировать его структуру (C1, C2 `containers[]`, C3 `components[]`), детерминированно вычислять `CanonicalArchitectureSHA256` и нормализовать `remote_urls` без учетных данных и `.git`, так чтобы разные локальные клоны/worktree одного remote маппились в один `repo_id`.

#### Scenario: Разные клоны одного remote нормализуются в единый `repo_id`
- **GIVEN** SSH- и HTTPS-URL одного репозитория `riskint/ri-adapter-bki-formats` (с `.git` и без)
- **WHEN** вызывается `NormalizeRemoteURL`
- **THEN** оба URL дают `riskint/ri-adapter-bki-formats`, а `ri-adapter-bki-formats-deploy.git` дает отдельный `riskint/ri-adapter-bki-formats-deploy`

### Requirement: Детерминированная C3 фитнес-функция для Go-репозиториев
When выполняется `CheckArchitecture` (или `ctx agent arch check`) для Go-репозитория с `openspec/architecture.yaml`, система SHALL проверять прямые межкомпонентные импорты по `allowed_imports`, транзитивное замыкание для `stdlib_only: true` через `go list -deps -json`, а также отклонять пакеты без компонента (`uncovered`) и пересечения компонентов (`overlap`). Для не-Go стеков система SHALL явно сообщать `c3_status="skipped_non_go"` отдельно от `manifest_valid`.

#### Scenario: C3-проверка проходит на самом `sdd-harness` и ловит транзитивное нарушение `stdlib_only`
- **GIVEN** `openspec/architecture.yaml` в корне `sdd-harness` и тестовый Go-модуль с нарушением `allowed_imports` / `stdlib_only`
- **WHEN** выполняется `CheckArchitecture`
- **THEN** на `sdd-harness` проверка возвращает `C3Status="passed"` с 0 нарушений, а на тестовых нарушениях возвращает конкретные `ArchitectureViolation`
