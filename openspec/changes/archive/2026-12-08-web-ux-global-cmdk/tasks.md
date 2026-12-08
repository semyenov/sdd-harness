# Tasks: web-ux-global-cmdk

## Phase 1: Серверный эндпоинт глобального поиска

- [x] **1.1 Реализовать `GET /api/v1/ui/search` в `internal/api/ui_search.go` и зарегистрировать в `internal/api/server.go`**
  - Описать Huma v2 контракты `UISearchInput`, `UISearchOutput` (с заголовком `Cache-Control: no-store`), `UISearchBody`, `UISearchGroup`, `UISearchItem`.
  - Обеспечить аутентификацию через общий middleware `/api/` и явную проверку `actorFromCtx(ctx)` строго до чтения БД.
  - Реализовать сбор и регистронезависимый буквальный поиск по `pages` (с `EnforceACL: true`), `tasks`, `specs` (с исключением `revoked` материалов аналогично `specs_page.go`) и `proposals` (со ссылкой на открытую ACL-видимую decision-страницу `/p/{id}` при наличии).
  - Реализовать вычисление `next_inbox_item` через `buildUnifiedInbox(ctx, deps.Repo, actor, "mine", "", "", "", 1)` с соблюдением приоритета `L3 -> L2 -> L1` и ACL.
  - Зарегистрировать `registerUISearchRoutes(humaAPI, deps)` в `internal/api/server.go`.

## Phase 2: Обновление палитры `<dialog id="tg-cmdk">`, `g m` и стилей

- [x] **2.1 Обновить разметку подвала палитры в `internal/api/page_templates.go` и стили в `internal/api/templates/styles.css`**
  - Добавить `m` в подсказку `g i/t/p/s/e/m разделы` и обновить `placeholder` поля `#tg-cmdk-input` в `hubUIFooterHTML()`.
  - Добавить стили для `.tg-cmdk-group`, `button.tg-cmdk-item` и `.tg-cmdk-status` в `internal/api/templates/styles.css` с использованием CSS-переменных темы.

- [x] **2.2 Обновить `internal/api/templates/ui_enhance.js` для глобального поиска, `/team` (`g m`) и быстрых команд**
  - Добавить `/team` ("Команда", `g m · /team`) в `collectCmdkItems()` и `m: "/team"` в обработчик последовательности клавиш `g + <key>`.
  - Добавить быстрые команды переключения темы (`Авто`, `Светлая`, `Темная`) и перехода к следующему открытому запросу во входящих (`next_inbox_item` с fallback на `/inbox`).
  - Реализовать дебаунс-запросы к `GET /api/v1/ui/search` (с `credentials: "same-origin"`, отменой устаревших запросов через `AbortController` при новом вводе и закрытии диалога, защитой от гонок ответов и индикацией состояния загрузки/ошибки).
  - Реализовать группировку результатов по категориям (`.tg-cmdk-group`), безопасный DOM-рендеринг через `createElement`/`textContent` без `innerHTML`, валидацию относительных `href` и клавиатурную навигацию `ArrowDown`/`ArrowUp`/`Enter` по `a.tg-cmdk-item, button.tg-cmdk-item`.

## Phase 3: Тестирование и верификация

- [x] **3.1 Добавить автоматизированные тесты в `internal/api/ui_search_test.go`**
  - Покрыть каждый `Scenario:` из `specs/action-pages/spec.md`: неавторизованный `401` до БД, cookie `sdd_session` + `Cache-Control: no-store`, сгруппированный поиск по `pages`/`tasks`/`specs`/`proposals`, изоляция `restricted`-страниц в `groups` и `next_inbox_item`, скрытие `revoked`-материалов в `specs`, приоритет `L3 -> L2 -> L1` для `next_inbox_item`, а также проверки `hubUIFooterHTML`, `ui_enhance.js` и `styles.css` (`/team`, `g m`, быстрые команды, `AbortController`, отсутствие `innerHTML`).

- [x] **3.2 Выполнить полную проверку качества**
  - Запустить `go vet ./...`, `go test -race ./...` и `ctx agent spec validate` и убедиться в отсутствии ошибок и регрессий.
