# Capability: tune-pgxpool-max-conns

## ADDED Requirements

### Requirement: Конфигурируемый пул `pgxpool` с достаточным `MaxConns` в `control-plane`
When `cmd/control-plane` инициализирует пул соединений PostgreSQL, он SHALL использовать `pgxpool.NewWithConfig` с `MaxConns` по умолчанию `32` (`DB_MAX_CONNS`), `MinConns` по умолчанию `4` (`DB_MIN_CONNS`, клампится к `<= MaxConns`), `MaxConnIdleTime=5m` и `HealthCheckPeriod=30s`, без логирования сырого `DATABASE_URL`.

#### Scenario: `buildPoolConfig` применяет безопасные лимиты пула и клампинг
- **GIVEN** валидный PostgreSQL DSN и значения `maxConns` / `minConns`
- **WHEN** вызывается `buildPoolConfig`
- **THEN** возвращается `*pgxpool.Config` с корректными `MaxConns`, `MinConns <= MaxConns`, `MaxConnIdleTime` и `HealthCheckPeriod`
