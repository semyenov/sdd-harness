# Tasks: Исправление Ctrl+K и мобильного оглавления (`fix-cmdk-open-reference-error`)

- [x] 1. Добавить `cmdkList` в деструктуризацию `getCmdkEls()` в `openCmdk()` (`internal/api/templates/ui_enhance.js`).
- [x] 2. Убрать переопределение `display: grid` у `.tg-toc-mobile` на десктопе в `internal/api/templates/styles.css`, чтобы `details.tg-toc-mobile` скрывался на десктопе и показывался только в mobile `@media`.
- [x] 3. Добавить регрессионный тест `internal/api/cmdk_open_test.go` и прогнать `go test -race ./internal/api/...`, `ctx agent spec validate` и `ctx agent arch check`.
