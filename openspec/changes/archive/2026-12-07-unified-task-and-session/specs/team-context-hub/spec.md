# Capability: team-context-hub

## ADDED Requirements

### Requirement: Tasks MUST Support OpenSpec Change Slug Binding and Enforced Referential Integrity
Таблица `tasks` MUST поддерживать поле `change_slug` для привязки 1:1 к изменению `openspec/changes/<slug>` и фильтрации через `GET /api/v1/tasks?change_slug=<slug>`, а таблицы `task_material_pins` и `proposals` MUST обеспечивать ссылочную целостность через внешние ключи на `tasks(id)`.

#### Scenario: Create, filter, and patch task by change_slug
- **GIVEN** актор создает задачу через `POST /api/v1/tasks` с `change_slug: "demo-feature"`
- **WHEN** клиент запрашивает `GET /api/v1/tasks?change_slug=demo-feature` и обновляет `phase`/`status` через `PATCH /api/v1/tasks/{id}`
- **THEN** задача находится по `change_slug`, а `PATCH` атомарно обновляет `phase`, `status` и `revision`
