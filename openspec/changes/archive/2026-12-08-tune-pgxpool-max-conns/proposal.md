---
wave: 1
depends_on: []
owned_paths:
  - cmd/control-plane/
---

# Proposal: Настройка размера пула соединений PostgreSQL `pgxpool` в `control-plane` (`tune-pgxpool-max-conns`)

## Why

В `cmd/control-plane/main.go` пул соединений инициализируется через `pgxpool.New(ctx, cfg.DatabaseURL)` со значением `MaxConns` по умолчанию (`max(4, NumCPU)`). Поскольку долгоживущие SSE-подписки (`LISTEN sdd_events`), воркеры/лидерство River и HTTP-запросы делят один пул, при 3+ активных SSE-клиентах пул исчерпывается и `control-plane` начинает сыпать ошибками `context deadline exceeded (a common cause of this is a database pool that's at its connection limit)`.

## What Changes

1. Добавить в `config` (`cmd/control-plane/main.go`) настраиваемые параметры:
   - `DB_MAX_CONNS` (по умолчанию `32`, минимум `8` если задано <= 0)
   - `DB_MIN_CONNS` (по умолчанию `4`, ограничено сверху `MaxConns`)
2. Вынести чистую функцию `buildPoolConfig(databaseURL string, maxConns, minConns int32) (*pgxpool.Config, error)` и инициализировать пул через `pgxpool.NewWithConfig(ctx, poolCfg)` с `MaxConnIdleTime = 5m`, `HealthCheckPeriod = 30s`.
3. Добавить unit-тесты `cmd/control-plane/main_test.go`, проверяющие дефолты, кастомные лимиты и клампинг `minConns <= maxConns`.

## Boundaries & Constraints

- **Always:** сохранять совместимость со строкой `DATABASE_URL` (если в DSN уже явно указан `pool_max_conns` больше, или задан через env `DB_MAX_CONNS`, уважать лимит); не логировать `DATABASE_URL` с паролем.
- **Ask First:** изменение параметров самого контейнера `postgres:17` (`max_connections` по умолчанию 100, так что `32` безопасно с большим запасом).
- **Never:** не логировать учетные данные из `DATABASE_URL`.

## Non-Goals

- Выделение отдельного пула только для `LISTEN` (при `MaxConns=32` и 3-5 SSE-клиентах запаса более чем достаточно).
