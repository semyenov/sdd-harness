---
wave: 1
depends_on: []
owned_paths:
  - internal/openviking/skills.go
  - internal/openviking/skills_test.go
  - internal/api/openviking_skills.go
  - internal/api/openviking_skills_test.go
  - internal/api/openviking_ops.go
  - internal/ctxclient/openviking_skills.go
  - cmd/ctx/ov_skills_cmd.go
  - cmd/ctx/ov_cmd.go
---

# Proposal: Полный жизненный цикл скиллов OpenViking (`ov-skills-lifecycle`)

## Why

Сейчас `internal/openviking` поддерживает только одностороннюю установку встроенных скиллов (`PutSkill`), без возможности просматривать, искать, валидировать, обновлять или удалять скиллы в `viking://agent/skills`. Официальный Go SDK (`v0.0.7`) предоставляет `ListSkills`, `FindSkills`, `GetSkill`, `ValidateSkill`, `UpdateSkill` и `DeleteSkill`.

## What Changes

1. **Адаптер `internal/openviking/skills.go`:**
   - Опциональный интерфейс `SkillManager` (`ListSkills`, `FindSkills`, `GetSkill`, `ValidateSkill`, `UpdateSkill`, `DeleteSkill`) поверх официального Go SDK со строгой валидацией имени скилла (`^[a-zA-Z0-9._-]+$`), `TargetURI: "viking://agent/skills"`, circuit breaker, retry `409 path_busy` на мутациях и санитизацией ошибок.
2. **HTTP API `internal/api/openviking_skills.go` (подключение в `internal/api/openviking_ops.go`):**
   - Read-only `GET /api/v1/openviking/skills` (список или семантический поиск `?q=...`) и `GET /api/v1/openviking/skills/{name}` для всех активных аутентифицированных акторов.
   - Human admin-only `PUT /api/v1/openviking/skills/{name}` (с обязательным **fail-closed сканированием секретов и маскированием PII** через `deps.Scanner.SanitizeForIngestion` ДО `ValidateSkill`/`UpdateSkill`!) и `DELETE /api/v1/openviking/skills/{name}` с записью `audit_events` (`openviking.skill.updated`, `openviking.skill.deleted`, `audience=team`).
3. **Клиент и CLI (`internal/ctxclient/openviking_skills.go`, `cmd/ctx/ov_skills_cmd.go`, `cmd/ctx/ov_cmd.go`):**
   - Read-only `ctx agent ov skills [--query ...]` для агентов и операторские `ctx ov skills list|get|update|delete` для человека.

## Boundaries & Constraints

- **Always:**
  - Перед любым `UpdateSkill` обязательно выполнять fail-closed сканирование секретов и маскирование PII (`deps.Scanner == nil` -> `503`, найден секрет -> `422`, ноль вызовов OpenViking).
  - Мутации скиллов (`PUT`/`DELETE`) доступны только человеку с ролью `admin` (`requireAdminHumanActor`).
  - Имя скилла валидируется строго (`^[a-zA-Z0-9._-]+$`, длина `1..64`, без `..` и слешей).
- **Ask First:**
  - Автоматическая перезапись пользовательских скиллов при старте `control-plane`.
- **Never:**
  - Не добавлять `update`/`delete` скиллов под `ctx agent ...`.
  - Не передавать в OpenViking непроверенный Markdown со стороны пользователя.

## Non-Goals

- Web UI редактор скиллов (только API + CLI в этом изменении).
