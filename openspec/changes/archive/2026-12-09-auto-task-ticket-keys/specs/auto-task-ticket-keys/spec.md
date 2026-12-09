# Capability: auto-task-ticket-keys

## ADDED Requirements

### Requirement: Автоматическое разрешение и генерация `ticket_key` при создании задачи
When вызывается `CreateTask`, система SHALL определять `ticket_key` по строгому приоритету: (1) явно переданный `in.TicketKey`, (2) префикс тикета `^[A-Za-z]{2,10}-[0-9]+(?:-|$)` из `in.ChangeSlug` в верхнем регистре, (3) следующий свободный последовательный ключ `SDD-<N>` (в PostgreSQL через `task_ticket_seq`, в `MemoryStore` через монотонный счетчик), пропуская уже занятые `SDD-<N>`.

#### Scenario: Приоритет явного ключа, префикса `change_slug` и автогенерации `SDD-<N>`
- **GIVEN** в хранилище уже существует задача с `ticket_key = "SDD-1"`
- **WHEN** создаются три задачи: (a) с явным `ticket_key = "CUSTOM-7"`, (b) с пустым `ticket_key` и `change_slug = "riskint-169-oauth"`, (c) с пустым `ticket_key` и `change_slug = "fix-ui-bug"`
- **THEN** задачи получают `ticket_key`: (a) `"CUSTOM-7"`, (b) `"RISKINT-169"`, (c) `"SDD-2"` (пропустив занятый `"SDD-1"`)
