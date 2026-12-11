# Delta Spec: openspec-governance

## ADDED Requirements

### Requirement: Релизная документация и CHANGELOG в формате Keep a Changelog для релиза v0.5.0

Репозиторий MUST содержать файл `CHANGELOG.md` в формате Keep a Changelog с разделом `v0.5.0`, сформированным строго по подтвержденной истории `git log v0.4.0..HEAD` и структурированным по направлениям: Security & Governance Hardening, PostgreSQL 17 & Sync Reliability, Сквозная связность C1-C4 / Specs / Tasks / URLs (Волны 1-4 и `sdd-101`), а также CLI, Harness & Docker. Документация в `README.md`, `docs/README.md`, `docs/architecture.md`, `docs/workflow-and-collaboration.md`, `docs/security-and-resilience.md` и `docs/ROADMAP.md` MUST отражать ключевые возможности и гарантии `v0.5.0` (единые канонические URL `/<project>/<repo>/...` и `/revisions/<rev>`, C1-C4 трассировщик и основания ребер `EdgeEvidenceKind` / `ReverseResolveC4`, `task_spec_links` / сценарии / `admissions`, 3 факта завершения, сводку продолжения и усиление безопасности), MUST NOT содержать сырые секреты или PII, и MUST успешно собираться генератором GitHub Pages (`scripts/gen_pages.go`) без битых локальных ссылок.

#### Scenario: Проверка CHANGELOG.md для релиза v0.5.0 по фактической истории git
- **GIVEN** репозиторий в состоянии подготовки релиза `v0.5.0` с коммитами `v0.4.0..HEAD`
- **WHEN** проверяется файл `CHANGELOG.md`
- **THEN** файл соответствует структуре Keep a Changelog и содержит раздел `v0.5.0` со всеми четырьмя тематическими направлениями изменений, подтвержденными историей `git log v0.4.0..HEAD`
- **AND** текст `CHANGELOG.md` не содержит секретов, сырых PII или декоративных символов

#### Scenario: Обновленная документация docs/ собирается генератором GitHub Pages без битых ссылок
- **GIVEN** обновленные файлы `README.md`, `docs/README.md`, `docs/architecture.md`, `docs/workflow-and-collaboration.md`, `docs/security-and-resilience.md` и `docs/ROADMAP.md`
- **WHEN** выполняется `go test -race -tags pagesgen ./scripts` и `go test -race ./cmd/ctx-serve -run TestGitHubReleaseAndPagesConfiguration`
- **THEN** генератор `scripts/gen_pages.go` собирает сайт в герметичный временный каталог без ошибок, предупреждений о битых ссылках или непереписанных `.md`-ссылок
- **AND** сгенерированные `docs/roadmap.html`, страницы документации и `search-index.json` проходят все проверки `scripts/gen_pages_test.go`

### Requirement: Чистое прохождение линтеров перед релизом v0.5.0 (errorlint, perfsprint, gosec G404)

Тестовый хелпер `validateGitHubPagesArtifact` в `cmd/ctx-serve/github_installer_test.go` MUST оборачивать ненулевые ошибки `os.Stat` с помощью `%w` (с отдельной обработкой случая `err == nil`) и использовать `errors.New` для статических сообщений об ошибках без аргументов форматирования, чтобы исключить замечания `errorlint` и `perfsprint` при сохранении fail-closed поведения. Расчет джиттера retry/backoff в `internal/sources/confluence/client.go` MUST использовать криптостойкий источник случайности из стандартной библиотеки (`crypto/rand`) с диапазоном множителя `[0.5, 1.0]` и безопасным fallback при ошибке чтения энтропии, не импортируя `math/rand/v2` и не вызывая `gosec G404` без `//nolint`.

#### Scenario: Отсутствие замечаний errorlint и perfsprint в github_installer_test.go
- **GIVEN** обновленный файл `cmd/ctx-serve/github_installer_test.go`
- **WHEN** выполняются `golangci-lint run ./cmd/ctx-serve/...` и `go test -race ./cmd/ctx-serve -run 'TestGitHubReleaseAndPagesConfiguration|TestGitHubPagesArtifactValidation'`
- **THEN** линтер завершается с кодом возврата `0` без замечаний `errorlint` и `perfsprint`
- **AND** все позитивные и fail-closed негативные тесты проверки артефакта GitHub Pages проходят успешно

#### Scenario: Криптостойкий джиттер retry/backoff в Confluence-клиенте без gosec G404
- **GIVEN** обновленный `internal/sources/confluence/client.go` с хелпером джиттера на базе `crypto/rand`
- **WHEN** выполняются `golangci-lint run ./internal/sources/confluence/...` и `go test -race ./internal/sources/confluence/...`
- **THEN** линтер завершается с кодом возврата `0` без замечаний `gosec G404` и без директив `//nolint`
- **AND** вычисляемая задержка backoff остается в пределах `[0.5 * delay, 1.0 * delay]`, а все тесты пагинации и retry/backoff клиента Confluence проходят успешно

#### Scenario: Полный прогон make check и arch check завершается без ошибок перед релизом v0.5.0
- **GIVEN** применены все изменения документации и исправления 4 lint-замечаний в рамках `docs-and-release-v050-prep`
- **WHEN** выполняются `make check` и `ctx agent arch check --dir .`
- **THEN** `golangci-lint run ./...`, `govulncheck ./...`, `go vet ./...`, `go test -race ./...`, `go test -race -tags pagesgen ./scripts`, `ctx agent spec validate --dir .` и `ctx agent arch check --dir .` завершаются с кодом возврата `0`
