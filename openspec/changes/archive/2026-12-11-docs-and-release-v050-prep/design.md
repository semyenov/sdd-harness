# Design: Документация, CHANGELOG и устранение lint-замечаний для релиза v0.5.0

## Architecture

Изменение объединяет два строго изолированных контура подготовки релиза `v0.5.0` без влияния на параллельную Волну 4:

1. **Контур релизной и технической документации (`CHANGELOG.md`, `README.md`, `docs/*.md`):**
   - **Источник истины:** все записи `CHANGELOG.md` и обновления `docs/` опираются строго на подтвержденную историю `git log v0.4.0..HEAD`, утвержденные спецификации `openspec/specs/` и актуальную кодовую базу `main`.
   - **Формат `CHANGELOG.md`:** стандарт Keep a Changelog 1.1.0 с секцией `## [0.5.0]` и подсекциями (`Security`, `Added`, `Changed`, `Fixed`), структурированными по 4 инженерным направлениям: Security & Governance Hardening, PostgreSQL 17 & Sync Reliability, Сквозная связность C1-C4 / Specs / Tasks / URLs, и CLI / Harness / Docker.
   - **Совместимость с генератором GitHub Pages (`scripts/gen_pages.go`):**
     - Все ссылки между документами внутри `docs/` должны вести на существующие `.md`-файлы (переписываются генератором в `.html`) либо на файлы корня репозитория (например `../CHANGELOG.md`, `../openspec/architecture.yaml`), которые генератор переписывает в GitHub blob URL; тест `TestRewriteLinks_SubdirectoriesAndRepoBlobURLs` в `scripts/gen_pages_test.go` механически проверяет отсутствие битых локальных ссылок и непереписанных `.md`-ссылок.
     - Заголовок `docs/ROADMAP.md` обязан сохранять маркер `"Дорожная карта"`, проверяемый `TestGenerateSite_IncludesRoadmapADRsAndDynamicCounter`.
     - Внутренние Mermaid-диаграммы и GitHub Alerts (`> [!NOTE]`, `> [!IMPORTANT]`, `> [!TIP]`) оформляются строго в поддерживаемом синтаксисе без HTML-тегов и декоративных символов.
   - **Безопасность документации:** запрещено приводить реальные или похожие на настоящие токены, PAT, пароли, приватные ключи или сырые PII в примерах; используются только нейтральные плейсхолдеры вида `<one-time-token>` или обезличенные идентификаторы.

2. **Контур закрытия 4 предсуществующих lint-замечаний (`cmd/ctx-serve/github_installer_test.go`, `internal/sources/confluence/client.go`):**
   - **Соответствие C3-границам `openspec/architecture.yaml`:**
     - `cmd/ctx-serve/github_installer_test.go` (компонент `cmd-ctx-serve`): тестовый файл использует только стандартную библиотеку Go; добавление stdlib-пакета `errors` не меняет граф зависимостей.
     - `internal/sources/confluence/client.go` (компонент `sources`): замена `math/rand/v2` на `crypto/rand` и `encoding/binary` использует исключительно Go stdlib и не нарушает `allowed_imports` и инвариант `stdlib_only` других компонентов.
   - **Граница OpenViking AGPL-3.0 и изоляция данных:** изменение не добавляет прямой записи в `viking://resources/`, не меняет HTTP/MCP/wire-контракты, схему PostgreSQL 17 и не затрагивает локальный `~/.ctx/`.
   - **Детали исправления `errorlint` и `perfsprint` (`cmd/ctx-serve/github_installer_test.go`):**
     - В `validateGitHubPagesArtifact` при проверке отсутствия устаревшего `docs/site/index.html` (`os.Stat(legacyIndex)`): если `err == nil` (файл существует), возвращать явную ошибку без оборачивания `nil`; если `err != nil` и `!os.IsNotExist(err)`, оборачивать ошибку через `%w` (`fmt.Errorf("... (stat err=%w)", ..., err)`).
     - Для статических ошибок без аргументов (`generated .nojekyll must be a file` и `generated search-index.json must not be empty`) заменить `fmt.Errorf(...)` на `errors.New(...)`.
   - **Детали исправления `gosec G404` (`internal/sources/confluence/client.go`):**
     - Выделить неэкспортируемую функцию `cryptoJitterFactor() float64`, читающую 8 байт из `crypto/rand.Read`, преобразующую старшие 53 бита `binary.BigEndian.Uint64(b[:]) >> 11` в равномерное число с плавающей точкой в `[0.0, 1.0)` и масштабирующую его в `[0.5, 1.0]`: `0.5 + (float64(u)/(1<<53))*0.5`.
     - **Поведение при ошибке источника энтропии:** при маловероятной ошибке `crypto/rand.Read` функция детерминированно возвращает середину диапазона `0.75` (fail-safe без паники и без выхода за контракт `[0.5, 1.0]`).
     - Импорт `math/rand/v2` полностью удаляется из `internal/sources/confluence/client.go`, благодаря чему `gosec G404` не срабатывает без использования `//nolint`.

## Code Map

