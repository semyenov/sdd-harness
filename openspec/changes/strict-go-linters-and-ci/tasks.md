# Задачи: Строгие Go-линтеры и GitHub Actions CI

## 1. Конфигурация линтера
- [ ] 1.1 Создать `.golangci.yml` в формате `golangci-lint` v2 (`version: "2"`) со строгим набором линтеров (`errcheck`, `govet`, `ineffassign`, `staticcheck`, `unused`, `bodyclose`, `errorlint`, `nilerr`, `gosec`, `misspell`, `revive`, `unconvert`, `unparam`, `gocritic`, `sqlclosecheck`).
- [ ] 1.2 Настроить исключение сгенерированных файлов в `.golangci.yml`: `generated: strict`, `.*_templ\.go$`, `^internal/hubclient/client_gen\.go$`, `^internal/store/sqlc/`, `^internal/store/dbgen/`.
- [ ] 1.3 Проверить валидность конфигурации через `golangci-lint config verify`.

## 2. Исправление замечаний в кодовой базе
- [ ] 2.1 Запустить `golangci-lint run ./...` и проанализировать все найденные замечания в `cmd/` и `internal/`.
- [ ] 2.2 Исправить замечания реальными правками кода (без слепых `//nolint`; для подтвержденных ложных срабатываний использовать только точечный `//nolint:<linter> // <причина>`).
- [ ] 2.3 Убедиться, что `golangci-lint run ./...` завершается с кодом 0.

## 3. Makefile и govulncheck
- [ ] 3.1 Добавить цель `lint` в `Makefile` (и в `.PHONY`), запускающую `golangci-lint run ./...` и `govulncheck ./...`.
- [ ] 3.2 Проверить выполнение `make lint` локально (включая `govulncheck ./...`).

## 4. GitHub Actions CI
- [ ] 4.1 Создать `.github/workflows/ci.yml` с триггерами `push` (ветка `main`), `pull_request` и `workflow_dispatch`, минимальными правами `contents: read` и `concurrency`.
- [ ] 4.2 Настроить джобы `test-and-spec` (`go vet ./...`, `go test -race ./...`, `ctx spec validate --dir .`, `ctx agent arch check --dir .`), `lint` (`golangci-lint` v2) и `vulncheck` (`govulncheck ./...`).

## 5. Финальная верификация
- [ ] 5.1 Выполнить `make check`, `make lint` и `go run ./cmd/ctx agent arch check --dir .`.
- [ ] 5.2 Проверить отсутствие посторонних изменений и валидность всех OpenSpec-артефактов.
