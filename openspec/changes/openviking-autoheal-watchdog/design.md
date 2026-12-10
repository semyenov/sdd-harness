# Design: openviking-autoheal-watchdog

## Архитектурный обзор

Auto-Heal Watchdog реализуется на чистом Go в пакете `internal/openviking` как независимый фоновый компонент, аналогичный по жизненному циклу `internal/backup.Manager`, и подключается в `cmd/ctx-serve/main.go` и `internal/api/server.go`.

```
PostgreSQL 17 (store.SourceMaterialStore)
        |
        | ListActiveMaterials(confirmed, working)
        v
+----------------------------------------+
|  openviking.Watchdog                   |
|  - periodic ticker + manual Trigger()  |
|  - single-flight mutex + cooldown      |
|  - fail-closed security.Scanner gate   |
+----------------------------------------+
        |                         |
        | Health / Tree /         | Status() -> WatchdogStatus
        | CheckConsistency /      v
        | BatchPutResources /   GET /health (internal/api/server.go)
        | PublishDirectoryOverviews
        v
OpenViking (viking://resources/)
```

## Компоненты и интерфейсы

### 1. `internal/openviking/watchdog.go`

#### Конфигурация `WatchdogConfig`
- `Interval time.Duration` -- интервал периодических проверок (по умолчанию `5 * time.Minute`; если `<= 0`, watchdog отключен).
- `HealCooldown time.Duration` -- минимальный интервал между автоматическими запусками восстановления (по умолчанию `2 * time.Minute`).
- `BatchSize int` -- размер батча для `BatchPutResources` (по умолчанию `50`).
- `CheckTimeout time.Duration` -- таймаут одного цикла проверки (по умолчанию `30 * time.Second`).
- `HealTimeout time.Duration` -- таймаут одного цикла восстановления (по умолчанию `2 * time.Minute`).
- `StaleThreshold time.Duration` -- порог устаревания последней успешной проверки, после которого статус переходит в `stale` (по умолчанию `3 * Interval`).
- `Logger *slog.Logger` -- структурированный логгер.
- `Now func() time.Time` -- источник времени для детерминированных unit-тестов.

#### Зависимости `Watchdog`
Чтобы избежать циклических импортов (`internal/store` и `internal/security` не должны тянуть лишние зависимости в `internal/openviking`, либо `Watchdog` принимает узкие интерфейсы):
- `MaterialLister`:
  ```go
  type WatchdogMaterial struct {
      ID            string
      VikingURI     string
      Title         string
      BodyText      string
      Zone          string
      SourceVersion string
      Provenance    map[string]any
  }
  type MaterialLister interface {
      ListActiveMaterialsForWatchdog(ctx context.Context) ([]WatchdogMaterial, error)
  }
  ```
  В `cmd/ctx-serve/main.go` передается тонкий адаптер поверх `store.Repository.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneWorking})`.
- `ContentSanitizer`:
  ```go
  type ContentSanitizer func(raw string) (sanitized string, blocked bool, ruleID string)
  ```
  В `cmd/ctx-serve/main.go` передается адаптер поверх `scanner.SanitizeForIngestion(raw)`. Если `ContentSanitizer == nil`, публикация блокируется (fail-closed).
- `OV Publisher` -- клиент OpenViking. Опциональные возможности определяются через type assertions к уже существующим интерфейсам `Browser`, `BatchPublisher`, `ConsistencyManager`, `SyncWaiter`.

#### Состояние `WatchdogStatus`
```go
type WatchdogStatus struct {
    Enabled           bool       `json:"enabled"`
    State             string     `json:"state"` // "disabled" | "ok" | "healing" | "stale" | "degraded"
    LastCheckAt       *time.Time `json:"last_check_at,omitempty"`
    LastHealAt        *time.Time `json:"last_heal_at,omitempty"`
    ExpectedMaterials int        `json:"expected_materials"`
    IndexedMaterials  int        `json:"indexed_materials"`
    MissingMaterials  int        `json:"missing_materials"`
    BlockedMaterials  int        `json:"blocked_materials,omitempty"`
    LastError         string     `json:"last_error,omitempty"`
}
```
Доступ к `WatchdogStatus` защищен `sync.RWMutex`.

### 2. Алгоритм цикла проверки и восстановления (`RunOnce`)

1. **Single-flight защита**: если цикл уже выполняется (`mu.TryLock()`), повторный вызов пропускается без блокировки.
2. **Проверка доступности OpenViking**:
   - Вызывается `ov.Health(checkCtx)`.
   - При ошибке статус переходит в `degraded`, `last_error` санитизируется (без URL-кредов и PII), цикл завершается без попытки записи.
3. **Загрузка эталонного списка из PostgreSQL**:
   - Вызывается `lister.ListActiveMaterialsForWatchdog(checkCtx)`.
   - Фильтруются материалы с валидным `viking://resources/...` URI (`validateResourceURI(uri, false) == nil`).
   - Фиксируется `expected_materials = len(materials)`.
