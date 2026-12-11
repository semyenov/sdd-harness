# Design: Устранение шторма перезаливки в OpenViking Watchdog

## Architecture

1. **`Client.scanTimeout()` (`internal/openviking/client.go`):**
   - Возвращает `max(c.writeTimeout, c.readTimeout)` (с дефолтом `defaultWriteTimeout = 30s`), чтобы тяжелые операции обхода (`Tree`, `CheckConsistency`) не обрывались через 2 секунды на 1 611+ ресурсах, но при этом уважали короткие таймауты в unit-тестах.
2. **`Client.Tree` (`internal/openviking/client.go`):**
   - Передает `&ovsdk.TreeOptions{LevelLimit: &levelLimit (16), NodeLimit: 10000, IncludeAbstract: &falseVal, IncludeOverview: &falseVal}` и `c.scanTimeout()`.
3. **`Client.CheckConsistency` (`internal/openviking/observer.go`):**
   - Переключается с `c.readTimeout` (2s) на `c.scanTimeout()` (30s).
4. **`Watchdog.findMissingMaterials` (`internal/openviking/watchdog.go`):**
   - Нормализует URI через `strings.TrimRight(strings.TrimSpace(uri), "/")`.
   - Если `Tree` вернул `err == nil`, при этом `dirCount > 0` и `len(present) == 0` (признак урезанной глубины `Tree`):
     - Пробует `browser.Glob(ctx, "viking://resources", "**/*")` для наполнения `present`.
     - Если `present` всё ещё пуст, делает пробный `browser.Stat(ctx, materials[0].VikingURI)`.
     - Если `Stat` нашел ресурс (`statErr == nil && st != nil`), значит ресурсы реально есть в OpenViking, а `Tree`/`Glob` не вернули полный список — возвращает ошибку (`errors.New("openviking tree truncated: directories present without leaf files")`), чтобы watchdog перешел в `degraded` вместо бессмысленной перезаливки всех 1 611 ресурсов!
     - Если `Stat` вернул `ErrNotFound` — OpenViking действительно пуст, и watchdog штатно восстанавливает отсутствующие материалы.

## Code Map

- `internal/openviking/client.go` — `scanTimeout()`, полные `TreeOptions` (`LevelLimit=16`, `NodeLimit=10000`) в `Client.Tree`.
- `internal/openviking/observer.go` — `c.scanTimeout()` в `Client.CheckConsistency`.
- `internal/openviking/watchdog.go` — нормализация URI + защита от урезанного `Tree` (`Glob` fallback + пробный `Stat`) в `findMissingMaterials`.
- `internal/openviking/watchdog_test.go` — тесты на защиту от урезанного `Tree` (с `Glob` fallback и с `Stat`-предохранителем) и сохранение штатного heal при реально пустом OpenViking.

## Verification Strategy

- `go test -race ./internal/openviking/...`
- `ctx agent spec validate --dir <wt> --change fix-openviking-watchdog-storm`
- `ctx agent arch check --dir <wt>`

## Spec Change Log

## Review Triage Log

- 2026-12-11: self-review (`client.go`, `observer.go`, `watchdog.go`, `watchdog_test.go`, `ctx agent arch check` PASS): `intent_gap=0, bad_spec=0, patch=0, defer=0, reject=0`, `addressed_findings=none`.
