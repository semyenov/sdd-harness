# Tasks: web-ui-copy-link-sha

- [x] 1. Обновить `internal/api/templates/ui_enhance.js`: добавить делегированный обработчик `[data-copy-url]` (разрешение канонического пути относительно `window.location.origin` с fallback на `window.location.href`) и поддержку `[data-copy-label]` в `copyText`.
- [x] 2. Обновить `internal/api/templates/styles.css`: добавить стили для `button.tg-aside-link` (сброс границы, полная ширина, курсор, шрифт) и состояние `.tg-aside-link.is-copied`.
- [x] 3. Обновить `internal/api/templates/action_page.html`: добавить кнопку «Скопировать ссылку» с `data-copy-url="/p/{{.ID}}"` и `data-copy-label` в блок `.tg-aside-actions`, сохранив существующие `.tg-copyable` элементы для SHA-256.
- [x] 4. Обновить `internal/api/templates/spec_detail.html`: отображать блок `.tg-aside-actions` всегда с кнопкой «Скопировать ссылку» (`data-copy-url="/s/{{.Slug}}"` и `data-copy-label`), сохранив условный рендер формы утверждения при `.CanOpenDecision` и существующие `.tg-copyable` элементы для slug и SHA-256.
- [x] 5. Добавить и обновить тесты в `internal/api/editorial_ui_test.go`, проверяющие наличие `data-copy-url="/p/<id>"` на `/p/{id}`, `data-copy-url="/s/<slug>"` на `/s/{slug}` (в том числе при `CanOpenDecision=false`), сохранение `.tg-copyable` SHA-256 и присутствие обработчика `data-copy-url` в встроенном `ui_enhance.js`; выполнить `ctx agent check`.