4. **Сверка с OpenViking**:
   - Если `expected_materials == 0`: индекс консистентен, `state = "ok"`, `missing_materials = 0`.
   - Если `ov` реализует `Browser`: запрашивается `Tree(checkCtx, "viking://resources/")` (или при ошибке `Tree` fallback на `Stat` для каждого URI). Строится множество присутствующих URI и вычисляется список отсутствующих `missing`.
   - Если `ov` реализует `ConsistencyManager`: вызывается `CheckConsistency(checkCtx, "viking://resources")`. Если `Consistent == false`, помечается необходимость восстановления (`needsReindex = true`).
5. **Принятие решения о восстановлении**:
   - Если `len(missing) == 0 && !needsReindex`: `state = "ok"`, обновляется `last_check_at`, цикл завершается.
   - Если требуется восстановление, но с `last_heal_at` прошло меньше `HealCooldown`: `state = "degraded"` (или `"stale"`), восстановление откладывается до истечения cooldown.
   - Иначе статус переводится в `state = "healing"` и запускается `heal(healCtx, missing, allMaterials, needsReindex)`:
     - Для каждого восстанавливаемого материала выполняется `ContentSanitizer(m.BodyText)`. При `blocked == true` материал НЕ отправляется в OpenViking, инкрементируется `blocked_materials`, пишется warn-лог с `material_id` и `rule_id` (без сырого текста).
     - Очищенные материалы публикуются чанками по `BatchSize` через `BatchPublisher.BatchPutResources(healCtx, "viking://resources", chunk)` (или через `Publisher.PutResource`, если `BatchPublisher` не реализован).
     - После публикации обновляются оглавления каталогов через `PublishDirectoryOverviews(healCtx, ov, entries)`.
     - При `needsReindex == true` и поддержке `ConsistencyManager` вызывается `Reindex(healCtx, "viking://resources", ReindexOptions{Wait: false})`.
     - При поддержке `SyncWaiter` вызывается `WaitProcessed(healCtx)` с ограниченным таймаутом.
     - Обновляется `last_heal_at`; если все отсутствующие (кроме заблокированных сканером) успешно опубликованы, `state = "ok"`, иначе `state = "degraded"` с санитизированным `last_error`.
6. **Контроль свежести в `Status()`**:
   - Если watchdog включен, `state == "ok"`, и `last_check_at != nil`, но `now.Sub(*last_check_at) > StaleThreshold`, `Status()` динамически возвращает `state = "stale"`.

### 3. Интеграция в `cmd/ctx-serve/main.go`

Новые переменные окружения в `config`:
- `OPENVIKING_WATCHDOG_INTERVAL` (`time.Duration`, default `5m`, `0` отключает watchdog)
- `OPENVIKING_WATCHDOG_COOLDOWN` (`time.Duration`, default `2m`)
- `OPENVIKING_WATCHDOG_BATCH_SIZE` (`int`, default `50`)

При непустом `cfg.OpenVikingURL` и `cfg.OpenVikingWatchdogInterval > 0`:
- Создается `ovWatchdog := openviking.NewWatchdog(...)` с адаптером `pgStore`, `ovClient` и `scanner`.
- Запускается `go ovWatchdog.Start(ctx)` (корректно завершается по отмене `ctx`).
- `ovWatchdog` передается в `api.Dependencies.OVWatchdog`.

### 4. Интеграция в `internal/api/server.go` (`GET /health`)

В `api.Dependencies` добавляется опциональный интерфейс:
```go
type WatchdogStatusProvider interface {
    Status() openviking.WatchdogStatus
}
```
В `HealthBody` добавляется опциональное поле:
```go
OpenVikingWatchdog *openviking.WatchdogStatus `json:"openviking_watchdog,omitempty"`
```
Поведение `Status` (`"ok"` / `"degraded"`) в `GET /health` сохраняет обратную совместимость: если `pgOK && ovOK`, `status` остается `"ok"`, а подробности свежести и самовосстановления видны в `openviking_watchdog`.

## Безопасность и инварианты

- Запись в `viking://resources/` выполняется исключительно из `control-plane` (`ctx-serve`).
- Fail-closed сканирование секретов перед каждой публикацией из PostgreSQL в OpenViking (если сканер не задан или нашел секрет -- материал не публикуется).
- В логах и `HealthBody.OpenVikingWatchdog.LastError` запрещены сырые секреты, PII и содержимое документов -- только санитизированные коды ошибок, счетчики и идентификаторы.
- Все тесты герметичны, используют in-memory fake/stub реализации `MaterialLister` и `Publisher`/`Browser`/`BatchPublisher`/`ConsistencyManager` без обращения к реальному OpenViking или хостовому `~/.ctx`.
