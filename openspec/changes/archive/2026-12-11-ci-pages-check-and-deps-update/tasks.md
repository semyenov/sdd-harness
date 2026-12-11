# Tasks: Полные проверки CTX на main -- GitHub Pages и уязвимые зависимости

## Вертикальные срезы реализации

- [x] 1. **Совмещение `TestGitHubReleaseAndPagesConfiguration` с актуальным генератором `scripts/gen_pages.go`:**
  - В `cmd/ctx-serve/github_installer_test.go` удалить проверку чтения устаревшего файла `docs/site/index.html` и добавить выделенную функцию проверки артефакта Pages (`validateGitHubPagesArtifact` / `verifyGitHubPagesArtifact`), которая:
    - проверяет отсутствие `docs/site/index.html` в репозитории (`os.IsNotExist`);
    - запускает `go run ./scripts/gen_pages.go -root <repoRoot> -out <tmpDir>` в герметичный `t.TempDir()` через `exec.CommandContext` с явным срезом аргументов (без shell-интерполяции);
    - проверяет наличие `install.sh` и `install.ps1` в сгенерированном `<tmpDir>/index.html`;
    - проверяет побайтное совпадение `<tmpDir>/install.sh` и `<tmpDir>/install.ps1` с `scripts/install.sh` и `scripts/install.ps1`;
    - проверяет наличие `<tmpDir>/.nojekyll` и валидного непустого `<tmpDir>/search-index.json`.
  - Добавить герметичный негативный тест `TestGitHubPagesArtifactValidation_FailClosed` в `cmd/ctx-serve/github_installer_test.go` на базе `t.TempDir()` (без обращения к хостовому `~/.ctx` или `.worktrees/`), проверяющий fail-closed отказ при появлении `docs/site/index.html`, отсутствии ссылок/файлов `install.sh`/`install.ps1` или расхождении содержимого установщика.
  - Проверить: `go test -race -v ./cmd/ctx-serve -run 'TestGitHubReleaseAndPagesConfiguration|TestGitHubPagesArtifactValidation'` и `go test -race -tags pagesgen -v ./scripts`.

- [x] 2. **Подключение тестов генератора Pages (`-tags pagesgen ./scripts`) к `Makefile` и CI:**
  - Добавить `$(GO) test -race -tags pagesgen ./scripts` в цель `test` файла `Makefile`.
  - Добавить `go test -race -tags pagesgen ./scripts` в шаг `Verify` джобы `test-and-spec` файла `.github/workflows/ci.yml`.
  - Расширить тесты в `internal/openspec/ci_lint_config_test.go` проверкой наличия `-tags pagesgen ./scripts` в `Makefile` и `.github/workflows/ci.yml` при сохранении обязательных проверок `govulncheck` и `vulncheck`.
  - Проверить: `go test -race -v ./internal/openspec -run 'TestMakefileLintTargetAndMissingToolDiagnostic|TestGitHubActionsCIWorkflow'`.

- [x] 3. **Инвентаризация и устранение всех 7 результатов `govulncheck ./...`:**
  - Выполнить `govulncheck -show verbose ./...` и зафиксировать полный перечень уязвимостей вызываемого кода, затронутых модулей и версий исправления.
  - Обновить уязвимые зависимости в `go.mod` / `go.sum` с помощью `go get <module>@<patched-version>` и `go mod tidy` (при stdlib CVE -- после согласования обновить patch-версию `go` в `go.mod`).
  - Не отключать и не ослаблять `govulncheck` в `Makefile` или `.github/workflows/ci.yml`.
  - Проверить: `govulncheck ./...` завершается с кодом возврата `0` и нулем уязвимостей в вызываемом коде.

