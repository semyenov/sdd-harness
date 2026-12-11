# Tasks: Исправление detached mainEl и document.body listeners при hx-boost во фронтенд-JS

## Вертикальные срезы реализации

- [x] 1. **Устранение detached `mainEl` и reconciliation SSE при `hx-boost` (`internal/api/templates/ui/30_sse_refresh.js`):**
  - Удалить верхнеуровневое кэширование `const mainEl = document.querySelector("main[data-stream-epoch]")` и `const toast = document.getElementById("ctx-sse-toast")`; добавить live-помощники `getStreamMainEl()` и `getSSEToastEl()`.
  - Перевести `resolveActiveScope()` на чтение `?repo=` из `window.location.search` и `data-active-scope` из живого `getStreamMainEl()` (с безопасным возвратом `""` при отсутствии `<main>`).
  - Реализовать `syncSSEStreamFromDOM()`, `openBroadcastChannel(nextScopeKey)`, `closeBroadcastChannel()` и счетчик поколения `streamGeneration` для защиты от гоночных ответов устаревшего потока.
  - Подписать `syncSSEStreamFromDOM()` на `document` для `htmx:afterSwap` и `htmx:historyRestore`, сохраняя активное соединение при неизменном `scopeKey`/`epoch`, корректно переоткрывая `BroadcastChannel`/Web Lock/SSE при смене скоупа или эпохи и безопасно останавливая поток при отсутствии `<main>`/`#ctx-sse-toast`.
  - Сохранить все существующие контракты (`Recovery-Version: recovery.v1`, `swap: "morph:outerHTML"`, `curEl.replaceChildren(...importedNavChildren)`, без `innerHTML`, без хранения `sdd_session`/`_csrf`, размер файла `< 1000` строк).
- [x] 2. **Перенос `htmx:afterSwap` / `htmx:historyRestore` на `document` и leak-free re-init уведомлений (`internal/api/templates/ui/99_boot.js`, `internal/api/templates/ui/70_notifications.js`):**
  - В `internal/api/templates/ui/99_boot.js` заменить все три вызова `document.body.addEventListener("htmx:afterSwap", ...)` на регистрацию на `document` для обоих событий `htmx:afterSwap` и `htmx:historyRestore` (`initArchPanZoom`, `initCodeCopyButtons`, `initNotificationCenter`).
  - В `internal/api/templates/ui/70_notifications.js` добавить `cleanupNotificationCenterListeners()` для снятия предыдущих `document` `click`/`keydown` слушателей перед перепривязкой нового `#ctx-notif-center` (и при его отсутствии после swap), а также проверку `rootEl.isConnected` в `window.__sddOnSSENotification`, сохраняя быстрый выход по `rootEl.dataset.notifBound === "1"` при частичных swap.
- [x] 3. **Герметичные pure-Go тесты всех позитивных и негативных сценариев (`internal/api/hx_boost_listeners_test.go`):**
  - Создать `internal/api/hx_boost_listeners_test.go` (полностью герметичные тесты без обращения к хостовому `~/.ctx` или `.worktrees/`, без Node.js/Python), проверяющий:
    - отсутствие кэшированного `mainEl`/`toast` и наличие live-поиска `document.querySelector("main[data-stream-epoch]")` в `30_sse_refresh.js`;
    - подписку `syncSSEStreamFromDOM` на `document` `htmx:afterSwap` и `htmx:historyRestore`, закрытие старого `BroadcastChannel`, проверку `streamGeneration` и безопасную остановку при отсутствии `<main>`;
    - нулевое количество `document.body.addEventListener` во всех файлах `internal/api/templates/ui/*.js` и в собранном `ui_enhance.js`;
    - регистрацию `initArchPanZoom`, `initCodeCopyButtons`, `initNotificationCenter` на `document` для `htmx:afterSwap` и `htmx:historyRestore`;
    - очистку предыдущих `document` `click`/`keydown` слушателей и проверку `isConnected` в `70_notifications.js` с сохранением `data-notif-bound` гарда;
    - SSR-контракт `nav.templ:500` (`hx-boost="true"`) и `<main data-stream-epoch data-stream-cursor data-active-scope>` при смене скоупа репозитория.
- [x] 4. **Полная верификация и регрессионная проверка:**
  - Прогнать целевые тесты `internal/api`, `make check`, `ctx agent spec validate --dir . --change fix-frontend-hx-boost-listeners` и `ctx agent arch check --dir .`.

## Scenario -> Test Mapping

