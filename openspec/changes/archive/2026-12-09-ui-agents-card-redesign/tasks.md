# Tasks: ui-agents-card-redesign

- [x] 1. Очистить сырой inline-Markdown в `TaskTitle` карточек `/agents` (`internal/api/agents_page.go`).
- [x] 2. Обновить разметку 3-зонной карточки в `internal/api/views/agents.templ` и сгенерировать `internal/api/views/agents_templ.go` через `templ generate`.
- [x] 3. Обновить стили `.tg-agent-card`, технической полосы, прогресса, разделенного футера `.tg-btn-ghost-danger` и `inline-flex`/`gap` кнопок `.tg-btn` в `internal/api/templates/styles.css`.
- [x] 4. Добавить и обновить автоматические тесты в `internal/api/agents_page_test.go` и `internal/api/web_ui_visual_audit_test.go` на все сценарии спецификации.
- [x] 5. Прогнать `go vet ./...`, `go test -race ./internal/api/...`, `ctx agent arch check` и `ctx agent spec validate`.
