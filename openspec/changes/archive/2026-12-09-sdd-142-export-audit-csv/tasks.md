# Tasks: sdd-142-export-audit-csv

- [x] 1. Добавить SQLC-запрос `ListAuditEventsPage` в `internal/store/queries/audit.sql` и перегенерировать `internal/store/dbgen/` (`sqlc generate`).
- [x] 2. Добавить `AuditExportFilter`, `AuditEventPageItem` и метод `ListAuditEventsPage` в `internal/store/interface.go`, реализовать его в `internal/store/postgres.go` и `internal/store/memory.go`.
- [x] 3. Реализовать `GET /api/v1/audit/export.csv` и `sanitizeCSVCell` в `internal/api/audit_export.go`, подключить регистрацию маршрута в `internal/api/server.go`.
- [x] 4. Добавить автоматизированные тесты в `internal/store/audit_export_test.go` и `internal/api/audit_export_test.go` на все сценарии спецификации (стриминг по батчам, фильтры, RBAC 401/403/200, редактирование PII, защита от CSV formula injection).
- [x] 5. Прогнать `go test ./internal/store/... ./internal/api/...`, `ctx agent check --dir <wt>` и `ctx agent arch check --dir <wt>`.
