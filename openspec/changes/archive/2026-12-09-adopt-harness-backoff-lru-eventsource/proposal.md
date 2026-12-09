---
wave: 1
depends_on: []
owned_paths:
  - internal/harness/daemon.go
  - internal/harness/daemon_test.go
  - internal/harness/notify.go
  - internal/harness/notify_test.go
  - internal/harness/wake.go
  - internal/harness/wake_test.go
---

# Proposal: Переход `harnessd` на `cenkalti/backoff/v5` и `golang-lru/v2/expirable` (`adopt-harness-backoff-lru-eventsource`)

## Why

В пакете `internal/harness` сохраняется ручной инфраструктурный boilerplate, для которого проверенные Go-библиотеки уже присутствуют в `go.mod`:

1. `Daemon.sseLoop` и `Daemon.auditLoop` (`internal/harness/daemon.go`) используют ручное удвоение `backoff *= 2` без джиттера (`RandomizationFactor`), при этом `sseLoop` не сбрасывает интервал после успешного соединения и использует `time.After` вместо `time.NewTimer` с остановкой. В `go.mod` уже есть прямая зависимость `github.com/cenkalti/backoff/v5 v5.0.3`.
2. `DesktopNotifier.seen` (`internal/harness/notify.go`) использует неограниченную `map[string]time.Time` с ручным O(N)-проходом очистки при каждом вызове, а `WakeRouter` (`internal/harness/wake.go`) поддерживает две ручные карты `seenSeq`/`lastWake` с ручной эвикцией через `sort.Slice` при переполнении порога 2048. В `go.mod` уже есть `github.com/hashicorp/golang-lru/v2 v2.0.7` (содержит пакет `expirable` с `expirable.NewLRU`).
3. Проверка браузерного SSE-клиента `internal/api/templates/ui_enhance.js` (строки 741-1187) и серверного обработчика `GET /api/v1/events` (`internal/api/reliability_recovery.go`) показала, что замена `fetch` + `ReadableStream` на нативный `EventSource` **небезопасна без ослабления протокола `recovery.v1` и потери обработки HTTP-статусов `401`/`403`/`409`** (подробный разбор зафиксирован в `design.md`). Поэтому браузерный SSE-клиент и `internal/api/*` осознанно остаются без изменений.

## What Changes

1. **Экспоненциальный backoff в `internal/harness/daemon.go` (`github.com/cenkalti/backoff/v5`):**
   - Заменить ручные циклы backoff в `Daemon.sseLoop` (`InitialInterval=500ms`, `MaxInterval=15s`, `Multiplier=2`, `RandomizationFactor=0.2`, сброс после успешного прохода и `time.NewTimer` со `Stop()` при отмене `ctx`) и `Daemon.auditLoop` (`InitialInterval=2s`, `MaxInterval=30s`, `Multiplier=2`, `RandomizationFactor=0.2`, сброс при пустом буфере или успешном `FlushOnce`).
   - Примечание: в `internal/harness/audit_spool.go` нет собственного цикла retry/backoff (`FlushOnce` выполняет один HTTP-запрос), поэтому изменения backoff локализованы в `internal/harness/daemon.go`.
2. **Ограниченные TTL LRU-кэши дедупликации (`github.com/hashicorp/golang-lru/v2/expirable`):**
   - Заменить `DesktopNotifier.seen` (`internal/harness/notify.go`) с неограниченной `map[string]time.Time` + O(N)-цикл очистки на `*expirable.LRU[string, struct{}]` (лимит 1024 записей, TTL 5 минут), сохранив потокобезопасную атомарность проверки и добавления.
   - Заменить ручные карты `seenSeq`/`lastWake` и `sort.Slice`-эвикцию в `WakeRouter` (`internal/harness/wake.go`) на ограниченные `*expirable.LRU` (лимит 2048 записей для обеих структур, автоматическое истечение записей `lastWake` и сохранение точного rate-limit и монотонной дедупликации по `(target.key(), event.Seq)`).
3. **Зависимости (`go.mod`):**
   - `github.com/cenkalti/backoff/v5 v5.0.3` уже является прямой зависимостью в `go.mod`.
   - `github.com/hashicorp/golang-lru/v2 v2.0.7` уже присутствует в `go.mod` и `go.sum` как `// indirect`. Go собирает и тестирует прямой импорт `github.com/hashicorp/golang-lru/v2/expirable` без правки `go.mod`, что позволяет не пересекаться по `go.mod` с параллельными изменениями волны 1; перенос строки из блока `// indirect` в прямой `require` выполняется штатным `go mod tidy` после интеграции волны 1 (либо при отсутствии параллельных правок `go.mod`).

## Boundaries & Constraints

- **Always:** Сохранить публичные сигнатуры `NewDaemon`, `NewDesktopNotifier`, `NotifyActionPage`, `NewWakeRouter`, `NewWakeRouterFromConfig`, `Dispatch`, `Wait`; не менять протокол `recovery.v1`, `audit.v1` и семантику zero-PII/fail-closed; подтвердить все сценарии через `go vet ./...` и `go test -race ./internal/harness/... ./internal/api/...`.
- **Ask First:** Любое изменение HTTP-контракта `GET /api/v1/events` (`Recovery-Version: recovery.v1`, `Stream-Epoch`) или перевод `ui_enhance.js` на `EventSource` с ослаблением заголовков.
- **Never:** Не изменять `internal/store/*` и `internal/api/*`; не запускать фоновые горутины `expirable.LRU` со сверхкоротким TTL (< 1s) в тестах с `rateLimit = 1ms`.

## Non-Goals

- Замена `fetch` + `ReadableStream` на `EventSource` в `internal/api/templates/ui_enhance.js` и модификация `internal/api/reliability_recovery.go` (причины зафиксированы в `design.md`).
- Изменение `internal/harness/audit_spool.go`, форматов файлов на диске или протоколов `recovery.v1`/`audit.v1`.
