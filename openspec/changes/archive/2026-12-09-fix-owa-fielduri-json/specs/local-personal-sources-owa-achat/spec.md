# Specification: local-personal-sources-owa-achat

## ADDED Requirements

### Requirement: Корректный формат FieldURI и заголовка X-Requested-With для OWA JSON API
Клиент `internal/sources/owa` MUST передавать `FieldURI` в формате коротких имен Exchange OWA JSON (`Subject`, `DateTimeReceived`, `From`, `Body`, `Attachments` без префиксов `item:`/`message:`) и заголовок `X-Requested-With: XMLHttpRequest`.

#### Scenario: Запрос FindItem передает корректный FieldURI и X-Requested-With
- WHEN вызывается `owa.Client.Recent`
- THEN JSON-тело запроса содержит `"FieldURI":"Subject"` и не содержит `"item:Subject"`
- AND запрос включает заголовок `X-Requested-With: XMLHttpRequest`