| OpenSpec Scenario | Тест / Проверка (`internal/api/`) | Что проверяется |
| --- | --- | --- |
| BroadcastChannel isolates tabs with different active scopes | `TestSSERefreshJSContainsScopedBroadcastChannelAndLock` (`strict_sse_ui_repo_isolation_test.go`) | Привязка `BroadcastChannel("sdd-sse-v1:" + scopeKey)` и фильтрация `if (msg.scope && msg.scope !== scopeKey) return;` |
| SSE client propagates active scope to /api/v1/events | `TestSSERefreshJSContainsScopedBroadcastChannelAndLock` + `TestSSEEventsScopeIsolation` (`strict_sse_ui_repo_isolation_test.go`) | Передача `"/api/v1/events?repo=" + encodeURIComponent(activeScope)` и серверная фильтрация SSE |
| Live mainEl resolution and SSE scope reconciliation after hx-boost navigation | `TestHxBoostSSERefreshUsesLiveMainElAndReconcilesScope` (`hx_boost_listeners_test.go`) | Отсутствие верхнеуровневого кэширования `const mainEl = document.querySelector(...)`, live-поиск `main[data-stream-epoch]` в `resolveActiveScope` и `syncSSEStreamFromDOM`, переоткрытие `BroadcastChannel` и Web Lock при смене скоупа, сохранение `hx-boost="true"` в SSR |
| Same-scope hx-boost navigation keeps existing SSE stream without reconnect churn | `TestHxBoostSSERefreshPreservesStreamOnSameScopeAndEpoch` (`hx_boost_listeners_test.go`) | Ветка раннего возврата при совпадении `scopeKey` и `epoch` без вызова `abortStream()` / `closeBroadcastChannel()` с продвижением `cursor` вперед |
| History restore reconciles SSE stream from restored DOM | `TestHxBoostSSERefreshHooksAfterSwapAndHistoryRestore` (`hx_boost_listeners_test.go`) | Регистрация `syncSSEStreamFromDOM` на `document` для обоих событий `htmx:afterSwap` и `htmx:historyRestore` |
| Missing stream main element after swap halts SSE cleanly without errors | `TestHxBoostSSERefreshHaltsCleanlyWhenMainMissing` (`hx_boost_listeners_test.go`) | Ветка `!liveMain \|\| !liveToast` вызывает `abortStream()` и `closeBroadcastChannel()` и завершает работу без обращения к `null` |
| Stale in-flight SSE response from superseded scope is ignored | `TestHxBoostSSERefreshGuardsStaleGenerationCallbacks` (`hx_boost_listeners_test.go`) | Инкремент `streamGeneration` при перенастройке/остановке и проверка `gen !== streamGeneration` в `startAsLeader` и `runStreamOnce` |
| Pan/zoom and code copy buttons re-initialize after hx-boost navigation and history restore | `TestHxBoostBootWidgetsBoundOnDocumentForSwapAndHistory` (`hx_boost_listeners_test.go`) | Подписка `initArchPanZoom` и `initCodeCopyButtons` на `document` для `htmx:afterSwap` и `htmx:historyRestore`, сохранение гардов `panZoomInit` и `copyBound` |
| Notification center re-binds after hx-boost body swap without leaking document listeners | `TestHxBoostNotificationCenterCleansUpDocumentListeners` (`hx_boost_listeners_test.go`) + `TestUINotificationCenterSSRAndDesktopPushAssets` (`ui_notifications_test.go`) | Вызов `document.removeEventListener("click", ...)` и `document.removeEventListener("keydown", ...)` при перепривязке, проверка `rootEl.isConnected` в `__sddOnSSENotification` |
| Partial swap preserves existing notification center bindings without churn | `TestHxBoostNotificationCenterCleansUpDocumentListeners` (`hx_boost_listeners_test.go`) | Сохранение раннего возврата `if (rootEl.dataset.notifBound === "1") return;` до очистки слушателей |
| No document.body listeners remain in ui_enhance modules and missing widgets fail safely | `TestHxBoostNoDocumentBodyListenersInUIModules` (`hx_boost_listeners_test.go`) + `TestUIEnhanceJSBundleAssembly` (`ui_assets_test.go`) | Ноль вхождений `document.body.addEventListener` во всех `internal/api/templates/ui/*.js` и в собранном `ui_enhance.js`; безопасная ветка `!rootEl` с очисткой слушателей уведомлений; детерминированная сборка IIFE без `innerHTML` |

## Команды верификации

```bash
go test -race -v ./internal/api -run "TestHxBoost|TestSSERefresh|TestUIEnhanceJSBundleAssembly|TestUINotification|TestTemplSSR"
go test -race ./internal/api/...
ctx agent spec validate --dir . --change fix-frontend-hx-boost-listeners
ctx agent arch check --dir .
make check
```
