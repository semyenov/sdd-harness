# Design: adopt-harness-backoff-lru-eventsource

## Architecture

Изменение ограничено пакетом `internal/harness` и заменяет ручные алгоритмы backoff и кэширования дедупликации на библиотеки, уже зафиксированные в `go.mod`, без изменения внешних контрактов, файловых форматов и HTTP-протоколов.

### 1. Экспоненциальный backoff (`github.com/cenkalti/backoff/v5`)

В `internal/harness/daemon.go` выделяются два чистых конструктора конфигурации backoff (тестируемых напрямую в unit-тестах):

- **`newSSEBackOff() *backoff.ExponentialBackOff`** (используется в `Daemon.sseLoop`):
  - `InitialInterval: 500 * time.Millisecond`
  - `MaxInterval: 15 * time.Second`
  - `Multiplier: 2`
  - `RandomizationFactor: 0.2` (предсказуемый джиттер в диапазоне `[0.8x, 1.2x]` от текущего интервала; в `backoff/v5` `MaxInterval` ограничивает базовый `RetryInterval`, поэтому фактическая задержка на пике лежит в `[12s, 18s]`).
  - Поведение в `sseLoop`:
    - При чистом завершении `consumeSSEOnce` (`err == nil`, т.е. соединение было установлено и завершилось штатно) вызывается `bo.Reset()`, чтобы следующее переподключение начиналось с ~500ms, а не застревало на максимуме.
    - При ошибке `wait := bo.NextBackOff()` (с защитой `if wait == backoff.Stop || wait <= 0 { wait = bo.MaxInterval }`).
    - Ожидание выполняется через `timer := time.NewTimer(wait)` с явным `timer.Stop()` при отмене `ctx`, исключая утечку таймера от `time.After`.

- **`newAuditBackOff() *backoff.ExponentialBackOff`** (используется в `Daemon.auditLoop`):
  - Базовый интервал опроса буфера: `auditPollInterval = 2 * time.Second`.
  - `InitialInterval: 2 * time.Second`
  - `MaxInterval: 30 * time.Second`
  - `Multiplier: 2`
  - `RandomizationFactor: 0.2` (фактическая задержка на пике в `[24s, 36s]`).
  - Поведение в `auditLoop`:
    - При `d.spool.PendingCount() == 0` или успешном `d.spool.FlushOnce(...)` вызывается `bo.Reset()`, а следующий интервал устанавливается в `auditPollInterval` (`2s`).
    - При ошибке `d.spool.FlushOnce(...)` следующий интервал вычисляется через `bo.NextBackOff()`, увеличиваясь экспоненциально с джиттером до `MaxInterval`.
    - Примечание: в `internal/harness/audit_spool.go` логики backoff/retry нет — `FlushOnce` выполняет одиночный HTTP-запрос, а политикой повторов управляет исключительно `Daemon.auditLoop`.

### 2. Ограниченные TTL LRU-кэши (`github.com/hashicorp/golang-lru/v2/expirable`)

Проверка `go doc github.com/hashicorp/golang-lru/v2/expirable.NewLRU` подтвердила наличие пакета `expirable` в версии `v2.0.7` (уже зафиксированной в `go.mod` как `// indirect`).

Важная особенность реализации `expirable.NewLRU(size, onEvict, ttl)` в `v2.0.7`:
- При `ttl > 0` библиотека запускает фоновую горутину очистки с периодом `ttl / 100` (без метода `Close()`).
- При `ttl == 0` фоновая горутина не создается, кэш работает как потокобезопасный ограниченный LRU с O(1)-эвикцией.

С учетом этого проектируются обе точки:

- **`DesktopNotifier` (`internal/harness/notify.go`):**
  - Поле `seen map[string]time.Time` заменяется на `seen *expirable.LRU[string, struct{}]`.
  - Константы по умолчанию: `desktopNotifyCacheSize = 1024`, `desktopNotifyWindow = 5 * time.Minute` (период фоновой очистки `5m / 100 = 3s`, нагрузка пренебрежима).
  - В `NewDesktopNotifier()` создается `expirable.NewLRU[string, struct{}](desktopNotifyCacheSize, nil, desktopNotifyWindow)`.
  - В `NotifyActionPage` под `n.mu` сохраняется атомарность check-then-act:
    1. Ленивая инициализация `if n.seen == nil` (на случай ручного создания структуры в тестах с заданным `window`, где используется `window` или `5m`).
    2. Проверка `if n.seen.Contains(pageID) { return false }`.
    3. Запись `n.seen.Add(pageID, struct{}{})`.
  - Удаляется ручной O(N)-цикл очистки `for k, ts := range n.seen` и неиспользуемое поле `nowFn` (либо сохраняется чистый конструктор для тестов в `notify_test.go`, использующий короткое `window`, например `30*time.Millisecond` для проверки истечения TTL, либо `newDesktopNotifierForTest`). Память строго ограничена 1024 записями.

