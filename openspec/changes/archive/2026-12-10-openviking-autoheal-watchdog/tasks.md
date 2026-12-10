# Tasks: openviking-autoheal-watchdog

## 1. Реализация Auto-Heal Watchdog (`internal/openviking`)
- [x] Создать `internal/openviking/watchdog.go` с типами `Watchdog`, `WatchdogConfig`, `WatchdogStatus`, `WatchdogMaterial`, `MaterialLister`, `ContentSanitizer`.
- [x] Реализовать цикл `Start(ctx)` и синхронный `RunOnce(ctx)` с single-flight защитой, проверкой `Health`, сверкой активных материалов через `Browser.Tree`/`Stat` и `ConsistencyManager.CheckConsistency`.
- [x] Реализовать алгоритм самовосстановления: fail-closed проверка через `ContentSanitizer`, батчевая публикация через `BatchPublisher.BatchPutResources` (с fallback на `Publisher.PutResource`), обновление `PublishDirectoryOverviews`, опциональный `Reindex` и `SyncWaiter.WaitProcessed`, соблюдение `HealCooldown`.
- [x] Реализовать потокобезопасный `Status()` с динамическим переходом в `stale` при превышении `StaleThreshold` и санитизацией `LastError`.

## 2. Интеграция в `ctx-serve` и `GET /health`
- [x] Добавить поля конфигурации `OPENVIKING_WATCHDOG_INTERVAL`, `OPENVIKING_WATCHDOG_COOLDOWN`, `OPENVIKING_WATCHDOG_BATCH_SIZE` в `cmd/ctx-serve/main.go`.
- [x] Инициализировать и запустить `openviking.Watchdog` в `cmd/ctx-serve/main.go` при заданном `OPENVIKING_URL` и положительном интервале.
- [x] Добавить `OVWatchdog` в `internal/api/server.go` (`Dependencies`) и опциональное поле `openviking_watchdog` в `HealthBody` ответа `GET /health`.

## 3. Автоматизированное тестирование и верификация
- [x] Написать unit-тесты `internal/openviking/watchdog_test.go`, покрывающие все `Scenario:` из `specs/openviking-autoheal-watchdog/spec.md`:
  - консистентный индекс (`ok`);
  - обнаружение пустого/неполного индекса и успешное автовосстановление из PostgreSQL батчами;
  - fail-closed блокировка материала с секретом (или при отсутствии сканера) без утечки секрета в логи и `LastError`;
  - деградация при недоступном OpenViking (`Health` error) без попыток записи;
  - соблюдение `HealCooldown` и защита от повторных частых запусков;
  - переход статуса в `stale` при превышении `StaleThreshold`.
- [x] Добавить тест для `GET /health` в `internal/api/` с проверкой поля `openviking_watchdog`.
- [x] Выполнить `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
