# Design: Безопасный UTF-8 ключ advisory lock для task_mail_postgres

## Проблема

PostgreSQL `text` не допускает байт `0x00` (`ERROR: invalid byte sequence for encoding "UTF8": 0x00`). Использование `"\x00"` как разделителя в `lockKey` внутри `PGStore.PostTaskMessage` ломает все агентские записи в `task_messages` на PostgreSQL 17.

## Решение

Заменить конкатенацию через `"\x00"` на детерминированный length-prefixed UTF-8 формат:

```go
func taskMailQuotaLockKey(authorActorID, recipientActorID string) string {
	author := strings.ReplaceAll(authorActorID, "\x00", "")
	recipient := strings.ReplaceAll(recipientActorID, "\x00", "")
	return fmt.Sprintf("task_mail_quota:%d:%s:%d:%s", len(author), author, len(recipient), recipient)
}
```

## Инварианты

- Вызов `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))` сохраняется без изменения SQL-семантики (подтверждается `sqlc_adoption_test.go`).
- Length-prefix гарантирует инъективность для любых пар `(author, recipient)`, включая пустого `recipient` или двоеточия в идентификаторах.
- Результат никогда не содержит `0x00` и всегда является валидным PostgreSQL `text`.
