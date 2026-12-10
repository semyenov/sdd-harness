# Спецификация: Строгие Go-линтеры и GitHub Actions CI

## ADDED Requirements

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
