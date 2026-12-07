# Capability: ov-sdk-transport-and-resilience

## ADDED Requirements

### Requirement: Валидная сериализация boolean-параметров в Find
Метод `(*Client).Find` в `internal/openviking` SHALL явно передавать валидные boolean-значения (`false`) для `IncludeProvenance` и `ReadContent` в `ovsdk.FindOptions`, чтобы обойти сериализацию типизированных `nil`-указателей как JSON `null` в `github.com/volcengine/OpenViking/sdk/go` и исключить `HTTP 400 INVALID_ARGUMENT` от OpenViking `POST /api/v1/search/find`.

#### Scenario: Find отправляет валидные boolean-поля вместо null
- **GIVEN** настроенный клиент `openviking.Client`
- **WHEN** вызывается `Find(ctx, "openviking", 5)`
- **THEN** тело HTTP-запроса `POST /api/v1/search/find` содержит `"target_uri": "viking://resources"`, `"include_provenance": false` и `"read_content": false` (строго JSON boolean, не `null`)