- [x] 4. **Полная штатная верификация и проверка регрессий:**
  - Выполнить полный набор проверок: `make check` (`golangci-lint`, `govulncheck ./...`, `go vet ./...`, `go test -race ./...`, `go test -race -tags pagesgen ./scripts`, `ctx spec validate --dir .`) и `ctx agent arch check --dir .`.
  - Если в шаге 3 обновлялись драйверы PostgreSQL/миграций/очередей (`pgx/v5`, `goose/v3`, `river`), прогнать `SDD_TEST_POSTGRES_DSN='postgres://...' make test-postgres` на одноразовом контейнере `postgres:17` и удалить временный контейнер.
  - Проверить `git status` на отсутствие временных артефактов (`_site/`, `docs/site/index.html` и т.п.) и герметичность прогона относительно `~/.ctx` и `.worktrees/`.

## Scenario -> Test Mapping

| OpenSpec Scenario | Тест / Проверка | Что проверяется |
| --- | --- | --- |
| Генератор GitHub Pages собирает актуальный артефакт с install.sh и install.ps1 в t.TempDir() | `TestGitHubReleaseAndPagesConfiguration` (`cmd/ctx-serve/github_installer_test.go`) | Отсутствие `docs/site/index.html`, запуск `scripts/gen_pages.go` в `t.TempDir()`, наличие `install.sh`/`install.ps1` в `index.html`, побайтное совпадение скопированных скриптов, наличие `.nojekyll` и валидного `search-index.json`, сохранение проверок `Makefile`/`release.yml`/`pages.yml`/`install.ps1` |
| Появление устаревшего docs/site/index.html или дефект артефакта Pages отклоняются fail-closed | `TestGitHubPagesArtifactValidation_FailClosed` (`cmd/ctx-serve/github_installer_test.go`) | Fail-closed отказ на фикстурах в `t.TempDir()` при наличии `docs/site/index.html`, пропаже маркера `install.sh`/`install.ps1` в `index.html`, отсутствии файла установщика или расхождении его содержимого с `scripts/` |
| Полный прогон make test и CI включает тесты scripts с тегом pagesgen | `TestMakefileLintTargetAndMissingToolDiagnostic`, `TestGitHubActionsCIWorkflow` (`internal/openspec/ci_lint_config_test.go`) + `go test -race -tags pagesgen ./scripts` | Наличие `go test -race -tags pagesgen ./scripts` в `Makefile` и `.github/workflows/ci.yml` и прохождение всех тестов `scripts/gen_pages_test.go` |
| govulncheck и make check завершаются успешно с нулем уязвимостей в вызываемом коде | `govulncheck ./...` + `make check` | Код возврата `0` и 0 уязвимостей вызываемого кода в `govulncheck ./...`; зеленое прохождение `make lint`, `make test`, `make spec-validate` |
| Отсутствие или поломка сканирования vulncheck отклоняется тестами контракта CI | `TestMakefileLintTargetAndMissingToolDiagnostic`, `TestGitHubActionsCIWorkflow` (`internal/openspec/ci_lint_config_test.go`) | Наличие `govulncheck` в `Makefile` (`lint:`) и джобы `vulncheck` с `govulncheck ./...` и `permissions: contents: read` в `.github/workflows/ci.yml` |
| Обновление зависимостей сохраняет C3-границы архитектуры и stdlib_only пакеты | `ctx agent arch check --dir .` + `go test -race ./internal/openspec -run TestArchitecture` | Отсутствие нарушений `allowed_imports` и `stdlib_only` в `openspec/architecture.yaml` после обновления `go.mod` / `go.sum` |

## Команды верификации

```bash
go test -race -v ./cmd/ctx-serve -run 'TestGitHubReleaseAndPagesConfiguration|TestGitHubPagesArtifactValidation'
go test -race -tags pagesgen -v ./scripts
go test -race -v ./internal/openspec -run 'TestMakefileLintTargetAndMissingToolDiagnostic|TestGitHubActionsCIWorkflow'
govulncheck -show verbose ./...
make check
ctx agent spec validate --dir . --change ci-pages-check-and-deps-update
ctx agent arch check --dir .
```
