# Design: Совмещение проверки GitHub Pages с генератором и обновление уязвимых зависимостей

## 1. Архитектурные границы и соответствие C4 (`openspec/architecture.yaml`)

Изменение затрагивает только тестовый и CI-контур репозитория, а также манифест Go-модулей (`go.mod`, `go.sum`):

- **C3-компонент `cmd-ctx-serve` (`cmd/ctx-serve/github_installer_test.go`):** правки ограничиваются тестовым файлом и используют исключительно стандартную библиотеку Go (`os`, `os/exec`, `path/filepath`, `strings`, `bytes`, `encoding/json`, `testing`). Новые зависимости между компонентами `openspec/architecture.yaml` не добавляются.
- **C3-компонент `openspec` (`internal/openspec/ci_lint_config_test.go`):** тестовые проверки контракта `Makefile` и `.github/workflows/ci.yml` используют только stdlib и уже разрешенный `gopkg.in/yaml.v3`.
- **Каталог `scripts/` (`scripts/gen_pages.go`, `scripts/gen_pages_test.go`):** остается вне `cmd/` и `internal/`, не нарушает `openspec/architecture.yaml` и сохраняет build-тег `//go:build pagesgen` и совместимость запуска `go run ./scripts/gen_pages.go -out _site` в `.github/workflows/pages.yml`.
- **Граница OpenViking AGPL-3.0 и изоляция данных:** изменение не добавляет прямой записи в `viking://resources/`, не меняет HTTP/MCP-контракты `ctx-serve` и не затрагивает схему PostgreSQL 17 или локальное хранилище `~/.ctx/`.
- **Инвариант `stdlib_only`:** обновление `go.mod` / `go.sum` не добавляет внешних импортов в пакеты с флагом `stdlib_only: true` (`internal/hookwire`, `internal/ctxpaths`, `internal/adapters/...`, корневой пакет `.`).

## 2. Дизайн проверки артефакта GitHub Pages

### 2.1. Устранение конфликта между `github_installer_test.go` и `gen_pages_test.go`

Текущее противоречие на `main` (`c1d6bb5`):
- `scripts/gen_pages_test.go:157-160` проверяет, что устаревший `docs/site/index.html` удален (`os.IsNotExist`).
- `cmd/ctx-serve/github_installer_test.go:128-133` читает `docs/site/index.html` в поисках подстрок `install.sh` и `install.ps1` и падает.

Целевой контракт проверки в `cmd/ctx-serve/github_installer_test.go`:

1. Все действующие статические проверки в `TestGitHubReleaseAndPagesConfiguration` для `Makefile`, `.github/workflows/release.yml`, `.github/workflows/pages.yml` и `scripts/install.ps1` сохраняются без ослабления.
2. Проверка устаревшего файла `docs/site/index.html` заменяется на выделенную верификацию артефакта Pages (`verifyGitHubPagesArtifact(repoRoot, outDir)` или эквивалентную тестируемую функцию):
   - **Инвариант отсутствия legacy-файла:** `os.Stat(filepath.Join(repoRoot, "docs", "site", "index.html"))` обязан вернуть `os.IsNotExist(err) == true`. Если файл присутствует, проверка немедленно завершается ошибкой.
   - **Сборка реального артефакта в `t.TempDir()`:** запуск генератора тем же способом, что и в `.github/workflows/pages.yml`, через `exec.CommandContext(ctx, "go", "run", "./scripts/gen_pages.go", "-root", repoRoot, "-out", outDir)` с `cmd.Dir = repoRoot` и явным срезом аргументов (без shell-интерполяции). При ненулевом коде возврата тест завершается ошибкой с выводом stdout/stderr генератора (fail-closed).
   - **Проверка сгенерированного `index.html`:** файл `<outDir>/index.html` существует и содержит команды/ссылки для `install.sh` и `install.ps1`.
   - **Проверка скопированных установщиков:** файлы `<outDir>/install.sh` и `<outDir>/install.ps1` существуют и побайтно совпадают с исходными `scripts/install.sh` и `scripts/install.ps1`.
   - **Проверка служебных артефактов Pages:** существуют `<outDir>/.nojekyll` и `<outDir>/search-index.json` (валидный непустой JSON-массив).

Выделение функции проверки (например, `validateGeneratedPagesArtifact(repoRoot, outDir string) error`) позволяет покрыть тестами не только позитивный прогон по реальному репозиторию, но и негативные сценарии в изолированном `t.TempDir()`:
- наличие запрещенного `docs/site/index.html`;
- отсутствие `install.sh` или `install.ps1` в `index.html` или среди файлов `<outDir>/`;
- расхождение содержимого `<outDir>/install.sh` с `scripts/install.sh`;
- ненулевой код завершения генератора.

### 2.2. Совместный запуск `pagesgen`-тестов в `Makefile` и CI

Поскольку `scripts/gen_pages.go` и `scripts/gen_pages_test.go` используют `//go:build pagesgen`:
- `go list ./scripts/gen_pages.go` и `go run ./scripts/gen_pages.go -out _site` работают без дополнительных флагов (сохраняя 100% совместимость с `.github/workflows/pages.yml`).
- Обычный `go test -race ./...` пропускает пакет `./scripts`.

