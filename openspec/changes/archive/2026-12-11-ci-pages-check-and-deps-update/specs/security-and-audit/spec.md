# Capability: security-and-audit (delta)

## ADDED Requirements

### Requirement: Верификация артефакта GitHub Pages по актуальному генератору scripts/gen_pages.go

Тест конфигурации релизов и GitHub Pages `TestGitHubReleaseAndPagesConfiguration` (`cmd/ctx-serve/github_installer_test.go`) MUST NOT требовать наличия удаленного устаревшего файла `docs/site/index.html`. Вместо этого тест MUST проверять отсутствие `docs/site/index.html` в репозитории (синхронно с `scripts/gen_pages_test.go`) и проверять актуальный артефакт GitHub Pages, собираемый генератором `scripts/gen_pages.go` в герметичный временный каталог `t.TempDir()` через `os/exec` с явным срезом аргументов (без shell-интерполяции и без записи в дерево репозитория).

Сгенерированный артефакт GitHub Pages MUST содержать:
- `index.html`, включающий ссылки на установщики `install.sh` и `install.ps1`;
- файлы `install.sh` и `install.ps1`, побайтно совпадающие с `scripts/install.sh` и `scripts/install.ps1`;
- файл `.nojekyll` и валидный непустой `search-index.json`.

Все действующие проверки `Makefile`, `.github/workflows/release.yml`, `.github/workflows/pages.yml` и `scripts/install.ps1` в `TestGitHubReleaseAndPagesConfiguration` MUST сохраняться без ослабления. Локальная цель `make test` (`Makefile`) и джоба `test-and-spec` (`.github/workflows/ci.yml`) MUST запускать `go test -race -tags pagesgen ./scripts` наряду с `go test -race ./...`, чтобы тесты генератора Pages и тесты `cmd/ctx-serve` выполнялись совместно.

#### Scenario: Генератор GitHub Pages собирает актуальный артефакт с install.sh и install.ps1 в t.TempDir()
- **GIVEN** репозиторий без устаревшего файла `docs/site/index.html` и актуальный генератор `scripts/gen_pages.go`
- **WHEN** выполняется `TestGitHubReleaseAndPagesConfiguration` (`go test -race ./cmd/ctx-serve -run TestGitHubReleaseAndPagesConfiguration`)
- **THEN** проверка подтверждает отсутствие `docs/site/index.html`, запускает `go run ./scripts/gen_pages.go` в `t.TempDir()`, подтверждает наличие `install.sh` и `install.ps1` в сгенерированном `index.html`, точное совпадение скопированных `install.sh` и `install.ps1`, наличие `.nojekyll` и валидного `search-index.json`, а также не оставляет артефактов в рабочем дереве репозитория

#### Scenario: Появление устаревшего docs/site/index.html или дефект артефакта Pages отклоняются fail-closed
- **GIVEN** изолированный тестовый каталог репозитория с восстановленным устаревшим файлом `docs/site/index.html` либо сгенерированный артефакт Pages, в котором отсутствует `install.ps1`, отсутствует ссылка `install.sh` в `index.html` или содержимое `install.sh` расходится с `scripts/install.sh`
- **WHEN** выполняется функция валидации конфигурации и артефакта GitHub Pages
- **THEN** проверка завершается с ошибкой fail-closed, явно указывающей конкретное нарушение (наличие устаревшего `docs/site/index.html`, отсутствие обязательного файла/маркера или расхождение установщика)

#### Scenario: Полный прогон make test и CI включает тесты scripts с тегом pagesgen
- **GIVEN** файлы `Makefile` и `.github/workflows/ci.yml`
- **WHEN** выполняется проверка конфигурации CI и цели `make test` (`internal/openspec/ci_lint_config_test.go`) или запускается `go test -race -tags pagesgen ./scripts`
- **THEN** `Makefile` (`test`) и `.github/workflows/ci.yml` (`test-and-spec`) содержат команду `go test -race -tags pagesgen ./scripts`, а все тесты `scripts/gen_pages_test.go` проходят успешно совместно с `go test -race ./...`

### Requirement: Отсутствие уязвимостей вызываемого кода в зависимостях Go (govulncheck)

Манифест зависимостей `go.mod` и контрольные суммы `go.sum` (включая директиву версии Go при наличии уязвимостей стандартной библиотеки) MUST поддерживаться в состоянии, при котором `govulncheck ./...` завершается с кодом возврата `0` и нулем найденных уязвимостей в вызываемом коде.

Устранение результатов `govulncheck` MUST выполняться обновлением затронутых прямых или транзитивных модулей (либо patch-версии Go) и синхронизацией `go mod tidy`; проект MUST NOT отключать вызов `govulncheck ./...` в `Makefile` (`make lint` / `make check`) или джобу `vulncheck` в `.github/workflows/ci.yml` и MUST NOT скрывать уязвимости вызываемого кода путем подавления или обхода сканера.

После обновления зависимостей MUST успешно выполняться полный цикл проверок: `make check` (`golangci-lint`, `govulncheck ./...`, `go vet ./...`, `go test -race ./...`, `go test -race -tags pagesgen ./scripts`, `ctx spec validate --dir .`) и проверка архитектурных границ `ctx agent arch check --dir .`, с сохранением инварианта чистого Go, двух бинарников `cmd/ctx`/`cmd/ctx-serve` и `stdlib_only` пакетов.

#### Scenario: govulncheck и make check завершаются успешно с нулем уязвимостей в вызываемом коде
- **GIVEN** обновленные `go.mod` и `go.sum` с устраненными 7 уязвимостями вызываемого кода и совмещенная проверка GitHub Pages
- **WHEN** разработчик или CI запускает `govulncheck ./...` и `make check`
- **THEN** `govulncheck ./...` завершается с кодом возврата `0` и сообщает об отсутствии уязвимостей в вызываемом коде, а `make check` проходит без ошибок на всех этапах (`lint`, `test`, `spec-validate`)

#### Scenario: Отсутствие или поломка сканирования vulncheck отклоняется тестами контракта CI
- **GIVEN** конфигурация `Makefile` и `.github/workflows/ci.yml`
- **WHEN** выполняется проверка контракта линтеров и CI (`TestMakefileLintTargetAndMissingToolDiagnostic`, `TestGitHubActionsCIWorkflow`)
- **THEN** подтверждается наличие `govulncheck` в цели `make lint` и обязательной джобы `vulncheck` с `govulncheck ./...` в `.github/workflows/ci.yml` при минимальных правах `permissions: contents: read`; удаление или отключение проверки приводит к падению теста

#### Scenario: Обновление зависимостей сохраняет C3-границы архитектуры и stdlib_only пакеты
- **GIVEN** обновленный граф модулей в `go.mod` и `go.sum`
- **WHEN** выполняется `ctx agent arch check --dir .`
- **THEN** проверка C3-границ завершается успешно без нарушений `allowed_imports` и `stdlib_only` для `internal/hookwire`, `internal/ctxpaths`, `internal/adapters/...` и корневого пакета `.`
