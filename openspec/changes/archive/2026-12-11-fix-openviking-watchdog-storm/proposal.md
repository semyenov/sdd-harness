---
owned_paths:
  - internal/openviking/client.go
  - internal/openviking/observer.go
  - internal/openviking/watchdog.go
  - internal/openviking/watchdog_test.go
---

# Proposal: Устранение 5-минутного шторма перезаливки в OpenViking Watchdog

## Why

На живом сервере `ctx-serve` каждые 5 минут `openviking auto-heal watchdog` падает на `CheckConsistency` (`consistency: unavailable`, `HTTP 502`) и слепо перезаливает все **1 611** материалов из PostgreSQL в OpenViking (`duration_ms: 46–64s`), сжигая 91% CPU в `ctx-openviking`, 42% CPU в `ctx-serve` и сотни ГБ сетевого трафика `ctx-postgres`:
1. `Client.Tree` (`internal/openviking/client.go:428`) вызывает `sdk.Tree(opCtx, vikingURI, nil)` с `opts=nil` (дефолтные лимиты OpenViking: `LevelLimit=3`, `NodeLimit=1000`) и коротким `readTimeout=2s`. Наши ресурсы лежат на глубине 5–6 уровней (`viking://resources/repos/.../specs/<cap>/spec.md`), поэтому `Tree` не возвращает глубокие файлы, и `findMissingMaterials` считает все 1 611 ресурсов отсутствующими.
2. `Client.CheckConsistency` (`internal/openviking/observer.go:145`) использует `readTimeout=2s` для сканирования 1 611+ ресурсов, из-за чего постоянно падает по таймауту (`consistency: unavailable`).
3. `Watchdog.findMissingMaterials` не проверяет, не вернул ли `Tree` урезанный список (только верхние каталоги без файлов), и при `len(present) == 0` без проверки запускает полную перезаливку всех материалов.

## What Changes

- В `internal/openviking/client.go`:
  - Добавить хелпер `scanTimeout()` (использует `c.writeTimeout`, по умолчанию `30s`, вместо `2s` `readTimeout` для тяжелых операций обхода `Tree`/`CheckConsistency`).
  - В `Client.Tree` передавать явные `&ovsdk.TreeOptions{LevelLimit: &levelLimit (16), NodeLimit: 10000, IncludeAbstract: &false, IncludeOverview: &false}` и `c.scanTimeout()`.
- В `internal/openviking/observer.go`:
  - В `Client.CheckConsistency` использовать `c.scanTimeout()` вместо `c.readTimeout`.
- В `internal/openviking/watchdog.go`:
  - В `findMissingMaterials` нормализовать URI (`strings.TrimRight(uri, "/")`) при сравнении.
  - Добавить защиту от ложной массовой перезаливки при урезанном `Tree`: если `Tree` вернул каталоги (`dirCount > 0`), но 0 файлов (`len(present) == 0`), проверить через `Glob(ctx, "viking://resources", "**/*")` и пробный `Stat(materials[0])`. Если пробный `Stat` подтверждает существование ресурса, но полный список не удалось получить, вернуть ошибку вместо массовой перезаливки всех 1 611 материалов.
- Добавить unit-тесты в `internal/openviking/watchdog_test.go` и `client_test.go` (проверка `TreeOptions`, `scanTimeout`, защиты от урезанного `Tree` и нормализации URI).

## Boundaries & Constraints

- **Always:**
  - Сохранять существующие unit-тесты `internal/openviking/...` (включая короткие таймауты в тестовых клиентах через `scanTimeout()`).
  - Не отключать настоящее самовосстановление, когда OpenViking действительно пуст (`Tree` пустой и пробный `Stat` вернул `ErrNotFound`).
- **Ask First:**
  - Изменение интервала watchdog или логики `PublishDirectoryOverviews`.
- **Never:**
  - Не удалять и не ослаблять существующие тесты `watchdog_test.go` / `client_test.go` / `observer_test.go`.

## Non-Goals

- Изменение конфигурации контейнера `ctx-openviking` или схемы БД.
