# Design: Исправление detached mainEl и document.body listeners при hx-boost во фронтенд-JS

## Архитектура и жизненный цикл при `hx-boost`

Бандл `internal/api/templates/ui_enhance.js` собирается детерминированно в `internal/api/ui_assets.go` путем конкатенации модулей `00_core.js` .. `99_boot.js` внутри одной IIFE (`(function() { ... })();`), защищенной глобальным флагом `window.__sddUIEnhanceBound`.

При клике по разделам в левом сайдбаре (`internal/api/views/nav.templ:500`, `<nav ... aria-label="Разделы" hx-boost="true">`):
- HTMX перехватывает навигацию, загружает целевой HTML и обновляет `<body>` (а при переходах Назад/Вперед по истории браузера восстанавливает снимок и генерирует `htmx:historyRestore`).
- `<head>` и уже загруженный `ui_enhance.<hash>.js` сохраняются (если хэши `styles.*.css` и `ui_enhance.*.js` не изменились; при изменении хэшей `00_core.js` на `htmx:beforeSwap` отменяет swap и делает `window.location.assign`).
- Исходный узел `<main class="ctx-shell" data-stream-epoch="..." data-stream-cursor="..." data-active-scope="...">`, исходный `#ctx-sse-toast` и исходный `#ctx-notif-center` отвязываются от DOM и заменяются новыми узлами.

### 1. Live DOM lookup и reconciliation SSE-потока (`internal/api/templates/ui/30_sse_refresh.js`)

Вместо одноразового `const mainEl = document.querySelector("main[data-stream-epoch]")` и `const toast = document.getElementById("ctx-sse-toast")` вводится live-доступ к DOM и явная функция сверки состояния `syncSSEStreamFromDOM()`:

- **Live lookup helpers:**
  - `getStreamMainEl()` -> `document.querySelector("main[data-stream-epoch]")`
  - `getSSEToastEl()` -> `document.getElementById("ctx-sse-toast")`
  - `resolveActiveScope()`:
    1. Проверяет `new URLSearchParams(window.location.search || "")`: если присутствует `?repo=`, нормализует `trim().toLowerCase()`, возвращая `""` для `"all"`.
    2. Иначе читает `data-active-scope` у **живого** `getStreamMainEl()` (при отсутствии узла безопасно возвращает `""`), нормализуя `"all"` в `""`.
- **Мутабельное состояние контроллера (внутри проверки `typeof fetch === "function" && typeof ReadableStream !== "undefined"`):**
  - `epoch` (`string`), `cursor` (`number`), `activeScope` (`string`), `scopeKey` (`string`, `"all"` если `activeScope === ""`).
  - `bc` (`BroadcastChannel | null`), `streamGeneration` (`number`, монотонный счетчик поколений), `backoffMs`, `streamHalted`, `epochMismatch`, `paused`, `activeCtrl`, `retryTimer`, `streamRunning`, `initialized` (`boolean`).
- **Очистка ресурсов:**
  - `closeBroadcastChannel()`: безопасно вызывает `bc.close()` в `try/catch` и сбрасывает `bc = null`.
  - `openBroadcastChannel(nextScopeKey)`: закрывает предыдущий канал, затем при `typeof BroadcastChannel === "function"` создает `new BroadcastChannel("sdd-sse-v1:" + nextScopeKey)` и подписывает обработчик сообщений (с фильтрацией `if (msg.scope && msg.scope !== scopeKey) return;` и проверкой `epoch`/`cursor`).
  - `abortStream()`: очищает `retryTimer`, вызывает `activeCtrl.abort()` и сбрасывает `activeCtrl = null`, `streamRunning = false`.
