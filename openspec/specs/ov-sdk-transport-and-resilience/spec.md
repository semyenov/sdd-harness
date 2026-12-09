# Capability: ov-sdk-transport-and-resilience

## Requirements

### Requirement: ov-sdk-transport-and-resilience
The system SHALL implement ov-sdk-transport-and-resilience as specified in this change.

#### Scenario: Primary workflow succeeds
- **GIVEN** the required inputs are configured
- **WHEN** the ov-sdk-transport-and-resilience workflow is executed
- **THEN** the system produces the expected verified result

### Requirement: Валидная сериализация boolean-параметров в Find
Метод `(*Client).Find` в `internal/openviking` SHALL явно передавать валидные boolean-значения (`false`) для `IncludeProvenance` и `ReadContent` в `ovsdk.FindOptions`, чтобы обойти сериализацию типизированных `nil`-указателей как JSON `null` в `github.com/volcengine/OpenViking/sdk/go` и исключить `HTTP 400 INVALID_ARGUMENT` от OpenViking `POST /api/v1/search/find`.

#### Scenario: Find отправляет валидные boolean-поля вместо null
- **GIVEN** настроенный клиент `openviking.Client`
- **WHEN** вызывается `Find(ctx, "openviking", 5)`
- **THEN** тело HTTP-запроса `POST /api/v1/search/find` содержит `"target_uri": "viking://resources"`, `"include_provenance": false` и `"read_content": false` (строго JSON boolean, не `null`)

### Requirement: Распознавание HTTP 409 CONFLICT и расширенный бюджет retry при записи в OpenViking
Адаптер `internal/openviking` SHALL распознавать ответы `HTTP 409` от OpenViking с маркерами `CONFLICT`, `resourcebusy`, `locked`, `path_busy` или `busy` в коде или сообщении ошибки как временную занятость ресурса (`isPathBusyErr` -> `ErrPathBusy`), выполнять повторные попытки записи с экспоненциальным backoff с ограничением интервала `MaxInterval = 2s` и бюджетом по умолчанию 10 попыток (с немедленным прекращением при истечении `opCtx` deadline или отмене контекста), использовать `defaultWriteTimeout = 30s` и НЕ засчитывать временные ошибки `HTTP 409` как отказы circuit breaker.

#### Scenario: HTTP 409 CONFLICT с ResourceBusyError распознается как path-busy и успешно ретраится
- **GIVEN** клиент `openviking.Client` выполняет `PutResource` к OpenViking, который первые несколько раз возвращает `HTTP 409` с `error_code = "CONFLICT"` и `error_type = "ResourceBusyError"` (или сообщением с `locked`), а затем отвечает успехом
- **WHEN** вызывается `PutResource(ctx, uri, title, markdown, meta)`
- **THEN** `isPathBusyErr` распознает `HTTP 409` как временную занятость, `doSDKWriteRetry` повторяет запрос и возвращает `nil`, не размыкая circuit breaker

#### Scenario: Ограниченный backoff-интервал и бюджет попыток уважают deadline контекста
- **GIVEN** OpenViking постоянно возвращает `HTTP 409 CONFLICT` на все попытки записи, а вызывающий контекст имеет ограниченный deadline
- **WHEN** вызывается `doWithPathBusyRetry` или `PutResource`
- **THEN** повторные попытки используют экспоненциальный backoff с `MaxInterval = 2s` (по умолчанию до 10 попыток), немедленно прекращаются при истечении deadline контекста и возвращают санитизированную ошибку, оборачивающую `ErrPathBusy` или `ErrUnavailable` без утечки сырого тела ответа

#### Scenario: Таймаут записи по умолчанию составляет 30 секунд
- **GIVEN** клиент создан через `NewClient` или `NewClientWithConfig` без явного `WriteTimeout`
- **WHEN** инициализируется конфигурация клиента `internal/openviking`
- **THEN** эффективный таймаут записи `writeTimeout` равен `30s`
