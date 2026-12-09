# Tasks: improve-ctrl-k-palette

- [x] 1. Обновить стили палитры `Ctrl+K` в `internal/api/templates/styles.css` (`.tg-cmdk-main`, `.tg-cmdk-title`, `.tg-cmdk-subtitle`, `.tg-cmdk-meta` с ellipsis, `.tg-cmdk-mark`, акцентный `.is-active`, размеры диалога).
- [x] 2. Обновить рендер и навигацию палитры в `internal/api/templates/ui_enhance.js` (двухстрочный `subtitle` для длинных описаний, безопасная DOM-подсветка совпадений, `mouseenter` синхронизация, `Ctrl+N`/`Ctrl+P`, сброс `scrollTop = 0`).
- [x] 3. Обновить `.tg-cmdk-foot` в `internal/api/views/layout.templ` и перегенерировать `internal/api/views/layout_templ.go`.
- [x] 4. Добавить/обновить тесты в `internal/api/` и прогнать `ctx agent check --dir <wt>` и `ctx agent arch check --dir <wt>`.
