# Tasks: Документация, CHANGELOG и устранение lint-замечаний для релиза v0.5.0

## Вертикальные срезы реализации

- [x] 1. **Устранить 4 предсуществующих lint-замечания в Go-коде:**
  - В `cmd/ctx-serve/github_installer_test.go`:
    - на строке 170 разделить `err == nil` и `err != nil` в проверке `legacyIndex` и обернуть ненулевую ошибку через `%w` (`errorlint`);
    - на строках 205 и 217 заменить `fmt.Errorf` со статическими строками на `errors.New` (`perfsprint`), добавив импорт `"errors"`.
  - В `internal/sources/confluence/client.go`:
    - заменить `math/rand/v2` в `backoffDelay` (строка 398) на stdlib-хелпер `cryptoJitterFactor()` поверх `crypto/rand` и `encoding/binary`, сохраняющий диапазон `[0.5, 1.0]` и fallback `0.75` при ошибке чтения энтропии (`gosec G404`).
  - Проверить:
    - `go test -race -v ./cmd/ctx-serve -run 'TestGitHubReleaseAndPagesConfiguration|TestGitHubPagesArtifactValidation'`
    - `go test -race -v ./internal/sources/confluence/...`
    - `golangci-lint run ./cmd/ctx-serve/... ./internal/sources/confluence/...`

- [x] 2. **Создать `CHANGELOG.md` для релиза `v0.5.0`:**
  - Создать `CHANGELOG.md` в формате Keep a Changelog с подтвержденной по `git log v0.4.0..HEAD` сводкой релиза `v0.5.0` по 4 блокам:
    - Security & Governance Hardening;
    - PostgreSQL 17 & Sync Reliability;
    - Сквозная связность C1-C4, Specs, Tasks и URLs (Волны 1-4 + `sdd-101`);
    - CLI, Harness & Docker.
  - Проверить отсутствие секретов, PII и декоративных символов.

- [x] 3. **Актуализировать `README.md` и документацию в `docs/` под возможности `v0.5.0`:**
  - Обновить `README.md` (возможности `v0.5.0`, ссылка на `CHANGELOG.md`, пример `make release VERSION=v0.5.0`).
  - Обновить `docs/README.md` (обзор возможностей `v0.5.0`, ссылка на `CHANGELOG.md`, актуальная навигация).
  - Обновить `docs/architecture.md` (единые канонические URL `/<project>/<repo>/...` и `/revisions/<rev>`, C1-C4 трассировщик и 4 вида `EdgeEvidenceKind` + `ReverseResolveC4`, `task_spec_links` / `admissions` / `TaskTraceabilityService`, надежность PG 17 и структурированные ошибки River/reconciler).
  - Обновить `docs/workflow-and-collaboration.md` (связка задач со спеками/сценариями/admissions, 3 факта завершения `0e838558`, сводка продолжения `adea3ba4`, ADR-линковка, fail-fast поведение `ctx agent start`).
  - Обновить `docs/security-and-resilience.md` (санитизация PAT в `/api/v1/sources`, RBAC `/repos/register` и `/adrs/{id}/approve`, `/mcp` `WithActorIdentity`, `/install.sh` Host allowlist + Windows `.exe`, single-instance `flock` демона, symlink/shell/Stop-gate audit hardening, OOM caps, редакция PII в заголовках коннекторов, криптостойкий джиттер retry в Confluence DC).
  - Обновить `docs/ROADMAP.md` (статусы выполненных волн и `improve-git-pages-docs`, готовность релиза `v0.5.0`).
  - Проверить совместимость с генератором GitHub Pages: `go test -race -tags pagesgen -v ./scripts`.

- [x] 4. **Полная штатная верификация и контроль границ файлов:**
  - Выполнить `make check` (`golangci-lint run ./...`, `govulncheck ./...`, `go vet ./...`, `go test -race ./...`, `go test -race -tags pagesgen ./scripts`, `ctx spec validate --dir .`).
  - Выполнить `ctx agent arch check --dir .`.
  - Выполнить `ctx agent spec validate --dir . --change docs-and-release-v050-prep`.
  - Проверить `git status` и `git diff --name-only` на строгое соблюдение `owned_paths` и отсутствие временных файлов в репозитории или хостовом `~/.ctx` / `.worktrees/`.

## Scenario -> Test Mapping

| OpenSpec Scenario | Тест / Проверка | Что проверяется |
| --- | --- | --- |
| Проверка CHANGELOG.md для релиза v0.5.0 по фактической истории git | Ручная сверка с `git log v0.4.0..HEAD` + проверка секций `CHANGELOG.md` | Формат Keep a Changelog, наличие секции `v0.5.0` и всех 4 тематических блоков без неподтвержденных фич и утечек секретов/PII |
| Обновленная документация docs/ собирается генератором GitHub Pages без битых ссылок | `go test -race -tags pagesgen -v ./scripts` + `go test -race -v ./cmd/ctx-serve -run 'TestGitHubReleaseAndPagesConfiguration'` | Отсутствие битых локальных ссылок, корректная генерация `docs/roadmap.html`, ADR и `search-index.json`, актуальные разделы `v0.5.0` |
| Отсутствие замечаний errorlint и perfsprint в github_installer_test.go | `golangci-lint run ./cmd/ctx-serve/...` + `go test -race -v ./cmd/ctx-serve -run 'TestGitHubPagesArtifactValidation'` | Корректное оборачивание ошибки `%w`, `errors.New` для статических ошибок и сохранение fail-closed тестов |
| Криптостойкий джиттер retry/backoff в Confluence-клиенте без gosec G404 | `golangci-lint run ./internal/sources/confluence/...` + `go test -race -v ./internal/sources/confluence/...` | Отсутствие импорта `math/rand/v2` и срабатываний `gosec G404`, сохранение диапазона джиттера `[0.5, 1.0]` и прохождение всех тестов retry/pagination |
| Полный прогон make check и arch check завершается без ошибок перед релизом v0.5.0 | `make check` + `ctx agent arch check --dir .` | Зеленый статус `golangci-lint`, `govulncheck`, `go vet`, `go test -race`, `pagesgen` и OpenSpec/C3-проверок |

## Команды верификации

```bash
go test -race -v ./cmd/ctx-serve -run 'TestGitHubReleaseAndPagesConfiguration|TestGitHubPagesArtifactValidation'
go test -race -v ./internal/sources/confluence/...
go test -race -tags pagesgen -v ./scripts
golangci-lint run ./...
make check
ctx agent spec validate --dir . --change docs-and-release-v050-prep
ctx agent arch check --dir .
```
