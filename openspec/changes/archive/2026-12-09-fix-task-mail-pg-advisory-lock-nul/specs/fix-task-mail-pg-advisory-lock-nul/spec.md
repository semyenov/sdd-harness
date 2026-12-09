# Capability: fix-task-mail-pg-advisory-lock-nul

## ADDED Requirements

### Requirement: Безопасный UTF-8 ключ advisory lock в PGStore.PostTaskMessage
`PGStore.PostTaskMessage` SHALL build the PostgreSQL `pg_advisory_xact_lock(hashtextextended($1, 0))` quota lock key as a collision-free UTF-8 string containing no NUL (`0x00`) bytes, so agent messages (`consult`, `reply`, `question`, `handoff`, `status_note`, `draft_answer`) succeed on PostgreSQL 17 without `invalid byte sequence for encoding "UTF8": 0x00`.

#### Scenario: Ключ advisory lock не содержит NUL-байтов и различает границы полей
- **GIVEN** пары `(authorActorID, recipientActorID)` включая пустого получателя, двоеточия в идентификаторах и входные строки с NUL-байтом
- **WHEN** вызывается `taskMailQuotaLockKey(authorActorID, recipientActorID)`
- **THEN** возвращается валидная UTF-8 строка без байта `0x00`, причем пары `("a:b", "c")` и `("a", "b:c")` дают разные ключи.
