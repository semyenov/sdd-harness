# Capability: refactor-openviking-sdk

## ADDED Requirements

### Requirement: Единый слой устойчивых вызовов OpenViking Go SDK
When любой метод `internal/openviking.Client` обращается к официальному Go SDK, он SHALL использовать общие хелперы `doSDKCall` / `doSDKWriteRetry` с сохранением всех существующих гарантий (circuit breaker, `withOpTimeout`, `X-Request-ID`, retry `409 path_busy` и `wrapSanitizedError`) без изменения публичного API.

#### Scenario: Полный набор тестов `internal/openviking` проходит с `-race` без регрессий
- **GIVEN** рефакторинг `internal/openviking` на `doSDKCall` / `doSDKWriteRetry` и консолидированный `interfaces.go`
- **WHEN** выполняется `go test -race ./internal/openviking/...`
- **THEN** все существующие тесты адаптера, наблюдателя, консистентности, батчей, поиска, ACL, бэкапов и скиллов проходят без ошибок
