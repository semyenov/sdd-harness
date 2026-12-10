# Tasks: Keyboard-first режим триажа и сплит-превью в `/inbox`

## 1. Серверная часть и шаблоны (`/inbox` и превью)

- [x] 1.1 Добавить в `internal/api/templates/inbox.html` контейнер `#inbox-triage-layout`, атрибуты `data-inbox-item`, `data-inbox-url`, `data-inbox-type` на все карточки (`ActionItems`, `BackgroundItems`, `Items`), кнопку переключения превью (`data-inbox-preview-trigger`), панель `<aside id="inbox-split-preview">` вне `#inbox-list-wrap` и диалог шпаргалки `<dialog id="inbox-kbd-help">` с кнопкой `?`.
- [x] 1.2 Добавить разметку `data-triage-action="approve"` / `data-triage-action="revise"` на быстрые кнопки решений в `inbox.html` (и в фрагменте превью) для детерминированного фокуса по `a`/`r`.
- [x] 1.3 Реализовать в `internal/api/inbox_page.go` маршрут `GET /inbox/preview` (с проверкой `authenticateHTTPRequest` и прав доступа), возвращающий компактный HTML-фрагмент выбранной карточки (`action_page`, `review`, `handoff`, `thread`) с формой решения и корректным `return_to`.
- [x] 1.4 Добавить стили сплит-лейаута, подсветки активной карточки `.is-kbd-focus` и модальной шпаргалки `#inbox-kbd-help` в `internal/api/templates/styles.css` (включая адаптивное поведение на `< 1024px`).

## 2. Клавиатурная навигация и сплит-превью (`ui_enhance.js`)

- [x] 2.1 Обновить клавиатурную навигацию в `internal/api/templates/ui_enhance.js`: поддержать `[data-inbox-item]` на `/inbox` для `j`/`k` и `Enter` (сохранив обратную совместимость с `.tg-mail-list > .tg-mail-item` на других страницах).
- [x] 2.2 Реализовать контроллер сплит-превью (`p`, клик по `data-inbox-preview-trigger`, автообновление при `j`/`k`, отмена устаревших запросов через `AbortController`, состояния загрузки/ошибки, `htmx.process`).
- [x] 2.3 Реализовать быстрый фокус на решение по `a` и `r` (в карточке или в превью, с открытием превью при необходимости, без автоматического сабмита).
- [x] 2.4 Реализовать шпаргалку горячих клавиш по `?` (`#inbox-kbd-help`) и приоритетное закрытие по `Escape`.
- [x] 2.5 Убедиться, что однобуквенные хоткеи полностью отключены при фокусе в `input`, `textarea`, `select`, `contenteditable` и при открытых диалогах.
- [x] 2.6 Синхронизировать `activeInboxID` и открытое превью с SSE `softRefreshList("#inbox-list-wrap")` и `htmx:afterSwap`.

## 3. Тестирование и верификация

- [x] 3.1 Написать автотесты в `internal/api/inbox_page_test.go` на разметку `/inbox` (атрибуты триажа, панель превью, диалог шпаргалки) и на `GET /inbox/preview` (доступ, ошибки, рендер по типам элементов).
- [x] 3.2 Покрыть тестами сценарии OpenSpec (`j`/`k`, `Enter`, `p`, `a`/`r`, `?`, игнорирование в `input`/`textarea`, сохранение состояния при SSE soft-refresh).
- [x] 3.3 Выполнить полную проверку: `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
