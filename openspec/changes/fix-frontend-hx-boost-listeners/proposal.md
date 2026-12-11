# Proposal: Исправление detached mainEl и document.body listeners при hx-boost во фронтенд-JS

Источник: утвержденное командное предложение `49d3c335-53ae-4f48-8ae3-1bb25a2d63a6` (`viking://resources/team/decisions/detached-mainel-document-body-listeners-hx-boost-49d3c335.md`).

## Why

Левая навигация CTX Hub (`internal/api/views/nav.templ:500`, `<nav ... aria-label="Разделы" hx-boost="true">`) выполняет клиентские переходы между разделами через HTMX `hx-boost`, заменяя содержимое `<body>` без перезагрузки документа и без повторного выполнения IIFE-бандла `ui_enhance.js` (защищенного флагом `window.__sddUIEnhanceBound`).

В текущем фронтенд-JS есть две взаимосвязанные проблемы жизненного цикла DOM при `hx-boost`:

1. **Detached `mainEl` и устаревшая область SSE (`internal/api/templates/ui/30_sse_refresh.js:4,280-299`):** ссылка `const mainEl = document.querySelector("main[data-stream-epoch]")` (и `const toast = document.getElementById("ctx-sse-toast")`) кэшируется один раз при первичной загрузке страницы. После первого же `hx-boost`-перехода исходный `<main>` отвязывается от DOM, а `resolveActiveScope()` продолжает читать `data-active-scope` у detached-узла. Кроме того, `activeScope`, `scopeKey`, `BroadcastChannel` (`sdd-sse-v1:<scopeKey>`), Web Lock (`sdd-sse-stream:<scopeKey>`) и URL подписки `/api/v1/events` вычисляются только при старте и не синхронизируются с новым `<main>` после `htmx:afterSwap` или `htmx:historyRestore`. В результате SSE-стрим и межвкладочная фильтрация могут остаться привязанными к устаревшей области репозитория/проекта или старой эпохе потока.
2. **Потеря обработчиков на `document.body` (`internal/api/templates/ui/99_boot.js:1-3`):** подписки `document.body.addEventListener("htmx:afterSwap", ...)` для `initArchPanZoom`, `initCodeCopyButtons` и `initNotificationCenter` привязаны к исходному узлу `document.body` и не подписаны на `htmx:historyRestore`. При замене `body` или восстановлении истории переходы перестают переинициализировать pan/zoom на `/architecture`, кнопки копирования в `.ctx-body pre` и центр уведомлений `#ctx-notif-center`. Дополнительно в `internal/api/templates/ui/70_notifications.js:270-280` каждый вызов `initNotificationCenter()` на новом DOM-узле регистрирует новые анонимные `document`-слушатели `click`/`keydown` без снятия предыдущих, что при корректной переинициализации после `hx-boost` приведет к утечке слушателей и ссылок на detached DOM.

## What Changes

1. **`internal/api/templates/ui/30_sse_refresh.js`:**
   - Убрать одноразовое кэширование `const mainEl` и `const toast` на уровне модуля; выполнять live-поиск актуального `document.querySelector("main[data-stream-epoch]")` и `document.getElementById("ctx-sse-toast")`.
   - Вычислять `resolveActiveScope()` из текущего `window.location.search` (`?repo=`) и живого `main[data-stream-epoch]` (`data-active-scope`), корректно обрабатывая отсутствие `<main>`.
   - Добавить функцию сверки SSE-контроллера с живым DOM (`syncSSEStreamFromDOM()`), вызываемую при старте и на событиях `document` `htmx:afterSwap` и `htmx:historyRestore`:
     - при совпадении `scopeKey` и `epoch` сохранять существующее SSE-соединение и `BroadcastChannel` без лишнего переподключения (продвигая `cursor`, если сервер отдал более новый);
     - при изменении `scopeKey` или `epoch` корректно останавливать старый стрим (`abortStream()`), увеличивать счетчик поколения потока для отбрасывания гоночных ответов, закрывать старый `BroadcastChannel`, открывать новый scoped-канал/Web Lock и перезапускать подписку с актуальными `activeScope`, `epoch` и `cursor`;
     - при отсутствии `main[data-stream-epoch]` или `#ctx-sse-toast` безопасно останавливать поток и закрывать `BroadcastChannel` без исключений.
2. **`internal/api/templates/ui/99_boot.js`:**
   - Заменить все три подписки `document.body.addEventListener("htmx:afterSwap", ...)` на подписки на `document` для обоих событий: `htmx:afterSwap` и `htmx:historyRestore` (`initArchPanZoom`, `initCodeCopyButtons`, `initNotificationCenter`).
   - Гарантировать отсутствие вызовов `document.body.addEventListener` во всех модулях `internal/api/templates/ui/*.js`.
3. **`internal/api/templates/ui/70_notifications.js`:**
   - Добавить детерминированную очистку предыдущих глобальных `document`-слушателей `click` и `keydown` (и сброс `window.__sddOnSSENotification`, если `#ctx-notif-center` отсутствует после swap) перед повторной привязкой к новому `#ctx-notif-center`, сохраняя идемпотентность (`dataset.notifBound === "1"`) при частичных swap.
4. **Автоматизированные pure-Go тесты в `internal/api/`:**
   - Добавить герметичные тесты контрактов собранного `ui_enhance.js`, модулей `30_sse_refresh.js`, `99_boot.js`, `70_notifications.js` и SSR-атрибутов `hx-boost`/`data-stream-*` для всех позитивных и негативных сценариев спецификации.

## Boundaries & Constraints

- **Always:**
  - Сохранять стек pure Go 1.26+ и два бинарника (`cmd/ctx`, `cmd/ctx-serve`) без добавления Node.js, Bun, TypeScript или Python для сервисов, UI или тестов.
  - Сохранять `hx-boost="true"` в `internal/api/views/nav.templ:500`, строгий CSP (без `unsafe-eval`, без `innerHTML`), `Recovery-Version: recovery.v1`, координацию Web Locks + `BroadcastChannel`, `swap: "morph:outerHTML"` и запрет на хранение `sdd_session`/`_csrf` в JS.
  - Оставаться строго в пределах C3-компонента `api` (`internal/api/templates/ui/`, `internal/api/*_test.go`).
  - Держать размер каждого JS-модуля `< 1000` строк (инвариант `TestUIEnhanceJSBundleAssembly`).
- **Ask First:**
  - Изменение серверного протокола `/api/v1/events` (`recovery.v1`), контрактов Huma v2 API, политик CSP или отключение `hx-boost` в `nav.templ`.
- **Never:**
  - Использовать `innerHTML`, `eval`, inline `style=""` в шаблонах или хранить токены сессии/CSRF в клиентском JS.
  - Логировать сырые PII, учетные данные или токены.
  - Менять контракт изоляции личных источников или обходить governance-слой OpenViking.

## Non-Goals

- Переход на SPA-фреймворк, внедрение Node.js/сборщиков или добавление внешнего браузерного рантайма в CI.
- Изменение серверной логики фильтрации SSE в `GET /api/v1/events`, схемы PostgreSQL 17, `sqlc` или REST/MCP API.
- Редизайн боковой навигации `nav.templ`, уведомлений, диаграмм `/architecture` или системы карточек.
- Изменение `00_core.js` проверки хэшей статических ассетов при `htmx:beforeSwap` (она остается без изменений и продолжает выполнять полную перезагрузку при смене хэшей бандла).
