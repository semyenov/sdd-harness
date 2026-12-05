# Проектирование: Pull-загрузка материалов и легкая проверка control-plane на BeforeTurn

## Context

`harnessd` должен оставаться быстрым локальным контролером фаз и сигнальной шиной изменений, а смысловую выборку документов (материалов) агент выполняет самостоятельно по реальной подзадаче через `ctx agent`.

## Code Map

- `internal/harness/engine.go` — `HubSpecDigest`, `HubProposalDigest`, `HubSnapshot`, `EngineCallbacks.OnCheckHubUpdates`, поля базового снимка в `SessionBinding`, метод `checkHubUpdates`, удаление вызовов `ensureSessionMaterials` из `handleSessionStart` и `handleBeforeTurn`.
- `internal/harness/daemon.go` — `Daemon.checkHubUpdates` (быстрые `GET /api/v1/specs` + `GET /api/v1/proposals?status=approved` с таймаутом 1.2s) и подключение к `EngineCallbacks.OnCheckHubUpdates`.
- `internal/harness/harness_test.go` — тесты: вызов `OnCheckHubUpdates` на каждом `BeforeTurn`, тишина при отсутствии изменений, инъекция `Team hub updated:` и `SPEC DRIFT` при появлении обновлений, отсутствие авто-материализации `.context/materials/`.
- `.agents/skills/sdd-harness/{SKILL.md,step-01-brief-and-route.md,step-02-spec.md}` — актуализация шагов под Pull-модель (`ctx agent pack/search/spec/proposal`).

## Decisions

1. **Без Ollama в `BeforeTurn`**: проверяются только легкие JSON-эндпоинты PostgreSQL (`GET /api/v1/specs` и `GET /api/v1/proposals?status=approved`), поэтому проверка укладывается в миллисекунды.
2. **Baseline + Delta**: первый успешный снимок в сессии фиксирует базовое состояние и дает однострочную сводку `Team hub: N specs, M approved decisions (...)` на полном guidance; последующие `BeforeTurn` сравнивают снимок с базовым и выводят дельту только при реальных изменениях.
3. **Fail-open для сетевой проверки**: если `control-plane` недоступен, `BeforeTurn` продолжает работу локально без задержек и отказов.

## Spec Change Log

- Исходная версия `pull-context-and-before-turn-hub-check`.

## Review Triage Log

- Будет заполнен после проверки.