- **Логика `syncSSEStreamFromDOM()` (вызывается на старте, на `document` `htmx:afterSwap` и на `document` `htmx:historyRestore`):**
  1. Получает `liveMain = getStreamMainEl()` и `liveToast = getSSEToastEl()`.
  2. **Отсутствие целевых узлов (негативный кейс -- страница входа или standalone error page):**
     - Если `!liveMain || !liveToast`: увеличивает `streamGeneration`, вызывает `abortStream()` и `closeBroadcastChannel()`, сбрасывает `epoch = ""`, `activeScope = ""`, `scopeKey = "all"`, `initialized = false` и завершает работу без ошибок.
  3. Считывает `nextEpoch = liveMain.getAttribute("data-stream-epoch") || ""`, `rawCursor = parseInt(liveMain.getAttribute("data-stream-cursor") || "0", 10)` (`nextCursor = Number.isNaN(rawCursor) || rawCursor < 0 ? 0 : rawCursor`), `nextScope = resolveActiveScope()`, `nextScopeKey = nextScope || "all"`.
  4. **Неизменный `scopeKey` и `epoch` (обычная навигация внутри одного скоупа или частичный swap списка):**
     - Если `initialized && nextScopeKey === scopeKey && nextEpoch === epoch`:
       - Если `nextCursor > cursor`, обновляет `cursor = nextCursor`.
       - НЕ перезапускает SSE-поток, НЕ пересоздает `BroadcastChannel` и НЕ сбрасывает `streamHalted` (например, после `401`/`403` на той же странице).
       - Если поток не остановлен, не на паузе, не запущен и нет запланированного таймера, вызывает `scheduleStart(150)`.
       - Возвращается.
  5. **Первый старт или смена `scopeKey` / `epoch` (переход в другой репозиторий/проект, возврат к `all`, восстановление истории с другим скоупом или новая эпоха после перезапуска сервера):**
     - Увеличивает `streamGeneration += 1`.
     - Вызывает `abortStream()` и `closeBroadcastChannel()`.
     - Обновляет `activeScope = nextScope`, `scopeKey = nextScopeKey`, `epoch = nextEpoch`, `cursor = nextCursor`, `backoffMs = 2000`, `epochMismatch = false`, `streamHalted = false`, `initialized = true`.
     - Если `epoch` непустой, открывает `openBroadcastChannel(scopeKey)` и при `!paused` вызывает `scheduleStart(150)`.
- **Защита от гонок поколений (`streamGeneration`):**
  - `startAsLeader(gen)` и `runStreamOnce(gen)` захватывают `gen = streamGeneration`.
  - После каждого `await` (получение Web Lock `navigator.locks.request("sdd-sse-stream:" + lockedScopeKey, ...)`, завершение `fetch`, чтение чанков `reader.read()`, блок `finally` и планирование `scheduleStart(wait)`) проверяется `if (gen !== streamGeneration) return;`.
  - Если за время ожидания произошел `hx-boost`-переход с изменением скоупа, устаревший поток не мутирует новый `cursor`, не вызывает `notifyUpdate`, не выставляет `streamHalted`/`epochMismatch` и не ставит повторный таймер.

### 2. Перенос подписок `htmx:afterSwap` и `htmx:historyRestore` на `document` (`internal/api/templates/ui/99_boot.js`)

В `internal/api/templates/ui/99_boot.js`:
- Все вызовы `document.body.addEventListener(...)` удаляются.
- Вместо них регистрируются обработчики на `document` для обоих событий HTMX-навигации:
  ```js
  function reinitBootWidgets() {
    initArchPanZoom();
    initCodeCopyButtons();
    initNotificationCenter();
  }
  document.addEventListener("htmx:afterSwap", reinitBootWidgets);
  document.addEventListener("htmx:historyRestore", reinitBootWidgets);
  ```
- При первичной загрузке сохраняется существующий порядок инициализации (`initTooltips()`, `initCodeCopyButtons()`, `initArchPanZoom()`, `initDocTabs()`, `initTocScrollspy()`, `initThreadComposer()`, `initInlineAnnotations()`, `initActionDock()`, `initDecisionReceiptFocus()`, `initNotificationCenter()`).
- Идемпотентность существующих виджетов:
  - `initArchPanZoom()` проверяет `svg.dataset.panZoomInit === "1"` и `typeof window.svgPanZoom === "function"`.
  - `initCodeCopyButtons()` проверяет `pre.dataset.copyBound === "1"`.