Чтобы исключить повторный дрейф между `scripts/gen_pages_test.go` и `cmd/ctx-serve/github_installer_test.go`:
- В `Makefile` цель `test` дополняется строкой:
  ```makefile
  $(GO) test -race -tags pagesgen ./scripts
  ```
- В `.github/workflows/ci.yml` шаг `Verify` джобы `test-and-spec` дополняется командой:
  ```yaml
  go test -race -tags pagesgen ./scripts
  ```
- В `internal/openspec/ci_lint_config_test.go` добавляются проверки наличия запуска `-tags pagesgen ./scripts` в `Makefile` и `.github/workflows/ci.yml`, при сохранении всех существующих проверок `golangci-lint` v2, `govulncheck`, минимальных прав `contents: read` и `concurrency`.

## 3. Стратегия устранения результатов `govulncheck`

### 3.1. Диагностика и классификация уязвимостей

На этапе реализации (после утверждения спецификации) выполняется точная инвентаризация всех 7 результатов:

```bash
govulncheck -show verbose ./...
```

Каждая уязвимость классифицируется по источнику:

| Категория | Стратегия исправления | Ограничения |
| --- | --- | --- |
| Прямой модуль из `require (...)` в `go.mod` | `go get <module>@<fixed-version>` + `go mod tidy` | Предпочитать patch/minor-обновления без breaking API; при изменении API обновить вызывающий код и тесты строго в рамках совместимости |
| Транзитивный (`// indirect`) модуль в `go.mod` | Сначала проверить, закрывает ли проблему обновление родительского прямого модуля (`go mod why -m <mod>`); если родительский релиз еще не содержит фикс, поднять версию транзитивного модуля через `go get <mod>@<fixed-version>` + `go mod tidy` | Не добавлять `replace` на сторонние форки; проверять отсутствие конфликтов с `oapi-codegen`, `templ`, `gitleaks`, `pgx`, `river` |
| Стандартная библиотека Go (`stdlib`) | Проверить требуемую patch-версию Go (например, `go 1.26.x`) и обновить директиву `go` в `go.mod` (используется в CI через `go-version-file: go.mod`) | Если требуемая версия Go недоступна локально или требует смены минорной ветки -- эскалировать (Ask First) |
| Модуль без доступного upstream-патча | Оценить возможность безопасной замены зависимости или удаления неиспользуемого пути вызова | Эскалировать (Ask First); запрещено молча отключать `govulncheck` |

### 3.2. Поведение при ошибках и проверка регрессий

- **Fail-closed в CI и `make lint`:** `Makefile` (`make lint` -> `make check`) и `.github/workflows/ci.yml` (`vulncheck`) MUST продолжать завершаться с ненулевым кодом возврата при обнаружении хотя бы одной уязвимости вызываемого кода.
- **Целостность контрольных сумм:** все обновления зависимостей выполняются штатными командами `go get` и `go mod tidy` с сохранением корректного `go.sum` (без отключения `GOSUMDB`).
- **Проверка драйверов БД:** если среди обновленных модулей окажутся `github.com/jackc/pgx/v5`, `github.com/pressly/goose/v3` или `github.com/riverqueue/river`, обязателен прогон `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` на одноразовом контейнере `postgres:17` с его обязательным удалением после теста.
- **Проверка кодогенерации и линтеров:** после обновления зависимостей выполняется полный прогон `golangci-lint run ./...`, `govulncheck ./...`, `go vet ./...`, `go test -race ./...`, `go test -race -tags pagesgen ./scripts`, `ctx agent spec validate --dir .` и `ctx agent arch check --dir .`.

## 4. Матрица граничных и ошибочных сценариев

| Сценарий | Ожидаемое поведение |
| --- | --- |
| В репозитории случайно возвращен `docs/site/index.html` | Падают и `TestGitHubReleaseAndPagesConfiguration`, и `TestGenerateSite_IncludesRoadmapADRsAndDynamicCounter` |
| `scripts/gen_pages.go` завершается с ошибкой компиляции или runtime-ошибкой | `TestGitHubReleaseAndPagesConfiguration` падает fail-closed с выводом stdout/stderr генератора |
| В сгенерированном `index.html` пропала ссылка на `install.sh` или `install.ps1` | Проверка артефакта Pages завершается ошибкой с указанием отсутствующего маркера |
| Скопированный `<outDir>/install.sh` или `<outDir>/install.ps1` отсутствует или отличается от `scripts/` | Проверка артефакта Pages завершается ошибкой |
| `govulncheck ./...` обнаруживает >= 1 уязвимость в вызываемом коде | `make lint`, `make check` и CI-джоба `vulncheck` завершаются с ненулевым кодом возврата |
| Все уязвимые зависимости обновлены, `docs/site/index.html` отсутствует | `make check`, `go test -race -tags pagesgen ./scripts` и `ctx agent arch check --dir .` завершаются с кодом возврата 0 |
