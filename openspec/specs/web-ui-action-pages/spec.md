# Capability: web-ui-action-pages (дельта)

## Requirements

### Requirement: Список спецификаций в рамках проекта на /specs

`/specs` MUST разрешать области видимости `project:<ns>` из `ctx_repo` / `?repo=` во все репозитории, принадлежащие проекту `<ns>`, вместо вызова `ListSpecsByRepo` с буквальной строкой `project:<ns>`.

#### Scenario: Выбор project:semyenov показывает спецификации sdd-harness

- **GIVEN** существуют спецификации с `repo_name = "semyenov/sdd-harness"`, а репозиторий `semyenov/sdd-harness` имеет `project_id = "semyenov"`
- **WHEN** пользователь запрашивает `/specs` с активной областью видимости `project:semyenov`
- **THEN** `/specs` возвращает все спецификации, принадлежащие `semyenov/sdd-harness`
- **AND** исключает спецификации из других проектов (например, `riskint/*`)
