---
wave: 1
owned_paths:
  - cmd/ctx-serve/github_installer_test.go
  - go.mod
  - go.sum
  - Makefile
  - .github/workflows/ci.yml
  - internal/openspec/ci_lint_config_test.go
depends_on: []
---

# Proposal: Полные проверки CTX на main -- совмещение проверки GitHub Pages с генератором и обновление уязвимых зависимостей

Источник: утвержденное командное предложение `b2efa489-b613-4dd6-ad6d-3812d62e1b77` ("Полные проверки CTX на main: совместить проверку GitHub Pages с генератором и обновить уязвимые зависимости").

## Why

На актуальном `main` (`c1d6bb5`) штатный цикл полной верификации (`make check` и CI workflow `.github/workflows/ci.yml`) не проходит из-за двух независимых проблем, выявленных при проверке SDD-98:

1. **Противоречивая проверка артефакта GitHub Pages:**
   - В ходе модернизации генератора GitHub Pages (`improve-git-pages-docs`, коммит `21ea0a2`) устаревший статический файл `docs/site/index.html` был намеренно удален, а `.github/workflows/pages.yml` собирает сайт динамически командой `go run ./scripts/gen_pages.go -out _site`.
   - Тест `scripts/gen_pages_test.go:157-160` явно требует отсутствия `docs/site/index.html` в репозитории.
   - При этом `TestGitHubReleaseAndPagesConfiguration` в `cmd/ctx-serve/github_installer_test.go:128-139` по-прежнему пытается прочитать `docs/site/index.html` и падает на `go test -race ./...`.
   - Кроме того, `scripts/gen_pages.go` и `scripts/gen_pages_test.go` помечены build-тегом `//go:build pagesgen`, поэтому штатные цели `make test` (`go test -race ./...`) и джоба `test-and-spec` в `.github/workflows/ci.yml` не запускают тесты генератора Pages, что позволило двум тестам разойтись незаметно.

2. **Блокировка `make check` в `govulncheck`:**
   - Цель `make lint` (вызываемая из `make check`) и джоба `vulncheck` в `.github/workflows/ci.yml` запускают `govulncheck ./...`.
   - На `main` (`c1d6bb5`) `govulncheck ./...` останавливает сборку с 7 результатами для вызываемого кода, из-за чего ни локальный `make check`, ни CI на `main` не могут завершиться зелеными без обхода проверок безопасности.

## What Changes

1. **Совмещение теста GitHub Pages с актуальным генератором (`cmd/ctx-serve/github_installer_test.go`):**
   - Удалить ожидание устаревшего файла `docs/site/index.html` из `TestGitHubReleaseAndPagesConfiguration` и заменить его проверкой отсутствия `docs/site/index.html` в репозитории (синхронно с `scripts/gen_pages_test.go`).
   - В том же тесте (или выделенной проверяемой вспомогательной функции) запускать актуальный генератор `go run ./scripts/gen_pages.go -root <repoRoot> -out <tmpDir>` в герметичный `t.TempDir()` через `os/exec` с явным срезом аргументов (без shell-интерполяции) и проверять итоговый артефакт Pages: наличие `index.html` со ссылками на `install.sh` и `install.ps1`, наличие точных копий `install.sh` и `install.ps1`, наличие `.nojekyll` и непустого `search-index.json`.
   - Добавить негативные проверки fail-closed поведения (падение проверки при появлении устаревшего `docs/site/index.html`, при ненулевом коде возврата генератора или при отсутствии/расхождении обязательных файлов установщиков в собранном артефакте).

2. **Включение тестов генератора Pages в штатный `make test` и CI (`Makefile`, `.github/workflows/ci.yml`, `internal/openspec/ci_lint_config_test.go`):**
   - Добавить запуск `go test -race -tags pagesgen ./scripts` в цель `test` в `Makefile` и в шаг верификации джобы `test-and-spec` в `.github/workflows/ci.yml`, чтобы оба тестовых контура (`cmd/ctx-serve` и `scripts/gen_pages_test.go`) проверялись вместе на каждом прогоне.
   - Обновить `internal/openspec/ci_lint_config_test.go` проверкой наличия запуска `-tags pagesgen ./scripts` и сохранения джобы `vulncheck` / вызова `govulncheck`.

3. **Устранение всех 7 результатов `govulncheck ./...` (`go.mod`, `go.sum`):**
   - Выполнить диагностику `govulncheck -show verbose ./...`, зафиксировать список всех 7 уязвимостей вызываемого кода и соответствующие модули (или стандартную библиотеку Go).
   - Обновить затронутые прямые и транзитивные зависимости в `go.mod` / `go.sum` через `go get` и `go mod tidy` (а при наличии уязвимостей в stdlib -- согласовать и обновить patch-версию `go` в `go.mod`), добившись `govulncheck ./...` с кодом возврата 0 и нулем уязвимостей в вызываемом коде.
   - Повторить полный цикл штатных проверок: `make check`, `go test -race -tags pagesgen ./scripts`, `ctx agent arch check --dir .` (и при обновлении драйверов БД -- `SDD_TEST_POSTGRES_DSN=... make test-postgres` против одноразовой БД PostgreSQL 17 с последующим удалением контейнера).

## Boundaries & Constraints

- **Always:**
  - Сохранять стек pure Go (`go 1.26+`, единый `go.mod`) и два бинарника `cmd/ctx` и `cmd/ctx-serve`, без Node.js, Bun, TypeScript или Python.
  - Сохранять C3-границы `openspec/architecture.yaml` (включая `stdlib_only` для `hookwire`, `ctxpaths`, `adapters`, `embed`) и границу OpenViking AGPL-3.0.
  - Обеспечивать герметичность всех тестов (`t.TempDir()`, `CTX_HOME`/`HOME`), не трогая хостовый `~/.ctx`, рабочие `.worktrees/` и файлы репозитория.
  - Запускать внешние команды (`go run ./scripts/gen_pages.go`) через `os/exec` с явным срезом аргументов без shell-интерполяции.
  - Использовать fail-closed подход: не скрывать ошибки генератора и не подавлять результаты `govulncheck` для вызываемого кода.
- **Ask First:**
  - Повышение мажорной версии зависимости с несовместимыми изменениями API в `cmd/` или `internal/`.
  - Повышение директивы `go` в `go.mod` выше текущей patch-линейки, если для устранения stdlib CVE требуется более новая версия Go, отсутствующая у команды/в CI.
  - Замена или удаление сторонней зависимости, если для одной из 7 уязвимостей еще не выпущен upstream-патч.
- **Never:**
  - Не возвращать устаревший файл `docs/site/index.html` в репозиторий.
  - Не отключать `govulncheck` в `Makefile` (`make lint`/`make check`) или джобу `vulncheck` в `.github/workflows/ci.yml`, и не ослаблять существующие проверки `Makefile`, `release.yml`, `pages.yml` и `install.ps1` в `TestGitHubReleaseAndPagesConfiguration`.
  - Не логировать сырые PII, учетные данные или токены в тестах и диагностическом выводе.

## Non-Goals

- Изменение визуального дизайна, структуры разделов или публикационных URL GitHub Pages (`.github/workflows/pages.yml` и шаблоны `scripts/gen_pages.go` не перепроектируются).
- Добавление новых HTTP/MCP-эндпоинтов, CLI-команд или миграций схемы PostgreSQL 17.
- Изменение инвентаризации SDD-98 или рефакторинг несвязанных пакетов.
