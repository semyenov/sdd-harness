# Дизайн: Строгие Go-линтеры и GitHub Actions CI

## Контекст репозитория

- Модуль: `github.com/sdd-harness/sdd-harness`, версия Go в `go.mod`: `go 1.26.10`.
- Два бинарника: `cmd/ctx` и `cmd/ctx-serve`.
- Сгенерированный Go-код в репозитории:
  - `internal/api/views/**/*_templ.go` (генерация через `templ generate -path internal/api/views`)
  - `internal/hubclient/client_gen.go` (генерация через `oapi-codegen` / `make gen-hubclient`)
  - `internal/store/dbgen/` и потенциальная директория `internal/store/sqlc/` (генерация `sqlc`)
- Существующие цели `Makefile`: `check: test spec-validate`, `test` (`go vet ./...`, `go test -race ./...`), `spec-validate` (`go run ./cmd/ctx spec validate --dir .`).
- Существующие workflow в `.github/workflows/`: `release.yml` (использует `actions/checkout@v4`, `actions/setup-go@v5` с `go-version-file: go.mod` и git author/committer env для тестов) и `pages.yml`.

## 1. Конфигурация `.golangci.yml` (формат `golangci-lint` v2)

Конфигурация использует схему `version: "2"` (формат `golangci-lint` v2):

- `run`:
  - `timeout: 5m`
  - `tests: true` (тесты также проверяются, но с разумными послаблениями для шумных правил в `*_test.go`)
- `linters`:
  - `default: standard` (включает `errcheck`, `govet`, `ineffassign`, `staticcheck`, `unused`)
  - `enable`: строгий, но практичный набор линтеров:
    - `bodyclose` -- закрытие `http.Response.Body`
    - `errorlint` -- корректная работа с обернутыми ошибками (`errors.Is`, `errors.As`, `%w`)
    - `exhaustive` (или `nilerr`) -- поиск логических ошибок возврата `nil` при непустой `err`
    - `gosec` -- базовый аудит безопасности (уязвимые паттерны, слабая криптография, небезопасные права файлов, инъекции)
    - `misspell` -- опечатки в комментариях и строках (английская локаль)
    - `noctx` / `contextcheck` -- контроль передачи `context.Context` в сетевые вызовы и команды (настраивается так, чтобы не создавать ложных срабатываний на синхронных fast-path)
    - `revive` -- стилевые и идиоматические проверки Go
    - `unconvert` -- лишние приведения типов
    - `unparam` -- неиспользуемые параметры функций
    - `gocritic` -- диагностика багов и производительности
    - `sqlclosecheck` -- закрытие `sql.Rows` / `pgx` ресурсов
  - `exclusions`:
    - `generated: strict` -- автоматическое исключение файлов со стандартным заголовком `Code generated ... DO NOT EDIT.`
    - `paths`: явное исключение сгенерированных путей:
      - `.*_templ\.go$`
      - `^internal/hubclient/client_gen\.go$`
      - `^internal/store/sqlc/`
      - `^internal/store/dbgen/`
    - `rules`: для `*_test\.go$` допустимо ослабить отдельные шумные проверки (например, `gosec` на тестовых фикстурах/временных файлах и `errcheck` на вспомогательных `defer` закрытиях в тестах), сохраняя проверку основных ошибок.
- `formatters`:
  - `gofmt` / `goimports` (для единообразия форматирования и импортов).

## 2. Политика исправления замечаний

- Каждое замечание `golangci-lint` в `cmd/` и `internal/` анализируется и исправляется в коде (закрытие тел ответов, обработка ошибок, корректное оборачивание `%w`, удаление мертвого кода, исправление прав файлов `0o600`/`0o700` и т.д.).
- Запрещено массовое или слепое добавление `//nolint` ради прохождения проверки.
- Если конкретное предупреждение является подтвержденным ложным срабатыванием (например, намеренный `exec.Command` с фиксированным бинарником `git` и проверенными аргументами для `gosec` G204), допускается только узкая директива вида `//nolint:gosec // git binary with explicit argv slice, no shell interpolation` с обязательным пояснением.

## 3. Цель `make lint` в `Makefile`

- В `.PHONY` добавляется `lint`.
- Переменные с возможностью переопределения:
  - `GOLANGCI_LINT ?= golangci-lint`
  - `GOVULNCHECK ?= govulncheck`
- Цель `lint` последовательно выполняет:
  1. Проверку доступности `$(GOLANGCI_LINT)` и запуск `$(GOLANGCI_LINT) run ./...` (если бинарник не найден, выводит понятную инструкцию по установке `golangci-lint` v2 и завершается с ненулевым кодом).
  2. Проверку доступности `$(GOVULNCHECK)` (или запуск через `$(GO) run golang.org/x/vuln/cmd/govulncheck@latest ./...` как fallback, либо явную проверку бинарника с понятной ошибкой) и выполнение `govulncheck ./...`.
- Цель `check` (`test spec-validate`) остается быстрой и не требует сетевого доступа для `govulncheck`; при этом `make lint` используется как отдельный шаг локальной и CI-проверки.

## 4. GitHub Actions CI (`.github/workflows/ci.yml`)

Workflow `CI` запускается на:
- `push` в ветку `main`
- `pull_request` (все PR в `main`)
- `workflow_dispatch`

Настройки безопасности и параллелизма:
- `permissions: contents: read` (минимальные права)
- `concurrency`: группа `ci-${{ github.ref }}` с `cancel-in-progress: true` для экономии ресурсов на частых коммитах в PR.

Джобы (все на `ubuntu-latest`, `actions/checkout@v4`, `actions/setup-go@v5` с `go-version-file: go.mod` и кэшированием Go-модулей):
1. `test-and-spec`:
   - Задает `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME`, `GIT_COMMITTER_EMAIL` (как в `release.yml`, так как git-тесты создают коммиты во временных репозиториях).
   - Выполняет `go vet ./...`
   - Выполняет `go test -race ./...`
   - Выполняет `go run ./cmd/ctx spec validate --dir .`
   - Выполняет `go run ./cmd/ctx agent arch check --dir .`
2. `lint`:
   - Запускает `golangci/golangci-lint-action@v7` (или актуальную версию с поддержкой `golangci-lint` v2, явно фиксируя `version: v2.x`).
3. `vulncheck`:
   - Устанавливает/запускает `golang.org/x/vuln/cmd/govulncheck@latest` (или официальный action `golang/govulncheck-action`) для `./...`.

Разделение на независимые джобы позволяет выполнять тесты, `golangci-lint` и `govulncheck` параллельно и получать наглядный статус по каждой проверке в PR.
