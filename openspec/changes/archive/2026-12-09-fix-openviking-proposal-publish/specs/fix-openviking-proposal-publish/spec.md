# Capability: fix-openviking-proposal-publish

## ADDED Requirements

### Requirement: Устойчивая публикация командных предложений в OpenViking при конкурентной записи
Сквозной путь утверждения командного предложения (`approveProposalCore` -> `openviking.Client.PutResource`) SHALL выдерживать конкурентные блокировки записи `HTTP 409 CONFLICT` / `ResourceBusyError` через расширенный retry-бюджет и таймаут записи `30s`, а при исчерпании попыток или недоступности OpenViking возвращать `HTTP 503 Service Unavailable` с zero-PII логированием и сохранением возможности повторного утверждения.

#### Scenario: Конкурентная блокировка OpenViking при утверждении предложения обрабатывается без непрозрачного 502
- **GIVEN** предложение `P1` утверждается по точному `expected_sha256` во время параллельной синхронизации OpenViking
- **WHEN** OpenViking временно возвращает `HTTP 409 CONFLICT` (`ResourceBusyError`)
- **THEN** клиент OpenViking выполняет повторные попытки с ограниченным экспоненциальным backoff в пределах `30s` таймаута записи, а при исчерпании попыток API возвращает `HTTP 503 Service Unavailable` с zero-PII предупреждением в логах вместо `502 Bad Gateway`
