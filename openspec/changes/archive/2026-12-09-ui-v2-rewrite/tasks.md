# Tasks: Полное переписывание Web UI (`ui-v2-rewrite`)

- [x] 1. Установить/настроить инструменты (`templ` CLI, standalone `tailwindcss` v4, vendored `alpine.csp.min.js`), добавить `make css` в `Makefile` и зарегистрировать `alpine` в `internal/api/ui_assets.go`.
- [x] 2. Создать `internal/api/ui/input.css` (теплый stone + терракотовый акцент + оливковый `--ok`, light/dark, markdown prose) и базовые компоненты + `BaseLayout` с фиксированным левым Sidebar и `max-w-5xl` контейнером в `internal/api/views/{layout,components}.templ`.
- [x] 3. Переписать списковые страницы на `templ` + плотный GitHub-стиль (`inbox`, `tasks`, `proposals`, `specs`, `agents`, `architecture`, `events`, `team`, `login`).
- [x] 4. Переписать детальные страницы на `templ` (`action_page`, `review_page`, `spec_detail`, `thread`) и перевести хендлеры `internal/api/` с `html/template` на `views.*.Render`.
- [x] 5. Переписать `internal/api/templates/ui_enhance.js` (компактный Alpine CSP + SSE + `⌘K` + `time[data-utc]`) и удалить устаревшие `internal/api/templates/*.html`.
- [x] 6. Собрать `make css`, перегенерировать `*_templ.go`, обновить UI-тесты и прогнать `make check` + `ctx agent arch check --dir .`.
