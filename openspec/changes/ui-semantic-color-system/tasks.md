# Tasks: ui-semantic-color-system

- [x] 1. Заполнить OpenSpec (`proposal.md`, `design.md`, `tasks.md`, `specs/web-ui-and-design-system/spec.md`) и провалидировать спецификацию
- [x] 2. Выровнять бейджи, статусы, точки и индикаторы в `internal/api/templates/{inbox.html,thread.html,action_page.html,proposals.html,proposal_detail.html,events.html,spec_detail.html}`
- [x] 3. Выровнять бейджи, статусы, точки и индикаторы в `internal/api/views/{tasks.templ,agents.templ,specs.templ,team.templ,nav.templ}` и перегенерировать `*_templ.go` и `styles.css`
- [x] 4. Проверить CSP, прогнать `go vet ./...`, `go test -race ./internal/api/...` и `ctx agent arch check`
