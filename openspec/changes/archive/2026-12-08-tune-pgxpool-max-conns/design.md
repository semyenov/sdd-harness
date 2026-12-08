# Design: Настройка `pgxpool` в `cmd/control-plane`

## Architecture

- `buildPoolConfig(databaseURL string, maxConns, minConns int32) (*pgxpool.Config, error)` в `cmd/control-plane/main.go`:
  - Вызывает `pgxpool.ParseConfig(databaseURL)`.
  - Если `maxConns <= 0`, использует `defaultDBMaxConns = 32`.
  - Если `minConns < 0`, использует `0`; если `minConns > maxConns`, ограничивает `minConns = maxConns`.
  - Задает `poolCfg.MaxConns = maxConns`, `poolCfg.MinConns = minConns`, `poolCfg.MaxConnIdleTime = 5 * time.Minute`, `poolCfg.HealthCheckPeriod = 30 * time.Second`.
- `main()` подключается через `pgxpool.NewWithConfig(ctx, poolCfg)` и логирует только числовые параметры пула (`max_conns`, `min_conns`) без `DATABASE_URL`.

## Code Map

- `cmd/control-plane/main.go` — поля `DBMaxConns`, `DBMinConns`, функция `buildPoolConfig`, `pgxpool.NewWithConfig`.
- `cmd/control-plane/main_test.go` — unit-тесты `buildPoolConfig`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`, `go test -race -count=1 ./cmd/control-plane/...`
- `ctx agent spec validate --dir <wt> --change tune-pgxpool-max-conns`
