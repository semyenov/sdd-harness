# Задачи: Строгие Go-линтеры и GitHub Actions CI

## 1. Конфигурация линтера
- [x] 1.1 Создать `.golangci.yml` в формате `golangci-lint` v2 (`version: "2"`) со строгим набором линтеров (`errcheck`, `govet`, `ineffassign`, `staticcheck`, `unused`, `bodyclose`, `errorlint`, `nilerr`, `gosec`, `misspell`, `revive`, `unconvert`, `unparam`, `gocritic`, `sqlclosecheck`).
- [x] 1.2 Настроить исключение сгенерированных файлов в `.golangci.yml`: `generated: strict`, `.*_templ\.go$`, `^internal/hubclient/client_gen\.go$`, `^internal/store/sqlc/`, `^internal/store/dbgen/`.
- [x] 1.3 Проверить валидность конфигурации через `golangci-lint config verify`.

## 2. Исправление замечаний в кодовой базе
- [x] 2.1 Запустить `golangci-lint run ./...` и проанализировать все найденные замечания в `cmd/` и `internal/`.
- [x] 2.2 Исправить замечания реальными правками кода (без слепых `//nolint`; для подтвержденных ложных срабатываний использовать только точечный `//nolint:<linter> // <причина>`).
- [x] 2.3 Убедиться, что `golangci-lint run ./...` завершается с кодом 0.

## 3. Makefile и govulncheck
- [x] 3.1 Добавить цель `lint` в `Makefile` (и в `.PHONY`), запускающую `golangci-lint run ./...` и `govulncheck ./...`.
- [x] 3.2 Проверить выполнение `make lint` локально (включая `govulncheck ./...`).

## 4. GitHub Actions CI
- [x] 4.1 Создать `.github/workflows/ci.yml` с триггерами `push` (ветка `main`), `pull_request` и `workflow_dispatch`, минимальными правами `contents: read` и `concurrency`.
- [x] 4.2 Настроить джобы `test-and-spec` (`go vet ./...`, `go test -race ./...`, `ctx spec validate --dir .`, `ctx agent arch check --dir .`), `lint` (`golangci-lint` v2) и `vulncheck` (`govulncheck ./...`).

## 5. Финальная верификация
- [x] 5.1 Выполнить `make check`, `make lint` и `go run ./cmd/ctx agent arch check --dir .`.
- [x] 5.2 Проверить отсутствие посторонних изменений и валидность всех OpenSpec-артефактов.