### 3. Предотвращение утечки `document`-слушателей в центре уведомлений (`internal/api/templates/ui/70_notifications.js`)

В `internal/api/templates/ui/70_notifications.js`:
- В области видимости модуля хранятся ссылки на текущие глобальные слушатели (`notifDocClickHandler`, `notifDocKeydownHandler`) и вспомогательная функция `cleanupNotificationCenterListeners()`:
  - снимает `document.removeEventListener("click", notifDocClickHandler)` и `document.removeEventListener("keydown", notifDocKeydownHandler)` (если были назначены) и обнуляет ссылки.
- В `initNotificationCenter()`:
  1. `const rootEl = document.getElementById("ctx-notif-center");`
  2. Если `!rootEl`: вызывает `cleanupNotificationCenterListeners()`, сбрасывает `window.__sddOnSSENotification = null` и выходит (безопасная обработка страниц без хедера уведомлений).
  3. Если `rootEl.dataset.notifBound === "1"`: выходит без изменений (частичный swap оставил текущий `#ctx-notif-center` в DOM -- слушатели не пересоздаются).
  4. Перед привязкой нового `rootEl` вызывает `cleanupNotificationCenterListeners()`, затем помечает `rootEl.dataset.notifBound = "1"` и сохраняет новые `notifDocClickHandler` / `notifDocKeydownHandler` при регистрации на `document`.
  5. Внутри `window.__sddOnSSENotification` дополнительно проверяет `if (!rootEl.isConnected) return;` перед сетевым запросом и обновлением DOM.

## Владение данными и контракты (Wire / HTTP / MCP)

- **Владение данными:**
  - Сервер (`internal/api/views/layout.templ`, `internal/api/views/types.go:mainStreamAttrs`) остается единственным источником истины для `data-stream-epoch`, `data-stream-cursor` и `data-active-scope` на `<main>`, а также `data-csrf-token` и `data-initial-unread` на `#ctx-notif-center`.
  - Клиентский JS (`ui_enhance.js`) владеет только эфемерным состоянием браузерной вкладки (активный `AbortController`, локальный `cursor`, экземпляр `BroadcastChannel`, UI-состояние открытия выпадающего списка уведомлений).
- **Wire / HTTP / MCP контракты:**
  - HTTP-маршруты `/api/v1/events`, `/api/v1/ui/notifications`, `/assets/ui_enhance.<hash>.js`, заголовки `Recovery-Version: recovery.v1`, `Stream-Epoch`, `Last-Event-ID`, а также все MCP-инструменты и OpenAPI-схемы остаются без изменений.
  - Существующие строковые и поведенческие контракты, проверяемые в `internal/api/strict_sse_ui_repo_isolation_test.go`, `internal/api/editorial_ui_test.go`, `internal/api/ui_token_bridge_nav_test.go`, `internal/api/ui_assets_test.go`, `internal/api/ui_notifications_test.go` и `internal/api/templ_ssr_test.go`, полностью сохраняются:
    - `new BroadcastChannel("sdd-sse-v1:" + scopeKey)`
    - `navigator.locks.request("sdd-sse-stream:" + scopeKey`
    - `"/api/v1/events?repo=" + encodeURIComponent(activeScope)`
    - `if (msg.scope && msg.scope !== scopeKey) return;`
    - `swap: "morph:outerHTML"`
    - `curEl.replaceChildren(...importedNavChildren)`
    - `aria-label="Разделы" hx-boost="true"` в `internal/api/views/nav.templ:500`.

## Границы безопасности и архитектура C3

