# Proposal: openviking-autoheal-watchdog

## Контекст и проблема

В архитектуре CTX Hub (`ctx-serve`) PostgreSQL 17 является единственным источником истины (source of truth) для всех утвержденных и активных материалов (`materials` / `material_versions`), а OpenViking (`viking://resources/`) выступает производным иерархическим и векторным индексом для быстрого семантического поиска и L0/L1-обзоров.

На практике индекс OpenViking может потерять консистентность или полностью опустеть относительно PostgreSQL в следующих сценариях:
- перезапуск или пересоздание контейнера/тома OpenViking с пустым хранилищем;
- сетевые сбои, таймауты или кратковременная недоступность OpenViking во время `git sync` / `confluence sync` / публикации материалов;
- деградация или расхождение файлового и векторного индекса OpenViking (`CheckConsistency` возвращает `consistent=false`), при которой часть материалов из PostgreSQL отсутствует в `viking://resources/`.

Сейчас при потере индекса OpenViking система продолжает работать на degraded BM25 fallback, а оператор вынужден вручную замечать расхождение и перезапускать синхронизацию или переиндексацию. Кроме того, эндпоинт `GET /health` проверяет только доступность OpenViking (`Health`), но не отражает состояние свежести индекса и процесса самовосстановления.

## Предлагаемое решение

Добавить фоновый контроллер самовосстановления и контроля свежести индекса OpenViking -- **Auto-Heal Watchdog** (`internal/openviking/watchdog.go`), запускаемый в `ctx-serve` при настроенном `OPENVIKING_URL`:

1. **Периодическая проверка консистентности и свежести**:
   - Watchdog периодически (интервал задается через `OPENVIKING_WATCHDOG_INTERVAL`, по умолчанию `5m`; можно отключить при `0`) проверяет доступность OpenViking (`Health`), наличие активных материалов из PostgreSQL (`ListActiveMaterials`) в OpenViking (выборочно или по дереву `Browser.Tree`/`Stat`) и при поддержке `ConsistencyManager` вызывает `CheckConsistency(ctx, "viking://resources")`.
   - При обнаружении пустого индекса, отсутствующих активных материалов (`missing_count > 0`) или `consistent=false` watchdog переходит в режим самовосстановления (`healing`).
2. **Автоматическое самовосстановление (Auto-Heal) из PostgreSQL**:
   - Читает активные материалы из PostgreSQL (`ListActiveMaterials` для зон `confirmed` и `working`), повторно проверяет их через fail-closed `security.Scanner` перед публикацией в OpenViking, и батчами публикует отсутствующие/рассинхронизированные ресурсы через `BatchPublisher.BatchPutResources` (с fallback на `Publisher.PutResource`), обновляет directory overviews (`PublishDirectoryOverviews`), при необходимости восстанавливает встроенные навыки (`PublishBuiltinSkills`) и при поддержке `SyncWaiter` вызывает `WaitProcessed`.
   - Защищен от параллельных запусков (single-flight mutex) и ограничивает частоту попыток восстановления (cooldown / exponential backoff), чтобы не перегружать OpenViking при деградации.
   - При обнаружении секрета сканером (fail-closed) конкретный материал пропускается, фиксируется безопасное событие аудита без утечки секрета/PII, а восстановление остальных материалов продолжается.
3. **Наблюдаемость в `GET /health` и аудит**:
   - `Watchdog.Status()` возвращает потокобезопасный снимок состояния: `enabled`, `state` (`ok`, `healing`, `stale`, `degraded`, `disabled`), `last_check_at`, `last_heal_at`, `expected_materials`, `indexed_materials`, `missing_materials`, `last_error` (санитизированная ошибка без секретов/PII).
   - `GET /health` публикует эти поля в опциональном блоке `openviking_watchdog` (обратно совместимо с текущим контрактом `HealthBody`).
   - Факты запуска и завершения auto-heal записываются в структурированный лог `slog` (только счетчики, URI-префиксы, длительность и коды ошибок, без сырого контента и PII).

## Ожидаемый эффект

- Индекс OpenViking автоматически восстанавливается из PostgreSQL после рестарта/очистки тома OpenViking без ручного вмешательства оператора.
- Контроль свежести и расхождений между PostgreSQL и OpenViking становится видимым в `GET /health`.
- Сохраняются все инварианты безопасности: запись только через governance-слой `control-plane`, fail-closed сканирование секретов, отсутствие сырых PII/секретов в логах и ответах API.
