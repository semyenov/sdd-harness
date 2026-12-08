# Capability: team-context-hub

## ADDED Requirements

### Requirement: Наблюдаемость OpenViking через официальный Go SDK
When `control-plane` запрашивает диагностическое состояние OpenViking, `internal/openviking` SHALL предоставлять опциональный интерфейс `Observer` поверх официального Go SDK (`GetStatus`, `QueueStatus`, `ModelsStatus`, `VikingDBStatus`, `ListTasks`) с санитизацией ошибок и защитой circuit breaker, а `control-plane` SHALL предоставлять аутентифицированный read-only эндпоинт `GET /api/v1/openviking/status` без изменения публичного контракта `GET /health`.

#### Scenario: Аутентифицированный участник получает диагностику наблюдателя OpenViking
- **GIVEN** `control-plane` подключен к OpenViking, который отвечает на `GetStatus` и `ListTasks` с состоянием моделей, VikingDB и очереди индексации
- **WHEN** аутентифицированный актор (`admin`, `member` или `viewer`) вызывает `GET /api/v1/openviking/status?include_tasks=true&task_limit=5`
- **THEN** `control-plane` возвращает HTTP `200 OK` с полями `configured=true`, `observer_supported=true`, `healthy`, `models_ok`, `vikingdb_ok`, `queue_pending`, `queue_errors` и не более 5 санитизированных задач без утечки API-ключей или сырых промптов

#### Scenario: Деградация моделей или недоступность OpenViking отражается без 500-ошибки
- **GIVEN** OpenViking возвращает `models_ok=false` либо временно недоступен по сети
- **WHEN** вызывается `GET /api/v1/openviking/status` или выполняется `ctx doctor`
- **THEN** `GET /api/v1/openviking/status` возвращает HTTP `200 OK` с `healthy=false` и санитизированным `degraded_reason`, а `ctx doctor` фиксирует проверку `openviking_observer` со статусом `WARN` и подсказкой по диагностике

### Requirement: Проверка консистентности и операторская переиндексация OpenViking
When оператор или агент проверяет целостность индекса, `internal/openviking` SHALL предоставлять опциональный интерфейс `ConsistencyManager` (`CheckConsistency`, `Reindex`) строго для URI под `viking://resources` (включая корень `viking://resources`), а `control-plane` SHALL предоставлять read-only `GET /api/v1/openviking/consistency` для аутентифицированных акторов и admin-only `POST /api/v1/openviking/reindex` с записью санитизированного события в `audit_events`.

#### Scenario: Проверка консистентности поддерева и блокировка недопустимого URI
- **GIVEN** аутентифицированный актор обращается к `GET /api/v1/openviking/consistency`
- **WHEN** передан валидный `uri=viking://resources/specs`, а затем недопустимый `uri=viking://agent/../etc`
- **THEN** для валидного URI возвращается HTTP `200 OK` с отчетом `consistent` и `issue_count`, а для недопустимого URI возвращается HTTP `400 Bad Request` без обращения к OpenViking

#### Scenario: Переиндексация доступна только admin и фиксируется в аудите
- **GIVEN** в `control-plane` зарегистрированы активные акторы с ролями `member` и `admin`
- **WHEN** `member` вызывает `POST /api/v1/openviking/reindex`, а затем `admin` вызывает `POST /api/v1/openviking/reindex` для `uri=viking://resources/specs`
- **THEN** запрос `member` отклоняется с HTTP `403 Forbidden`, а запрос `admin` вызывает `Reindex` с системной идентичностью (`WithSystemPublisher`), возвращает HTTP `200 OK` с `uri`/`task_id`/`status` и записывает событие `openviking.reindex` (`audience=team`) в `audit_events`

### Requirement: Разделение CLI-диагностики агента и операторской переиндексации
When диагностика OpenViking запускается из CLI, `ctx agent ov` SHALL предоставлять только read-only подкоманды (`status`, `consistency`), тогда как мутирующая команда `reindex` MUST быть доступна только в операторском пространстве `ctx ov reindex`.

#### Scenario: Агент выполняет read-only диагностику без доступа к reindex
- **GIVEN** настроенный `control-plane` с доступными эндпоинтами `/api/v1/openviking/*`
- **WHEN** вызываются `ctx agent ov status --json` и `ctx agent ov consistency --json`
- **THEN** обе команды возвращают структурированный JSON от `control-plane`, а подкоманда `ctx agent ov reindex` отсутствует в CLI-контракте `AgentCmd`
