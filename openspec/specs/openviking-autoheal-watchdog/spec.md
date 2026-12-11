# Спецификация: openviking-autoheal-watchdog

## Requirements

### Requirement: Периодическая сверка индекса OpenViking с PostgreSQL
Система SHALL периодически сверять список активных материалов в PostgreSQL с ресурсами, присутствующими в OpenViking (`viking://resources/`), и фиксировать количество ожидаемых, проиндексированных и отсутствующих материалов.

#### Scenario: Консистентный индекс фиксируется как ok
- **WHEN** watchdog выполняет цикл проверки, OpenViking отвечает на `Health`, и все активные материалы из PostgreSQL присутствуют в `viking://resources/`
- **THEN** статус watchdog устанавливается в `ok`, `missing_materials` равен `0`, `expected_materials` равен `indexed_materials`, а операции записи в OpenViking не вызываются

#### Scenario: Обнаружение пустого или неполного индекса OpenViking
- **WHEN** watchdog выполняет цикл проверки, в PostgreSQL есть активные материалы, но часть или все их `viking_uri` отсутствуют в OpenViking
- **THEN** watchdog вычисляет список отсутствующих материалов (`missing_materials > 0`) и инициирует процедуру автоматического самовосстановления

### Requirement: Автоматическое самовосстановление индекса из PostgreSQL
Система SHALL автоматически восстанавливать отсутствующие или рассинхронизированные материалы из PostgreSQL в OpenViking батчами через `BatchPublisher` (или `Publisher`), обновлять обзоры директорий (directory overviews) и соблюдать интервал охлаждения (`HealCooldown`) и защиту single-flight.

#### Scenario: Успешное самовосстановление отсутствующих материалов
- **WHEN** watchdog обнаруживает отсутствующие в OpenViking материалы и интервал `HealCooldown` не активен
- **THEN** watchdog публикует отсутствующие материалы батчами в `viking://resources/`, обновляет обзоры директорий (directory overviews), обновляет `last_heal_at` и переводит статус в `ok`

#### Scenario: Соблюдение интервала охлаждения при повторных расхождениях
- **WHEN** расхождение обнаруживается повторно раньше истечения `HealCooldown` с момента последнего восстановления
- **THEN** watchdog не запускает повторную запись в OpenViking и переводит статус в `degraded` до истечения `HealCooldown`

### Requirement: Отказобезопасная защита (fail-closed) при самовосстановлении
Система SHALL пропускать каждый восстанавливаемый материал через сканер секретов и маскирование PII перед публикацией в OpenViking в режиме fail-closed и никогда не записывать сырые секреты или PII в логи и `last_error`.

#### Scenario: Материал с обнаруженным секретом блокируется при восстановлении
- **WHEN** во время самовосстановления сканер обнаруживает секрет в одном из материалов из PostgreSQL
- **THEN** этот материал не публикуется в OpenViking, счетчик `blocked_materials` увеличивается, остальные валидные материалы публикуются, а в логах и `last_error` отсутствует значение секрета

#### Scenario: Отсутствие сканера блокирует публикацию (fail-closed)
- **WHEN** watchdog сконфигурирован без сканера секретов (`ContentSanitizer == nil`) и обнаруживает отсутствующие материалы
- **THEN** watchdog не публикует материалы в OpenViking и переводит статус в `degraded`

### Requirement: Устойчивость к недоступности OpenViking и контроль свежести
Система SHALL безопасно обрабатывать недоступность OpenViking без попыток записи и переводить статус в `stale`, если последняя успешная проверка устарела сверх `StaleThreshold`.

#### Scenario: Недоступный OpenViking переводит watchdog в degraded
- **WHEN** проверка `Health` OpenViking завершается с ошибкой
- **THEN** watchdog не вызывает публикацию материалов, устанавливает статус `degraded` и сохраняет санитизированную причину в `last_error`

#### Scenario: Устаревание последней проверки переводит статус в stale
- **WHEN** watchdog включен, последняя успешная проверка была выполнена раньше, чем `now - StaleThreshold`
- **THEN** `Status()` возвращает `state: "stale"`

### Requirement: Наблюдаемость watchdog автовосстановления в `GET /health`
Сервер `ctx-serve` SHALL при включенном watchdog публиковать его текущее состояние в опциональном поле `openviking_watchdog` ответа `GET /health`.

#### Scenario: Эндпоинт `/health` включает статус watchdog
- **WHEN** в `ctx-serve` настроен и запущен `OVWatchdog` и клиент вызывает `GET /health`
- **THEN** ответ содержит объект `openviking_watchdog` с полями `enabled`, `state`, `expected_materials`, `indexed_materials`, `missing_materials` и временными метками последних проверок
