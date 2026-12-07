# Tasks: ui-assets-sse-mobile-nav

## Phase 1: Версионированные статические ассеты и CSP

- [x] **1.1 Реализовать реестр и HTTP-хендлер `/assets/<name>.<hash>.<ext>`**
  - Создать `internal/api/ui_assets.go`: вычисление SHA-256 имен для `styles.css`, `htmx.min.js`, `ui_enhance.js` из `templateFS`, заголовки `Cache-Control: public, max-age=31536000, immutable`, `ETag`, `X-Content-Type-Options: nosniff`, обработка `GET`/`HEAD`, `If-None-Match` -> `304 Not Modified` и `404 Not Found` для неизвестных имен.
  - Зарегистрировать `registerStaticAssetRoutes(r)` в `internal/api/server.go` (`NewRouter`) без требования cookie-авторизации.
- [x] **1.2 Обновить CSP и перевести все HTML-шаблоны на внешние версионированные ассеты**
  - Обновить `actionPageCSP` в `internal/api/action_pages.go` (`style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'`), сохранив `default-src 'none'`, `img-src 'none'`, `frame-ancestors 'none'`, `base-uri 'none'`, `connect-src 'self'`, `form-action 'self'`.
  - В `internal/api/page_templates.go` добавить `baseCSSLink`, перевести `hubUIFooterHTML()` на `<script src="/assets/htmx.<hash>.js">` и `<script src="/assets/ui_enhance.<hash>.js">` с сохранением короткого конфига `htmx.config.allowEval=false;htmx.config.selfRequestsOnly=true;htmx.config.includeIndicatorStyles=false;`.
  - Заменить `<style>{{baseCSS}}</style>` на `{{baseCSSLink}}` во всех 10 шаблонах в `internal/api/templates/` (включая `login.html`).

## Phase 2: Мягкое SSE-обновление через HTMX и индикатор загрузки

- [x] **2.1 Добавить стабильные контейнеры списков, счетчиков шапки и полосу прогресса HTMX**
  - В `internal/api/templates/tasks.html` и `internal/api/templates/proposals.html` обернуть блок списка/пустого состояния в `#tasks-list-wrap` и `#proposals-list-wrap` (по аналогии с `#inbox-list-wrap` и `#events-list-wrap`).
  - В `internal/api/page_templates.go` (`hubTopNavHTML`) добавить `#tg-htmx-bar` в `.tg-topbar-wrap` и стабильные `id="tg-nav-inbox"` / `id="tg-nav-proposals"` на ссылки навигации без изменения формата `data-count`.
- [x] **2.2 Реализовать непрерывный SSE-поток, мягкое обновление списков и индикатор HTMX в `ui_enhance.js`**
  - Убрать остановку SSE-потока после первого события в `internal/api/templates/ui_enhance.js` (сохранив паузу на `hidden`/`pagehide` и остановку на `401`/`403`).
  - Реализовать debounced мягкое обновление `#inbox-list-wrap`, `#events-list-wrap`, `#tasks-list-wrap`, `#proposals-list-wrap` через `htmx.ajax` с сохранением позиции скролла и пропуском авто-swap при активном вводе в форме или открытом `<dialog>`/`.tg-popover` (в этом случае показывается `#tg-sse-toast`).
  - Добавить синхронизацию атрибутов `data-count` на `#tg-nav-inbox` и `#tg-nav-proposals` из HTML-ответа мягкого обновления.
  - Перевести кнопку `#tg-sse-reload` на мягкое обновление на списочных страницах (с fallback на `window.location.reload()`).
  - Добавить счетчик активных HTMX-запросов (`htmx:beforeRequest`, `htmx:afterRequest`, `htmx:responseError`, `htmx:sendError`, `htmx:abort`) для переключения `.is-loading` на `#tg-htmx-bar`.

## Phase 3: Мобильная навигация (`<640px`) и Logout в `#tg-prefs-popover`

- [x] **3.1 Передать CSRF-токен сессии в `navShellView` и добавить кнопку Logout в `#tg-prefs-popover`**
  - Добавить поле `CSRFToken` в `navShellView` / `navShellOpts` в `internal/api/page_templates.go` и прокинуть `res.Session.CSRFToken` во всех HTML-хендлерах (`internal/api/inbox_page.go`, `events_page.go`, `decision_actions.go`, `action_pages.go`, `review_page.go`).
  - Добавить кнопку `<button type="button" class="tg-btn secondary tg-popover-logout" data-logout data-csrf-token="...">Выйти</button>` в `#tg-prefs-popover` без тега `<form>`.
  - Добавить обработчик `[data-logout]` в `internal/api/templates/ui_enhance.js`, вызывающий `DELETE /api/v1/auth/session` с `X-CSRF-Token` и перенаправляющий на форму входа.
- [x] **3.2 Обновить CSS для индикатора загрузки, Logout и компактной шапки `<640px`**
  - Добавить в `internal/api/templates/styles.css` стили `.tg-htmx-bar`, `.tg-htmx-bar.is-loading` (с `@media (prefers-reduced-motion: reduce)`), `.tg-popover-actions` и `.tg-popover-logout`.
  - Доработать `@media (max-width: 640px)` в `internal/api/templates/styles.css`: компактная sticky-шапка, однострочная горизонтально прокручиваемая лента `.tg-topnav-links`, скрытие `.tg-kbd`, адаптивное позиционирование `.tg-popover`.

## Phase 4: Тесты и верификация

- [x] **4.1 Обновить существующие тесты и добавить тесты новых сценариев в `internal/api/editorial_ui_test.go`**
  - Обновить проверки вынесенных CSS/JS в `TestEditorialUIProgressiveEnhancementSSEAndNoJSForms`, `TestEditorialClickToCopySHAAndSpecsMaterialFallback` и `TestEditorialCopyCanonicalLinkButtons` на проверку версионированных `/assets/...` ответов.
  - Добавить тесты для всех сценариев OpenSpec: публичный доступ к `/assets/...` (включая `login.html`), заголовки кэширования, `ETag`/`304`, `404` для неверных путей, CSP и `no-store` на HTML, контейнеры мягкого SSE-обновления и индикатор `#tg-htmx-bar`, мобильные CSS-правила `<640px`, кнопка Logout без `<form>` на отвеченной `/p/{id}` и отзыв сессии через `DELETE /api/v1/auth/session` (включая роль `viewer`).
- [x] **4.2 Прогнать полную верификацию**
  - Выполнить `go vet ./...`, `go test -race ./internal/api/...`, `go test -race ./...` и `ctx agent spec validate --dir . --change ui-assets-sse-mobile-nav`.
