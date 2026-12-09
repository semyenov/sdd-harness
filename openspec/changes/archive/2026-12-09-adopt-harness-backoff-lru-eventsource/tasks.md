# Tasks: adopt-harness-backoff-lru-eventsource

## Phase 1: Implementation

- [x] **1.1 Перевести `Daemon.sseLoop` и `Daemon.auditLoop` на `github.com/cenkalti/backoff/v5`**
  - В `internal/harness/daemon.go` добавить `newSSEBackOff()` (`InitialInterval=500ms`, `MaxInterval=15s`, `Multiplier=2`, `RandomizationFactor=0.2`) и `newAuditBackOff()` (`InitialInterval=2s`, `MaxInterval=30s`, `Multiplier=2`, `RandomizationFactor=0.2`).
  - Заменить ручные `backoff *= 2` в `sseLoop` (с `Reset()` после штатного `consumeSSEOnce == nil` и `time.NewTimer` + `Stop()`) и в `auditLoop` (с `Reset()` при пустом буфере и успешном `FlushOnce`).
  - Добавить unit-тесты в `internal/harness/daemon_test.go` на параметры, экспоненциальный рост, потолок `MaxInterval` и `Reset()`.
  - Проверка: `go test -race -run TestDaemonBackOff ./internal/harness/...`

- [x] **1.2 Перевести `DesktopNotifier.seen` на `github.com/hashicorp/golang-lru/v2/expirable`**
  - В `internal/harness/notify.go` заменить `map[string]time.Time` и ручной цикл очистки на `*expirable.LRU[string, struct{}]` (емкость 1024, TTL 5 минут) с ленивой инициализацией и атомарной проверкой/записью под `n.mu`.
  - Обновить `internal/harness/notify_test.go` и добавить тесты на дедупликацию, повторную отправку после истечения TTL и ограничение емкости кэша.
  - Проверка: `go test -race -run TestDesktopNotifier ./internal/harness/...`

- [x] **1.3 Перевести `WakeRouter` дедупликацию и rate-limit на `github.com/hashicorp/golang-lru/v2/expirable`**
  - В `internal/harness/wake.go` заменить `seenSeq map[string]int64`, `lastWake map[string]time.Time` и ручную `sort.Slice`-эвикцию на `*expirable.LRU[string, int64]` (емкость 2048, `ttl=0`) и `*expirable.LRU[string, time.Time]` (емкость 2048, `ttl=max(rateLimit, 10s)`), сохранив точную проверку `now.Sub(last) < r.rateLimit`.
  - Добавить в `internal/harness/wake_test.go` тест на ограничение емкости `<= 2048` и сохранение дедупликации `(target, seq)` и rate-limit.
  - Проверка: `go test -race -run TestWake ./internal/harness/...`

- [x] **1.4 Полная верификация и контроль границ**
  - Выполнить `go vet ./...` и `go test -race ./internal/harness/... ./internal/api/...`.
  - Убедиться, что `internal/store/*` и `internal/api/*` (включая `ui_enhance.js` и `editorial_ui_test.go`) не затронуты; зафиксировать статус `go mod tidy` для `github.com/hashicorp/golang-lru/v2` (перенос из `// indirect` в direct после волны 1 при необходимости).
  - Выполнить `ctx agent spec validate --dir . --change adopt-harness-backoff-lru-eventsource`.