- **CSP и XSS:** `ui_enhance.js` не использует `innerHTML`, `eval` или inline-обработчики; все обновления DOM выполняются через `textContent`, `createElement` и `replaceChildren`/`importNode`.
- **Секреты и PII:** клиентский JS не читает и не сохраняет `sdd_session` или `_csrf` в `localStorage`/`sessionStorage`; CSRF-токен для уведомлений по-прежнему читается только из живого DOM-атрибута `data-csrf-token` для same-origin `POST`.
- **Граница OpenViking AGPL-3.0:** изменение затрагивает только клиентский JS веб-интерфейса `ctx-serve`; OpenViking остается немодифицированным внешним контейнером с доступом только по HTTP/MCP, запись в `viking://resources/` по-прежнему выполняется исключительно через governance-слой `ctx-serve`.
- **Соответствие `openspec/architecture.yaml` (C3):** все изменяемые файлы находятся внутри одного C3-компонента `api` (`internal/api/templates/ui/*.js` и `internal/api/*_test.go`), новые межпакетные зависимости не добавляются (`ctx agent arch check --dir .` проходит без изменений графа импортов).

## Поведение при ошибках и граничных случаях

| Ситуация | Ожидаемое поведение |
| --- | --- |
| `hx-boost` переход меняет `?repo=` или `data-active-scope` | `syncSSEStreamFromDOM()` останавливает старый стрим, закрывает старый `BroadcastChannel`, открывает новый scoped-канал и переподключает `/api/v1/events?repo=...` |
| `hx-boost` переход в пределах того же скоупа и эпохи | Соединение SSE и `BroadcastChannel` сохраняются без разрыва; `cursor` продвигается вперед, если в DOM пришел более новый курсор |
| `htmx:historyRestore` (Назад/Вперед в браузере) | Запускаются и `syncSSEStreamFromDOM()`, и `reinitBootWidgets()` (`initArchPanZoom`, `initCodeCopyButtons`, `initNotificationCenter`) |
| Swap на страницу без `main[data-stream-epoch]` или `#ctx-sse-toast` | Активный SSE-поток прерывается, `BroadcastChannel` закрывается, исключения не выбрасываются |
| Завершение устаревшего `fetch` или `navigator.locks` после смены скоупа | Проверка `gen !== streamGeneration` отбрасывает устаревшие данные и не запускает retry для старого скоупа |
| Отсутствие `BroadcastChannel` или `navigator.locks` в среде браузера | `openBroadcastChannel` безопасно оставляет `bc = null`; `startAsLeader` вызывает `runStreamOnce` напрямую |
| Повторные `hx-boost`-переходы для `#ctx-notif-center` | Старые `document` `click`/`keydown` слушатели снимаются перед привязкой нового DOM-узла; частичный swap с неизменным `data-notif-bound="1"` не пересоздает слушатели |
| HTTP `401`/`403` на SSE | `streamHalted = true` останавливает поток; частичный swap на той же странице не сбрасывает `streamHalted`, тогда как навигация со сменой эпохи/скоупа переинициализирует поток |

## Карта файлов

| Файл | Назначение изменения |
| --- | --- |
| `internal/api/templates/ui/30_sse_refresh.js` | Устранение кэшированного `mainEl`/`toast`, live lookup в `resolveActiveScope()`, `syncSSEStreamFromDOM()` на `htmx:afterSwap`/`htmx:historyRestore`, переоткрытие `BroadcastChannel` и `streamGeneration` |
| `internal/api/templates/ui/99_boot.js` | Перенос `htmx:afterSwap` на `document`, добавление `htmx:historyRestore` для `initArchPanZoom`, `initCodeCopyButtons`, `initNotificationCenter` |
| `internal/api/templates/ui/70_notifications.js` | Очистка предыдущих `document` `click`/`keydown` слушателей при перепривязке/удалении `#ctx-notif-center` |
| `internal/api/views/nav.templ` | Без изменений (контекст: сохраняется `hx-boost="true"` на строке 500, покрывается SSR-тестом) |
| `internal/api/hx_boost_listeners_test.go` | Новые герметичные pure-Go тесты для всех позитивных и негативных сценариев спецификации |
