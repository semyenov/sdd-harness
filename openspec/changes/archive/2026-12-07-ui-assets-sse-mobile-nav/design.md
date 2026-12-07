# Design: ui-assets-sse-mobile-nav

## Architecture

### 1. Версионированная раздача статических ассетов (`/assets/<name>.<hash>.<ext>`)

Все три статических ассета (`styles.css`, `htmx.min.js`, `ui_enhance.js`) остаются встроенными в бинарник через `//go:embed templates/*` в пакете `internal/api`.

При инициализации пакета формируется неизменяемый реестр ассетов (`uiAssetRegistry`):
- Для каждого ассета вычисляется SHA-256 от сырых байт содержимого.
- Генерируется детерминированное имя файла с 12-символьным hex-префиксом хэша:
  - `styles.<hash12>.css` (`text/css; charset=utf-8`)
  - `htmx.<hash12>.js` (`application/javascript; charset=utf-8`)
  - `ui_enhance.<hash12>.js` (`application/javascript; charset=utf-8`)
- Для каждого ассета сохраняется `etag = "\"<full-sha256>\""`, `contentType`, `body []byte`, `path = "/assets/" + filename`.

HTTP-маршрутизация (`registerStaticAssetRoutes(r chi.Router)` в `NewRouter`):
- Регистрируются `r.Get("/assets/{file}", ...)` и `r.Head("/assets/{file}", ...)` напрямую на `chi.Router` до/независимо от middleware `/api/` и без проверки `sdd_session` cookie.
- Поиск выполняется строго по ключу `chi.URLParam(req, "file")` в неизменяемой `map[string]staticAsset` (исключает path traversal и чтение файловой системы). Неизвестный файл или устаревший хэш возвращает `404 Not Found`.
- Заголовки ответа для валидного ассета:
  - `Content-Type`: точный MIME-тип ассета
  - `Cache-Control: public, max-age=31536000, immutable`
  - `ETag: "<sha256>"`
  - `X-Content-Type-Options: nosniff`
- Если заголовок запроса `If-None-Match` содержит совпадение с `ETag` (с поддержкой слабой формы `W/` и списка тегов), возвращается `304 Not Modified` без тела ответа, но с `ETag` и `Cache-Control`.

Обновление CSP и шаблонов:
- В `internal/api/action_pages.go` константа `actionPageCSP` обновляется до:
  `default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'`
- `'self'` в `style-src` и `script-src` разрешает загрузку `<link rel="stylesheet" href="/assets/styles.<hash>.css">` и `<script src="/assets/....js">` исключительно с того же origin; все внешние домены, изображения, фреймы и `base-uri` остаются заблокированы.
- Все 10 HTML-шаблонов (включая `login.html`) заменяют `<style>{{baseCSS}}</style>` на `{{baseCSSLink}}` (`<link rel="stylesheet" href="/assets/styles.<hash>.css">`).
- `hubUIFooterHTML()` заменяет инлайн `htmxJS` и `uiEnhanceJS` на:
  1. `<script src="/assets/htmx.<hash>.js"></script>`
  2. Минимальный инлайн-конфиг `<script>if(window.htmx){htmx.config.allowEval=false;htmx.config.selfRequestsOnly=true;htmx.config.includeIndicatorStyles=false;}</script>`
  3. `<script src="/assets/ui_enhance.<hash>.js"></script>`
- HTML-страницы сохраняют `Cache-Control: no-store`.

### 2. Непрерывный SSE-поток, мягкое обновление списков через `htmx.ajax` и счетчики шапки

В шаблонах списков обеспечиваются единые целевые контейнеры:
- `/inbox` -> `#inbox-list-wrap` (уже существует)
- `/events` -> `#events-list-wrap` (уже существует)
- `/tasks` -> оборачиваем список/пустое состояние в `<div id="tasks-list-wrap">...</div>`
- `/proposals` -> оборачиваем список/пустое состояние в `<div id="proposals-list-wrap">...</div>`

В `hubTopNavHTML()` ссылки счетчиков получают стабильные идентификаторы без изменения формата `data-count="..."` и текста ссылок:
- `<a id="tg-nav-inbox" href="/inbox"...>Входящие</a>`
- `<a id="tg-nav-proposals" href="/proposals"...>Предложения</a>`

