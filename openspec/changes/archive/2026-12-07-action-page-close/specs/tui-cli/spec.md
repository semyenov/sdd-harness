# Capability: tui-cli

## ADDED Requirements

### Requirement: Команда `ctx agent page close` и завершение `ctx agent page wait` при закрытии страницы
When an agent invokes `ctx agent page close --id <uuid> [--reason "..."]`, `ctx` SHALL call `POST /api/v1/pages/{id}/close` and print the closed page JSON summary; and when `ctx agent page wait --id <uuid>` observes `status == "closed"`, it SHALL return the page JSON immediately instead of waiting until timeout.

#### Scenario: Закрытие устаревшей страницы через CLI и выход из wait
- **GIVEN** открытая страница `ActionPage` в `control-plane`
- **WHEN** агент выполняет `ctx agent page close --id <uuid> --reason "Подтверждено в чате"`, а затем вызывает `ctx agent page wait --id <uuid>`
- **THEN** `close` возвращает JSON со статусом `closed` и `close_reason`, а `wait` немедленно завершается и выводит JSON закрытой страницы.
