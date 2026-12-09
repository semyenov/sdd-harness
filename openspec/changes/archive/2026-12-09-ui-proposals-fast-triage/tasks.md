# Tasks: ui-proposals-fast-triage

- [x] Заполнить OpenSpec (`proposal.md`, `design.md`, `tasks.md`, `specs/web-ui-and-design-system/spec.md`) и пройти валидацию `ctx agent spec validate`.
- [x] Добавить маршруты `POST /proposals/{id}/approve` и `POST /proposals/{id}/reject`, а также поля `PrimaryHref`, `ApprovePath`, `RejectPath`, `CanApprove` в `internal/api/decision_actions.go` и `internal/api/page_templates.go`.
- [x] Обновить шаблоны `internal/api/templates/proposals.html` и `internal/api/templates/proposal_detail.html` для прямого клика в согласование и inline-кнопок «Утвердить» / «Отклонить» с соблюдением строгого CSP.
- [x] Добавить автоматизированные тесты в `internal/api/proposal_detail_test.go` (прямой переход pending -> `/pages/{id}` или `/proposals/{id}#decision`, inline approve/reject с CSRF и SHA-256, защита от неверного SHA-256 и CSRF).
- [x] Выполнить проверку `go vet ./...`, `go test -race ./internal/api/...` и `ctx agent arch check`.