| Файл | Назначение изменений |
| --- | --- |
| `CHANGELOG.md` | Новый файл истории релизов (Keep a Changelog) со сводкой `v0.5.0` по `git log v0.4.0..HEAD` |
| `README.md` | Обновление витрины ключевых возможностей до `v0.5.0`, ссылка на `CHANGELOG.md` и актуализация примера `make release` |
| `docs/README.md` | Актуализация обзора возможностей `v0.5.0`, ключевых метрик/инвариантов и карты документации |
| `docs/architecture.md` | Отражение канонических URL `/<project>/<repo>/...` и `/revisions/<rev>`, C1-C4 трассировщика (`EdgeEvidenceKind`, `ReverseResolveC4`), `task_spec_links` / `admissions` / `TaskTraceabilityService`, структурированных ошибок River/reconciler и надежности PG 17 |
| `docs/workflow-and-collaboration.md` | Отражение связки `task_spec_links` и доказательств сценариев, 3 фактов завершения (`0e838558`), сводки продолжения (`adea3ba4`), ADR-линковки и обновленного поведения `ctx agent start` / `checkpoint` / `finish` |
| `docs/security-and-resilience.md` | Отражение новых гарантий `v0.5.0`: санитизация PAT в `/api/v1/sources`, RBAC `/repos/register` и `/adrs/{id}/approve`, `/mcp` `WithActorIdentity`, `/install.sh` Host allowlist + Windows `.exe`, single-instance `flock` демона, symlink/shell/Stop-gate audit hardening, OOM caps, редакция PII в заголовках коннекторов, Confluence retry/backoff с `crypto/rand` джиттером |
| `docs/ROADMAP.md` | Обновление статусов завершенных инициатив (`improve-git-pages-docs`, Волны 1-4, `sdd-101`, подготовка `v0.5.0`) |
| `cmd/ctx-serve/github_installer_test.go` | Исправление `errorlint` (`%w` при `err != nil`, чистая ветка `err == nil`) и `perfsprint` (`errors.New` на строках 205 и 217) |
| `internal/sources/confluence/client.go` | Замена `math/rand/v2` на `cryptoJitterFactor()` поверх `crypto/rand` (`encoding/binary`) для устранения `gosec G404` |

## Spec Change Log

<!-- Пусто на момент создания спецификации -->

## Review Triage Log

- **[patch] Blind Hunter (пунктуация в `README.md`):** в измененной строке шапки `README.md` сохранялся неклавиатурный разделитель middle-dot (`·`) из исходного текста; заменен на стандартный `|`.
- **[checked] Blind Hunter (границы `owned_paths` и `//nolint`):** подтверждено по `git status --short`, что изменены строго 9 файлов из `owned_paths` плюс пакет `openspec/changes/docs-and-release-v050-prep/`; директивы `//nolint` не добавлялись, `SpecSHA256` дельта-спецификации не менялся.
- **[checked] Edge Case Hunter (`cmd/ctx-serve/github_installer_test.go:170`):** раздельная ветка `err == nil` исключает артефакт `%!w(<nil>)` при реальном наличии `docs/site/index.html`, а ветка `err != nil` корректно оборачивает ошибку `os.Stat` через `%w` (`errorlint`), при этом все fail-closed тесты проходят.
- **[checked] Edge Case Hunter (`internal/sources/confluence/client.go:398`):** `cryptoJitterFactor()` в `retryDelay` использует `crypto/rand` + `encoding/binary` (`uint64 >> 11` / `1<<53`), гарантированно оставаясь в диапазоне `[0.5, 1.0]` и безопасно возвращая `0.75` при ошибке чтения энтропии; импорт `math/rand/v2` удален, `gosec G404` чист.
- **[checked] Edge Case Hunter (`docs/` и GitHub Pages):** `go test -race -tags pagesgen ./scripts` и `TestGitHubReleaseAndPagesConfiguration` подтвердили отсутствие битых локальных ссылок, корректный rewrite `../CHANGELOG.md` в GitHub blob URL и валидный `search-index.json`.

## Verification Strategy

1. **Валидация OpenSpec и C3-границ:**
   - `ctx agent spec validate --dir . --change docs-and-release-v050-prep`
   - `ctx agent arch check --dir .`
2. **Точечные тесты исправленных Go-файлов:**
   - `go test -race -v ./cmd/ctx-serve -run 'TestGitHubReleaseAndPagesConfiguration|TestGitHubPagesArtifactValidation'`
   - `go test -race -v ./internal/sources/confluence/...`
3. **Проверка генератора GitHub Pages и ссылок в `docs/`:**
   - `go test -race -tags pagesgen -v ./scripts`
4. **Проверка линтеров и полной сборки релиза:**
   - `golangci-lint run ./...` (0 замечаний, включая `errorlint`, `perfsprint`, `gosec G404`)
   - `make check` (`lint` + `test` + `spec-validate`)
5. **Проверка границ изменения и гигиены:**
   - `git diff --name-only` подтверждает изменения строго в пределах `owned_paths` и `openspec/changes/docs-and-release-v050-prep/`.
   - Все тесты герметичны (`t.TempDir()`, без модификации `~/.ctx` или `.worktrees/`).