Поведение SSE-клиента в `internal/api/templates/ui_enhance.js`:
- Убирается остановка потока после первого события (`notified = true` и `abortStream()` больше не вызываются при получении обычного события). Поток остается открытым и продолжает продвигать `cursor` (и ретранслировать события в `BroadcastChannel("sdd-sse-v1")`).
- Поток останавливается только при:
  - `document.visibilityState === "hidden"` или `pagehide` (с возобновлением при возвращении видимости / `pageshow`);
  - `401`/`403` (сессия истекла или отозвана -> остановка до перезагрузки/входа);
  - `409` (смена `Stream-Epoch` -> показывается баннер `#tg-sse-toast` с предложением перезагрузить страницу).
- При получении нового значимого события (`describeSSEEvent(rawData) != null`, либо сообщения из `BroadcastChannel`):
  - Определяется, является ли текущая страница списочной (`/inbox`, `/events`, `/tasks`, `/proposals`) и существует ли соответствующий контейнер (`#inbox-list-wrap`, `#events-list-wrap`, `#tasks-list-wrap`, `#proposals-list-wrap`).
  - Проверка безопасности автообновления (`canAutoSoftRefresh()`):
    - Должен быть доступен `window.htmx` и `typeof window.htmx.ajax === "function"`.
    - Текущий `document.activeElement` не должен быть редактируемым (`input`, `textarea`, `select`, `isContentEditable`) и не должен находиться внутри формы, в которой пользователь вводит текст.
    - Не должно быть открытого `<dialog open>` (например, `#tg-cmdk`) и открытого `#tg-prefs-popover:popover-open`.
  - Если автообновление безопасно на списочной странице:
    - Запускается debounced (450 ms) вызов `softRefreshList(targetSelector)`:
      - Запоминается `window.scrollY`.
      - Выполняется `htmx.ajax("GET", window.location.pathname + window.location.search, { target: targetSelector, select: targetSelector, swap: "outerHTML" })`.
      - После `htmx:afterSwap` восстанавливается позиция прокрутки (если браузер ее сместил) и синхронизируются счетчики `data-count` на `#tg-nav-inbox` и `#tg-nav-proposals` из полученного HTML-ответа (через `DOMParser` в обработчике `htmx:afterRequest`).
  - Если текущая страница детальная (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/r/{id}`) или автообновление отложено (идет ввод в форме / открыт диалог):
    - Показывается неинвазивный баннер `#tg-sse-toast` с описанием события и ссылкой `Открыть`.
    - Нажатие `#tg-sse-reload` на списочной странице при наличии `htmx` выполняет `softRefreshList(targetSelector)` и скрывает баннер (без полной перезагрузки); на детальных страницах или без HTMX выполняет `window.location.reload()`.
    - На детальных страницах для обновления бейджей счетчиков шапки без перерисовки тела страницы выполняется легкий `fetch` текущей страницы (или `/inbox`? Нет: `fetch(window.location.pathname + window.location.search, { credentials: "same-origin" })` не нужен на детальной странице, если можно дернуть `HEAD`/не тратить ресурсы -- точнее: при `softRefreshList` на списочных страницах счетчики обновляются из того же ответа без лишнего запроса; на детальных страницах счетчики обновляются при клике `#tg-sse-reload` или при следующем переходе).

### 3. Визуальный индикатор загрузки HTMX

- В `hubTopNavHTML()` внутрь `<header class="tg-topbar-wrap">` добавляется элемент `<div id="tg-htmx-bar" class="tg-htmx-bar" role="progressbar" aria-hidden="true"></div>`.
- В `styles.css`:
  - `.tg-htmx-bar` позиционируется по нижнему краю `.tg-topbar-wrap` (`position: absolute; left: 0; right: 0; bottom: 0; height: 2px; opacity: 0; pointer-events: none;`).
  - В состоянии `.tg-htmx-bar.is-loading` включается плавная CSS-анимация полосы (`opacity: 1`, `background: linear-gradient(...)` с `@keyframes tg-htmx-slide`).
  - При `@media (prefers-reduced-motion: reduce)` анимация заменяется статичной акцентной полосой без движения.
- В `ui_enhance.js`:
  - Ведется счетчик активных HTMX-запросов `htmxInFlight` (увеличение на `htmx:beforeRequest`, уменьшение до `>= 0` на `htmx:afterRequest`, `htmx:responseError`, `htmx:sendError`, `htmx:abort`).
  - При `htmxInFlight > 0` на `#tg-htmx-bar` ставится класс `is-loading` (с коротким порогом или немедленно), при `0` -- снимается.
  - Индикатор работает единообразно для всех HTMX-действий: переключение вкладок (`hx-boost`), фильтров, поиска (`hx-get`), быстрого ответа L1 (`hx-post`) и мягкого SSE-обновления (`htmx.ajax`).

### 4. Компактная мобильная sticky-шапка (`<640px`) и Logout в `#tg-prefs-popover`

Мобильная шапка (`@media (max-width: 640px)` в `styles.css`):
- `.tg-topnav`: `padding: 8px 12px; gap: 6px 10px;`
- `.tg-topnav-left`: `width: 100%; display: contents;` или двухстрочная сетка (`grid` / `flex` с `order`), где:
  - Первая строка: `.tg-brand` слева и `.tg-topnav-right` справа (компактные кнопки, `.tg-kbd` внутри `.tg-nav-action` скрыты через `display: none`).
  - Вторая строка (`order: 3; flex: 1 0 100%`): `.tg-topnav-links` в одну горизонтально прокручиваемую строку (`flex-wrap: nowrap; overflow-x: auto; scrollbar-width: none; -webkit-overflow-scrolling: touch; gap: 4px; padding-bottom: 2px;`) с `white-space: nowrap; flex-shrink: 0;` на ссылках.
- `.tg-popover` на `<640px`: `top: 52px; right: 12px; left: 12px; width: auto; max-width: 280px; margin-left: auto;`.

Кнопка Logout в `#tg-prefs-popover`:
- В `navShellView` добавляется поле `CSRFToken string`, а в `navShellOpts` -- поле `CSRFToken string` (либо `buildNavShell` принимает `sess *contracts.WebSession` / `navShellOpts{CSRFToken: ...}`).
- Чтобы не менять сигнатуру во всех местах без необходимости или сделать передачу явной и безошибочной, расширяем `navShellOpts` полем `CSRFToken string` и/или добавляем хелпер `buildNavShellForAuth(ctx, repo, res, opts...)`, который автоматически берет `res.Session.CSRFToken` (когда `res.Session != nil`) во всех HTML-хендлерах (`inbox_page.go`, `events_page.go`, `decision_actions.go`, `action_pages.go`, `review_page.go`).
- В `hubTopNavHTML()` при непустом `shell.CSRFToken` в конец `#tg-prefs-popover` добавляется блок:
  `<div class="tg-popover-actions"><button type="button" class="tg-btn secondary tg-popover-logout" data-logout data-csrf-token="...">Выйти</button></div>`
- **Важно**: элемент `<form>` НЕ используется, чтобы гарантированно сохранить инвариант `editorial_ui_test.go:382` ("answered `/p/{id}` must not contain any `<form>` element").
- В `ui_enhance.js` обработчик клика по `[data-logout]`:
  - Читает `csrf = btn.getAttribute("data-csrf-token") || ""`.
  - Блокирует повторный клик (`btn.disabled = true`).
  - Вызывает `fetch("/api/v1/auth/session", { method: "DELETE", credentials: "same-origin", headers: { "X-CSRF-Token": csrf } })`.
  - При `res.ok || res.status === 401` перенаправляет на `/inbox` (или перезагружает текущую страницу), где сервер без валидной cookie отрендерит `login.html`.
  - При ошибке восстанавливает кнопку и показывает короткий статус ошибки.

### 5. Учет существующих тестов и режимов отказа

Аудит `internal/api/editorial_ui_test.go` выявил 3 теста, которые проверяли содержимое CSS/JS непосредственно в теле HTML-страницы (из-за прежнего инлайна):
1. `TestEditorialUIProgressiveEnhancementSSEAndNoJSForms` (строка 352): проверяет `"Recovery-Version": "recovery.v1"` в HTML. После выноса скрипта тест должен проверять наличие `<script src="/assets/ui_enhance.<hash>.js">` в HTML и наличие `"Recovery-Version": "recovery.v1"` в ответе `GET /assets/ui_enhance.<hash>.js`.
2. `TestEditorialClickToCopySHAAndSpecsMaterialFallback` (строка 743): проверяет `border: 1px dashed` в HTML `/s/copy-demo`. Должен проверять ссылку `<link rel="stylesheet" href="/assets/styles.<hash>.css">` и наличие `border: 1px dashed` в ответе `GET /assets/styles.<hash>.css`.
3. `TestEditorialCopyCanonicalLinkButtons` (строки 818-821): проверяет `[data-copy-url]`, `[data-copy-label]`, `button.tg-aside-link`, `.tg-aside-link.is-copied` в HTML `/p/{id}`. Должен проверять HTML-атрибуты в ответе `/p/{id}`, JS-обработчики в `GET /assets/ui_enhance.<hash>.js` и CSS-правила в `GET /assets/styles.<hash>.css`.

Тесты, которые должны продолжать проходить без изменений контракта:
- `TestEditorialUIProgressiveEnhancementSSEAndNoJSForms` (строка 382): отсутствие `<form>` на отвеченной `/p/{id}`.
- `TestEditorialEventsPageAuthACLCategoryAndSearch` (строка 607): наличие `htmx.config.allowEval=false` в HTML.
- Все проверки `Content-Security-Policy == actionPageCSP` и `Cache-Control == no-store` на HTML-страницах (`editorial_ui_test.go`, `unified_hub_test.go`, `unified_decisions_test.go`, `action_pages_test.go`).
- `TestWebSessionCookieCSRFAndLogout` и `TestActorsEndpointRedactsTokenHashAndViewerCanLogout` в `auth_session_test.go`.

Режимы отказа и откат:
- Если JavaScript отключен или `/assets/htmx.*.js` / `ui_enhance.*.js` не загрузились: все базовые HTML-формы, ссылки, вкладки и поиск работают через стандартные GET/POST запросы (progressive enhancement).
- Если пользователь вводит текст в форме во время SSE-события: авто-swap не выполняется, ввод не сбрасывается, отображается баннер `#tg-sse-toast`.
- Если в `DELETE /api/v1/auth/session` передан неверный CSRF-токен: сервер отклоняет запрос с `403 Forbidden`, сессия не сбрасывается.
- Откат изменения полностью обратим (нет миграций БД и нет изменений схемы хранилища).

## Code Map

- `internal/api/ui_assets.go` (новый файл) -- вычисление SHA-256 имен, `uiAssetRegistry`, хелперы путей/тегов и `registerStaticAssetRoutes(r chi.Router)` (`GET`/`HEAD /assets/{file}` с `Cache-Control`, `ETag`, `304`, `404`).
- `internal/api/server.go` -- подключение `registerStaticAssetRoutes(r)` в `NewRouter` без авторизации.
- `internal/api/action_pages.go` -- обновление `actionPageCSP` (`style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'`) и передача `CSRFToken` в `buildNavShell`.
- `internal/api/page_templates.go` -- замена инлайн CSS/JS на `baseCSSLink` и внешние `<script src="/assets/...">` в `hubUIFooterHTML()`, добавление `#tg-htmx-bar`, `id="tg-nav-inbox"`/`id="tg-nav-proposals"`, поля `CSRFToken` в `navShellView` и кнопки `data-logout` в `#tg-prefs-popover`.
- `internal/api/inbox_page.go`, `internal/api/events_page.go`, `internal/api/decision_actions.go`, `internal/api/review_page.go` -- передача `CSRFToken` сессии в `buildNavShell` на всех авторизованных SSR-страницах.
- `internal/api/templates/login.html`, `inbox.html`, `events.html`, `tasks.html`, `proposals.html`, `specs.html`, `spec_detail.html`, `action_page.html`, `thread.html`, `review_page.html` -- замена `<style>{{baseCSS}}</style>` на `{{baseCSSLink}}`; добавление `#tasks-list-wrap` в `tasks.html` и `#proposals-list-wrap` в `proposals.html`.
- `internal/api/templates/ui_enhance.js` -- непрерывный SSE-поток, debounced мягкое обновление списков через `htmx.ajax` с защитой активного ввода и сохранением скролла, синхронизация `data-count` в шапке, управление индикатором `#tg-htmx-bar`, обработчик `[data-logout]` с `DELETE /api/v1/auth/session` и `X-CSRF-Token`.
- `internal/api/templates/styles.css` -- стили `.tg-htmx-bar` / `.is-loading` (с `prefers-reduced-motion`), стили `.tg-popover-actions` / `.tg-popover-logout`, компактная адаптивная sticky-шапка и popover в `@media (max-width: 640px)`.
- `internal/api/editorial_ui_test.go` -- обновление 3 проверок вынесенных ассетов + новые тесты на `/assets/...` (кэширование, ETag/304, доступ без авторизации, 404), CSP, мягкий SSE/HTMX-контракт, индикатор загрузки, мобильные CSS-правила и кнопку Logout (включая отсутствие `<form>` на отвеченной `/p/{id}`).

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- 2026-12-07 (Edge Case Hunter pass 1): `intent_gap=0, bad_spec=0, patch=4 (medium=3, low=1), defer=0, reject=0`
  - `addressed_findings`:
    1. Устранен двойной декремент `htmxInFlight` в `internal/api/templates/ui_enhance.js` (уменьшение только на `htmx:afterRequest` с `Math.max(0, htmxInFlight - 1)`).
    2. Устранена утечка флага `softRefreshPending` в `internal/api/templates/ui_enhance.js` через гарантированный сброс в `Promise.resolve(window.htmx.ajax(...)).finally(...)`.
    3. Устранена потеря SSE-уведомления в 450 ms окне debounce в `internal/api/templates/ui_enhance.js`: при отмене авто-swap из-за активного ввода/диалога вызывается `showToast(deferredInfo)` с сохраненным `pendingSoftToastInfo`.
    4. В `internal/api/ui_assets.go` добавлена поддержка нескольких строк заголовка `If-None-Match` по RFC 9110 через `strings.Join(req.Header.Values("If-None-Match"), ",")` и покрыта тестом в `internal/api/editorial_ui_test.go`.

## Verification Strategy

- Модульные и HTTP-тесты в `internal/api/editorial_ui_test.go`:
  - Проверка `GET`/`HEAD /assets/styles.<hash>.css`, `/assets/htmx.<hash>.js`, `/assets/ui_enhance.<hash>.js` без cookie `sdd_session`: `200 OK`, корректный `Content-Type`, `Cache-Control: public, max-age=31536000, immutable`, `ETag`, `X-Content-Type-Options: nosniff`.
  - Проверка `If-None-Match` с актуальным `ETag` -> `304 Not Modified`, неизвестный/искаженный путь `/assets/styles.bad.css` или `/assets/../styles.css` -> `404 Not Found`.
  - Проверка всех SSR-страниц (включая `login.html` без авторизации): наличие `<link rel="stylesheet" href="/assets/styles.<hash>.css">`, отсутствие инлайна `telegraphBaseCSS`/`htmxJS`/`uiEnhanceJS`, сохранение `Cache-Control: no-store` и обновленного `actionPageCSP` (`default-src 'none'`, `img-src 'none'`, `frame-ancestors 'none'`, `style-src 'self' 'unsafe-inline'`, `script-src 'self' 'unsafe-inline'`).
  - Проверка контейнеров мягкого SSE-обновления (`#inbox-list-wrap`, `#events-list-wrap`, `#tasks-list-wrap`, `#proposals-list-wrap`), стабильных идентификаторов счетчиков шапки (`#tg-nav-inbox`, `#tg-nav-proposals`), отсутствия остановки потока после первого события и наличия логики `htmx.ajax` + защиты активного ввода в `ui_enhance.js`.
  - Проверка наличия индикатора `#tg-htmx-bar` в шапке и соответствующих правил в `styles.css` и `ui_enhance.js`.
  - Проверка мобильных правил `@media (max-width: 640px)` в `styles.css` (горизонтальный скролл `.tg-topnav-links`, скрытие `.tg-kbd`).
  - Проверка кнопки Logout (`data-logout`, `data-csrf-token`) внутри `#tg-prefs-popover` на авторизованных страницах (включая `viewer`), отсутствия ее на `login.html`, отсутствия `<form>` на отвеченной `/p/{id}` и сквозного отзыва сессии через `DELETE /api/v1/auth/session` с `X-CSRF-Token`.
- Регрессионный прогон:
  - `go test -race ./internal/api/...`
  - `go vet ./...`
  - `go test -race ./...`
  - `ctx agent spec validate --dir . --change ui-assets-sse-mobile-nav`
