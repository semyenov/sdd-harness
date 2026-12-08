# Capability: team-context-hub

## ADDED Requirements

### Requirement: Пакетная синхронизация источников и перепубликация в OpenViking с fail-closed сканированием
When `control-plane` синхронизирует Git/Confluence источники или выполняет `RepublishOpenViking`, система SHALL просканировать все материалы на секреты (fail-closed) и замаскировать PII ДО публикации, а затем использовать `BatchPublisher.BatchPutResources` при его наличии (с fallback на `PutResource`) и корректно обновлять статус `PublicationIntent` (`Confirmed`/`Degraded`).

#### Scenario: Git-синхронизация и `RepublishOpenViking` публикуют очищенные документы батчем
- **GIVEN** `control-plane` с `Publisher`, реализующим `BatchPublisher`, и набором очищенных документов (без секретов)
- **WHEN** выполняется синхронизация Git-источника или `POST /api/v1/sources/sync` с `republish_openviking=true`
- **THEN** документы отправляются через `BatchPutResources`, намерения публикации переводятся в `Confirmed`, а при наличии секрета хотя бы в одном материале публикация блокируется fail-closed с нулем вызовов OpenViking
