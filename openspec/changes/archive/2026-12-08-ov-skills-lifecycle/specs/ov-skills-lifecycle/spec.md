# Capability: ov-skills-lifecycle

## ADDED Requirements

### Requirement: Управление жизненным циклом скиллов OpenViking с fail-closed сканированием
When `control-plane` читает или изменяет командные скиллы в `viking://agent/skills`, `internal/openviking` SHALL предоставлять опциональный интерфейс `SkillManager` (`ListSkills`, `FindSkills`, `GetSkill`, `ValidateSkill`, `UpdateSkill`, `DeleteSkill`), а `control-plane` MUST выполнять fail-closed сканирование секретов и маскирование PII перед `UpdateSkill`, ограничивать `PUT`/`DELETE` человеком с ролью `admin` и записывать санитизированные события аудита.

#### Scenario: Секрет в теле скилла блокирует `PUT /api/v1/openviking/skills/{name}` fail-closed
- **GIVEN** активный человек-`admin` и `control-plane` со сканером секретов
- **WHEN** отправляется `PUT /api/v1/openviking/skills/my-skill` с приватным ключом или токеном в Markdown
- **THEN** `control-plane` возвращает HTTP `422 Unprocessable Entity` и не отправляет ни одного запроса в OpenViking

#### Scenario: Read-only просмотр доступен всем акторам, а `PUT`/`DELETE` только человеку-admin
- **GIVEN** активные акторы `viewer`, `member` и `admin`
- **WHEN** `viewer` вызывает `GET /api/v1/openviking/skills`, `member` или `agent`-executor вызывает `DELETE /api/v1/openviking/skills/my-skill`, а человек-`admin` вызывает `PUT` и `DELETE` для валидного скилла
- **THEN** `GET` возвращает `200 OK`, мутации от `member`/`agent` получают `403 Forbidden`, а операции человека-`admin` выполняются под `WithSystemPublisher` и фиксируются в `audit_events`
