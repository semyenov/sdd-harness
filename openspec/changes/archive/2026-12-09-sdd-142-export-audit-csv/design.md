# Design: SDD-142 Потоковый экспорт журнала аудита в CSV

## Architecture

### 1. Слой хранения (`internal/store`)
Для потоковой выгрузки без загрузки всей таблицы в память добавляется курсорная выборка по существующему индексу `idx_audit_events_occurred (occurred_at DESC, id DESC)`:
- Тип `AuditExportFilter` в `internal/store/interface.go`:
  - `SessionID string`, `Decision string`, `From *time.Time`, `To *time.Time`
  - `CursorOccurredAt *time.Time`, `CursorID int64` (для keyset pagination: `(occurred_at, id) < ($cursor_occurred_at, $cursor_id)`)
  - `Limit int` (по умолчанию 500, максимум 500).
- Тип `AuditEventRecord` (или расширение результата `ListAuditEventsPage`) возвращает `ID int64` и `Event contracts.AuditEvent`, чтобы хендлер мог сформировать курсор `(last.OccurredAt, last.ID)` для следующего батча.
- SQLC-запрос `ListAuditEventsPage :many` в `internal/store/queries/audit.sql` с последующей генерацией `sqlc generate` в `internal/store/dbgen/`.
- Реализация `ListAuditEventsPage` в `PGStore` (`internal/store/postgres.go`) и `MemoryStore` (`internal/store/memory.go`) с идентичной семантикой сортировки `(occurred_at DESC, id DESC)` и фильтрации.

### 2. HTTP-слой и потоковая запись CSV (`internal/api`)
- Маршрут `GET /api/v1/audit/export.csv` регистрируется через `huma.Register` с возвращаемым типом `huma.StreamResponse` в `internal/api/audit_export.go` (подключается из `registerAdmissionAndAuditRoutes` в `internal/api/server.go`).
- Использование `huma.Register` гарантирует:
  - автоматическое прохождение через `humaAPI.UseMiddleware` (аутентификация Bearer / `X-Workspace-Token` / cookie `sdd_session`, возврат `401 Unauthorized` при отсутствии/невалидности токена);
  - валидацию query-параметров (`session_id`, `decision`, `from`, `to` в RFC3339) и включение маршрута в OpenAPI 3.1.
- Проверка RBAC выполняется в хендлере **до** возврата `huma.StreamResponse`: если `actor == nil` -> `401`, если `actor.Role != contracts.RoleAdmin` -> `403 Forbidden`.
- Внутри `StreamResponse.Body(ctx huma.Context)`:
  - Устанавливаются заголовки `Content-Type: text/csv; charset=utf-8`, `Content-Disposition: attachment; filename="audit-export.csv"`, `Cache-Control: no-store`.
  - Пишется заголовок CSV: `occurred_at,actor_id,agent_kind,session_id,phase,hook_event,tool_name,decision,audience,reason,file_path,file_sha256,command_sha256,duration_ms,producer_id,event_id,payload_hash`.
  - В цикле запрашиваются батчи по 500 записей через `deps.Repo.ListAuditEventsPage` с проверкой `reqCtx.Err()`.
  - Для каждой записи текстовые поля проходят конвейер `sanitizeCSVCell(security.RedactPII(val))`.
  - После каждого батча вызывается `csvWriter.Flush()` и `flusher.Flush()` (если `ResponseWriter` реализует `http.Flusher`).

### 3. Защита от CSV Formula Injection
Хелпер `sanitizeCSVCell(value string) string` в `internal/api/audit_export.go`:
- Если строка непустая и начинается с одного из символов `=`, `+`, `-`, `@`, `\t`, `\r` (либо после ведущих пробелов/управляющих символов начинается с `=`, `+`, `-`, `@`), строка предваряется одинарной кавычкой `'`.
- Применяется строго **после** `security.RedactPII`, чтобы не нарушать детекцию PII и гарантировать безопасность итогового значения в CSV.

## Code Map

- `internal/store/queries/audit.sql` -- добавить SQLC-запрос `ListAuditEventsPage`.
- `internal/store/dbgen/audit.sql.go` -- перегенерировать через `sqlc generate`.
- `internal/store/interface.go` -- добавить типы `AuditExportFilter`, `AuditEventPageItem` и метод `ListAuditEventsPage` в `ReliabilityStore`.
- `internal/store/postgres.go` -- реализовать `(*PGStore).ListAuditEventsPage`.
- `internal/store/memory.go` -- реализовать `(*MemoryStore).ListAuditEventsPage`.
- `internal/api/audit_export.go` -- реализовать `registerAuditExportRoute`, обработчик `GET /api/v1/audit/export.csv` и `sanitizeCSVCell`.
- `internal/api/server.go` -- подключить `registerAuditExportRoute` в `registerAdmissionAndAuditRoutes`.
- `internal/api/audit_export_test.go` -- тесты на RBAC (401/403/200), потоковую пагинацию (>1 батча), редактирование PII, защиту от formula injection и фильтрацию (`session_id`, `decision`, `from`, `to`).
- `internal/store/audit_export_test.go` -- тесты курсорной выборки `ListAuditEventsPage` в `MemoryStore` (и PG-интеграция при наличии `DATABASE_URL`).

## Spec Change Log

<!-- Append-only log of spec clarifications during implementation -->

## Review Triage Log

- **2026-12-09 (Iteration 1, Blind Hunter + Edge Case Hunter):**
  - Счетчики: `intent_gap=0`, `bad_spec=0`, `patch=4` (`medium=1`, `low=3`), `defer=0`, `reject=0`.
  - `addressed_findings`:
    1. `[internal/api/audit_export.go]` (blind+edge, `medium`, `patch`): добавлен префетч первого батча до возврата `huma.StreamResponse` (ошибка БД на 1-й странице -> `500`), добавлено `slog.Warn` при обрыве стрима на 2+ батче.
    2. `[internal/api/audit_export.go]` (edge, `low`, `patch`): `sanitizeCSVCell` теперь экранирует `\t` и `\r` также после ведущих пробелов (`" \t..."`, `" \r..."`).
    3. `[internal/store/memory.go]` (edge, `low`, `patch`): добавлена проверка `ctx.Err()` в `MemoryStore.ListAuditEventsPage`.
    4. `[internal/api/audit_export_test.go]` (blind+edge, `low`, `patch`): добавлены тесты на пустой экспорт, `400 Bad Request` (`from`/`to`), кириллицу/переносы строк и `\r` / `" \t"` префиксы.

## Verification Strategy

- `go test ./internal/store/... ./internal/api/...` -- проверка курсорной выборки, RBAC, PII-маскирования, formula injection, фильтрации и валидности OpenAPI.
- `ctx agent check --dir <wt>` -- полный набор проектных проверок из `.harness/checks.json`.
- `ctx agent arch check --dir <wt>` -- проверка соблюдения C3/C4 границ `openspec/architecture.yaml`.
