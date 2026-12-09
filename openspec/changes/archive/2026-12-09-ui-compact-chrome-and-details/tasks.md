# Tasks: ui-compact-chrome-and-details

- [x] 1. Обновить `internal/api/templates/styles.css` (компактный навбар `42px`, компактный `.tg-page-head`, уплотненный `.tg-ucard`, `32px` тулбары/поиск, empty states, поповеры/`Cmd+K`, а также стили `.tg-aside-card`/`.tg-aside-head`, `.tg-msg`, `.tg-doc-tabs`, `.tg-opt`, `.tg-team-*`) и синхронизировать замененные CSS-метрики в `internal/api/editorial_ui_test.go`.
- [x] 2. Добавить автотест `internal/api/compact_chrome_test.go` на компактный хром, уплотненный `.tg-ucard`, `32px` тулбары и empty states.
- [x] 3. Перевести детальные шаблоны `thread.html`, `action_page.html`, `review_page.html`, `spec_detail.html` и `team.html` на единые структурированные пояса (`.tg-aside-head`/`.tg-aside-body`, `.tg-ucard` для `#task-active-agent`/`.tg-doc-card`/`.tg-team-add-panel`, 2/3-поясные `.tg-msg`).
- [x] 4. Добавить автотест `internal/api/detail_ui_polish_test.go` на детальные страницы (`/t/{id}`, `/p/{id}`, `/r/{id}`, `/s/{slug}`) и `/team`.
- [x] 5. Прогнать `go vet ./...`, `go test -race ./internal/api/...`, `ctx agent arch check` и `ctx agent spec validate`.
