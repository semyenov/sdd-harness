---
wave: 1
depends_on: []
owned_paths:
  - internal/store/task_mail_postgres.go
  - internal/store/task_mail_pg_test.go
---
# Proposal: Убрать NUL-байт из ключа pg_advisory_xact_lock в task_mail_postgres (fix-task-mail-pg-advisory-lock-nul)

## Why

В `internal/store/task_mail_postgres.go` при отправке любого агентского сообщения (`AuthorKind == "agent"`) формируется ключ транзакционного advisory lock с NUL-байтом:

`lockKey := "task_mail_quota:" + msg.AuthorActorID + "\x00" + msg.RecipientActorID`

PostgreSQL 17 запрещает байт `0x00` в параметрах типа `text`, поэтому вызов `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))` всегда завершается ошибкой `invalid byte sequence for encoding "UTF8": 0x00`, а API `POST /api/v1/tasks/{id}/messages` возвращает `HTTP 500: post task message failed` для всех агентских `ctx agent mail send` (включая `consult`, `reply`, `question`, `status_note`).

## What Changes

1. В `internal/store/task_mail_postgres.go` выделить хелпер `taskMailQuotaLockKey(authorActorID, recipientActorID string) string`, который формирует валидный UTF-8 length-prefixed ключ без NUL-байтов (`task_mail_quota:<len>:<author>:<len>:<recipient>`), сохраняя коллизионную устойчивость и `pg_advisory_xact_lock(hashtextextended($1, 0))`.
2. В `internal/store/task_mail_test.go` добавить unit-тест, гарантирующий отсутствие `\x00` (и валидность UTF-8) в `taskMailQuotaLockKey` и уникальность ключа при наличии разделителей в идентификаторах.
