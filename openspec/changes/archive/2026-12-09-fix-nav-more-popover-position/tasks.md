# Tasks: fix-nav-more-popover-position

- [x] **1.1 Добавить CSS anchor-позиционирование в `internal/api/templates/styles.css`** -- привязать `.tg-nav-more-btn` и `.tg-popover.tg-nav-more-menu` к `--tg-nav-more` без изменения `#tg-prefs-popover`.
- [x] **1.2 Добавить кросс-браузерное позиционирование `positionNavMore()` в `internal/api/templates/ui_enhance.js`** -- позиционировать `#tg-more-popover` под `#tg-nav-more-btn` на `beforetoggle`/`toggle` и `resize` с clamping в пределах viewport.
- [x] **1.3 Добавить автотест в `internal/api/simplify_web_ui_test.go` и прогнать `go vet` + `go test -race ./internal/api/...`** -- подтвердить наличие CSS/JS привязки и сохранность всех существующих UI-тестов.
