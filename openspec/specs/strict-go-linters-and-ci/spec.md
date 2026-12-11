# Спецификация: Строгие Go-линтеры и GitHub Actions CI

## Requirements

### Requirement: Конфигурация golangci-lint v2
Репозиторий SHALL содержать файл `.golangci.yml` в корне проекта в формате `golangci-lint` v2 (`version: "2"`), включающий строгий набор статических анализаторов для кода на Go и исключающий сгенерированные файлы.

#### Scenario: Валидация конфигурации golangci-lint v2
- **WHEN** разработчик или CI запускает `golangci-lint config verify` в корне репозитория
- **THEN** команда завершается с кодом возврата 0 без ошибок схемы или устаревших ключей v1

#### Scenario: Исключение сгенерированных файлов из линтинга
- **WHEN** выполняется `golangci-lint run ./...`
- **THEN** файлы `*_templ.go`, `internal/hubclient/client_gen.go`, `internal/store/sqlc/**` и `internal/store/dbgen/**` исключаются из отчета линтера

#### Scenario: Чистое прохождение линтера на кодовой базе
- **WHEN** выполняется `golangci-lint run ./...` на актуальном состоянии `cmd/` и `internal/`
- **THEN** команда завершается с кодом возврата 0, а выявленные проблемы исправлены в коде без слепого подавления директивами `//nolint`

### Requirement: Локальная цель make lint с govulncheck
`Makefile` SHALL предоставлять цель `lint`, выполняющую статический анализ `golangci-lint` и проверку уязвимостей `govulncheck`.

#### Scenario: Успешный запуск make lint
- **WHEN** разработчик запускает `make lint` в окружении с установленными `golangci-lint` и `govulncheck`
- **THEN** последовательно выполняются `golangci-lint run ./...` и `govulncheck ./...`, и при отсутствии проблем цель завершается с кодом возврата 0

#### Scenario: Диагностика при отсутствии инструмента
- **WHEN** разработчик запускает `make lint` в окружении, где `golangci-lint` отсутствует в `PATH`
- **THEN** команда завершается с ненулевым кодом возврата и выводит понятное сообщение с инструкцией по установке

### Requirement: Автоматический CI workflow в GitHub Actions
Репозиторий SHALL содержать workflow `.github/workflows/ci.yml`, автоматически проверяющий каждый `push` в `main` и каждый `pull_request`.

#### Scenario: Запуск всех проверок качества в CI
- **WHEN** открывается или обновляется `pull_request` либо выполняется `push` в `main`
- **THEN** workflow `.github/workflows/ci.yml` использует версию Go из `go.mod` и выполняет `go vet ./...`, `go test -race ./...`, `ctx spec validate --dir .`, `ctx agent arch check --dir .`, `golangci-lint` v2 и `govulncheck ./...`

#### Scenario: Минимальные права и отмена устаревших запусков
- **WHEN** в одной ветке PR подряд отправляются новые коммиты
- **THEN** workflow `.github/workflows/ci.yml` работает с `permissions: contents: read` и отменяет предыдущий незавершенный запуск для того же `github.ref`

### Requirement: Устранение замечаний golangci-lint волны 1 в пакетах backup, mcp и store
Кодовая база SHALL удовлетворять всем включенным анализаторам `golangci-lint` v2 из `.golangci.yml` в файлах `internal/backup/backup_test.go`, `internal/backup/dsn.go`, `internal/mcp/server.go` и `internal/store/adrs_postgres.go` без добавления директив `//nolint` и без изменения существующего поведения во время выполнения.

#### Scenario: Чистое выполнение golangci-lint для затронутых пакетов
- **GIVEN** конфигурация `.golangci.yml` v2 со включенными анализаторами `misspell`, `modernize`, `revive` и `nilerr`
- **WHEN** выполняется `golangci-lint run ./internal/backup/... ./internal/mcp/... ./internal/store/...`
- **THEN** команда SHALL завершиться с кодом возврата 0 и сообщить о нуле замечаний по всем 4 файлам без использования подавлений `//nolint`

#### Scenario: Тесты резервного копирования проходят с модернизированным WaitGroup и американским правописанием
- **GIVEN** файл `internal/backup/backup_test.go`
- **WHEN** `TestCreateSameSecondUniquenessAndTempContainment` использует `wg.Go(...)`, а `TestCommandTimeoutsAndManagerOpMuRecovery` использует американский вариант написания `canceled`
- **THEN** `misspell` и `modernize` (`waitgroupgo`) SHALL сообщить о нуле замечаний, а оба теста SHALL пройти под `go test -race ./internal/backup`

#### Scenario: Маскирование секретов DSN сохраняет поведение при использовании slices.Contains
- **GIVEN** значение `ConnParams`, содержащее пароль со спецсимволами
- **WHEN** `ConnParams.RedactSecret` дедуплицирует варианты кодирования с помощью `slices.Contains`
- **THEN** `modernize` (`slicescontains`) SHALL сообщить о нуле замечаний, а `RedactSecret` SHALL продолжать маскировать исходную, query-экранированную и path-экранированную формы пароля

#### Scenario: Ограничение лимита MCP сохраняет поведение без затенения встроенной функции max
- **GIVEN** функция `clampMCPLimit(limit, def, maxLimit int) int` в `internal/mcp/server.go`
- **WHEN** `clampMCPLimit` вызывается с неположительными значениями, значениями в диапазоне или значениями выше максимума
- **THEN** `revive` (`redefines-builtin-id`) SHALL сообщить о нуле замечаний, а `clampMCPLimit` SHALL возвращать `def` при `limit <= 0`, `maxLimit` при `limit > maxLimit` и `limit` в остальных случаях

#### Scenario: PGStore.DeleteADRLink обрабатывает некорректные и валидные UUID без замечаний nilerr
- **GIVEN** `PGStore.DeleteADRLink` в `internal/store/adrs_postgres.go`, использующий `parseADRUUIDOptional`
- **WHEN** `DeleteADRLink` вызывается с некорректным `fromID` или `toID`, либо с валидными каноническими UUID или UUID в верхнем регистре
- **THEN** `nilerr` SHALL сообщить о нуле замечаний, некорректные входные UUID SHALL возвращать `(false, nil)` в соответствии с `MemoryStore.DeleteADRLink`, а валидные существующие связи SHALL удаляться с возвратом `(true, nil)`
