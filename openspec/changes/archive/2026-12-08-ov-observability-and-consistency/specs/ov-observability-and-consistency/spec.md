# Capability: ov-observability-and-consistency

## ADDED Requirements

### Requirement: Адаптер наблюдателя и консистентности в `internal/openviking`
When `internal/openviking.Client` запрашивает диагностику или управляет индексацией через официальный Go SDK (`github.com/volcengine/OpenViking/sdk/go`), он SHALL реализовывать опциональные интерфейсы `Observer` (`Status`, `QueueStatus`, `ModelsStatus`, `VikingDBStatus`, `ListTasks`) и `ConsistencyManager` (`CheckConsistency`, `Reindex`) с соблюдением `readTimeout`/`writeTimeout`, передачей `X-Request-ID`, защитой circuit breaker на read-операциях, retry на `409 path_busy` в `Reindex` и санитизацией всех ошибок без утечки токенов.

#### Scenario: Методы `CheckConsistency` и `Reindex` принимают только URI под `viking://resources`
- **GIVEN** настроенный клиент `openviking.Client`
- **WHEN** вызывается `CheckConsistency` или `Reindex` с валидным URI `viking://resources` или `viking://resources/specs`, а затем с недопустимым URI `viking://agent/skills` или `viking://resources/../secret`
- **THEN** валидные URI обрабатываются через официальный SDK, а недопустимые URI отклоняются с `ErrInvalidURI` до отправки HTTP-запроса

#### Scenario: `Reindex` повторяет запрос при `409 path_busy` и санитизирует ошибки
- **GIVEN** сервер OpenViking возвращает `HTTP 409 path_busy` на первую попытку `Reindex` и `HTTP 200 OK` на вторую
- **WHEN** вызывается `(*Client).Reindex(ctx, "viking://resources/specs", opts)`
- **THEN** адаптер выполняет повторную попытку с экспоненциальной задержкой и возвращает `ReindexResult` с `URI`, `TaskID` и `Status`