- **`WakeRouter` (`internal/harness/wake.go`):**
  - Заменяются обе ручные карты (`seenSeq map[string]int64`, `lastWake map[string]time.Time`) и блок ручной сортировки/эвикции 50% записей через `sort.Slice` (строки 267-284) на два ограниченных LRU-кэша с константой `wakeRouterCacheSize = 2048`:
    - `seenSeq *expirable.LRU[string, int64]`: `expirable.NewLRU[string, int64](wakeRouterCacheSize, nil, 0)` -- монотонный дедупликатор по `(target.key(), event.Seq)` без фоновой горутины, с O(1) LRU-эвикцией при превышении 2048 целей.
    - `lastWake *expirable.LRU[string, time.Time]`: `expirable.NewLRU[string, time.Time](wakeRouterCacheSize, nil, wakeLastCacheTTL(rateLimit))`, где `wakeLastCacheTTL(rateLimit)` равен `max(rateLimit, 10*time.Second)`.
  - Почему `max(rateLimit, 10*time.Second)` для TTL кэша `lastWake`:
    - В production `rateLimit = 3s`, поэтому фоновая очистка тикает раз в `100ms` (а не чаще), освобождая память неактивных целей, а при превышении 2048 целей срабатывает O(1) LRU-эвикция.
    - В существующих тестах (`wake_test.go:152,396`) передается `rateLimit = 1 * time.Millisecond`; без нижней границы `10s` `expirable.NewLRU` запустил бы тикер каждые `10us`!
    - Точная проверка `if last, ok := r.lastWake.Get(key); ok && now.Sub(last) < r.rateLimit { return false }` по сохраненной метке `time.Time` гарантирует точное соблюдение `rateLimit` (включая субсекундные значения и детерминированный `nowFn` в тестах).

### 3. Архитектурный разбор `EventSource` в `internal/api/templates/ui_enhance.js` (решение: оставить `fetch` + `ReadableStream`)

Проведен полный аудит `internal/api/templates/ui_enhance.js` (строки 741-1187), `internal/api/reliability_recovery.go` (строки 35-41, 240-439) и `internal/api/editorial_ui_test.go` (строки 372, 1252, 1884-1929):

1. **Обязательные кастомные заголовки на `GET /api/v1/events`:**
   - `requireRecoveryV1Header` (`internal/api/reliability_recovery.go:35-41`) требует заголовок `Recovery-Version: recovery.v1` и возвращает `426 Upgrade Required` при его отсутствии.
   - `Stream-Epoch` (`internal/api/reliability_recovery.go:281,308-315`) читается только из заголовка; без него при `since > 0` возвращается `409 Conflict` (`stream_reset`).
   - Браузерный `EventSource` **не поддерживает передачу кастомных HTTP-заголовков** (`Recovery-Version`, `Stream-Epoch`).
2. **Невозможность различать HTTP-статусы `401`/`403` vs `409` vs сетевые сбои:**
   - В `ui_enhance.js:1068-1077` клиент явно останавливает поток на `401`/`403` (`streamHalted = true` без тоста), показывает тост перезагрузки на `409` (`epochMismatch = true`, `"Лента обновилась — перезагрузите страницу"`) и выполняет retry с capped backoff на временных ошибках.
   - В `EventSource` обработчик `onerror` не получает HTTP status code; клиент не смог бы отличить истекшую сессию (`401`) от расхождения эпохи (`409`) и временного разрыва сети.
3. **Именованные SSE-события и контракты тестов:**
   - Сервер шлет именованные события `event: <ev.Kind>` (`internal/api/reliability_recovery.go:384`), тогда как `EventSource.onmessage` получает только безымянные события (потребовалось бы 11 отдельных `addEventListener` вместо универсального чтения).
   - `internal/api/editorial_ui_test.go` (строки 372, 1252, 1884, 1895) и утвержденная спецификация `openspec/specs/action-pages/spec.md` (строки 56, 252, 257) прямо проверяют наличие `"Recovery-Version": "recovery.v1"` в `ui_enhance.js`.

**Вывод:** Оставить `internal/api/templates/ui_enhance.js` и `internal/api/reliability_recovery.go` без изменений. Это сохраняет строгий контракт `recovery.v1`, корректную реакцию UI на `401`/`403`/`409`, 100% совместимость с `editorial_ui_test.go` и нулевое пересечение с `internal/api/*`.

## Code Map

- `internal/harness/daemon.go` -- добавить конструкторы `newSSEBackOff()` / `newAuditBackOff()`, перевести `sseLoop` и `auditLoop` на `github.com/cenkalti/backoff/v5` с `time.NewTimer` и сбросом на успехе.
- `internal/harness/daemon_test.go` -- добавить unit-тесты параметров, роста, ограничения `MaxInterval` и `Reset()` для `newSSEBackOff()` и `newAuditBackOff()`.
- `internal/harness/notify.go` -- перевести `DesktopNotifier.seen` на `*expirable.LRU[string, struct{}]` (1024 записи, TTL 5m), удалить ручной цикл очистки.
- `internal/harness/notify_test.go` -- адаптировать инициализацию `DesktopNotifier` в тестах и добавить проверку истечения TTL и ограничения емкости кэша.
- `internal/harness/wake.go` -- перевести `WakeRouter.seenSeq` и `WakeRouter.lastWake` на `*expirable.LRU` (2048 записей), удалить ручной `sort.Slice`-блок эвикции.
- `internal/harness/wake_test.go` -- добавить тест ограниченной емкости (`<= 2048`) и сохранения дедупликации/rate-limit в `WakeRouter`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/harness/... ./internal/api/...`
- Проверка каждого OpenSpec `Scenario:` автоматизированными тестами:
  - параметры и поведение `backoff.ExponentialBackOff` в `sseLoop` и `auditLoop`;
  - дедупликация, истечение TTL и ограничение емкости в `DesktopNotifier`;
  - дедупликация `(target, seq)`, rate-limit и ограничение емкости в `WakeRouter`.
- Проверка отсутствия изменений в `internal/store/*` и `internal/api/*`.
- Примечание по `go.mod`: прямой импорт `github.com/hashicorp/golang-lru/v2/expirable` работает с текущей записью `v2.0.7 // indirect` без конфликтов в волне 1; после слияния волны 1 (или при свободном `go.mod`) выполняется `go mod tidy` для переноса в прямой блок `require`.
