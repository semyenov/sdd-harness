# Proposal: Кросс-платформенные GitHub Releases и установщики (macOS, Linux, Windows)

## Why

Сейчас `.github/workflows/release.yml` собирает релизы только для macOS/Linux (без Windows), не прогоняет проверки перед публикацией, не публикует релиз при ручном запуске (`workflow_dispatch`), а в репозитории нет автономных установщиков `scripts/install.sh` и `scripts/install.ps1` для установки `ctx` напрямую из GitHub Releases с проверкой SHA-256.

## What Changes

- Расширить таргет `release` в `Makefile`:
  - Добавить сборку `ctx-windows-amd64.exe`, `ctx-windows-arm64.exe`, а также `ctx-serve-darwin-arm64`, `ctx-serve-darwin-amd64`, `ctx-serve-windows-amd64.exe`.
  - Включить `install.sh` и `install.ps1` в `dist/$(VERSION)/` и `checksums.txt`.
- Добавить POSIX-установщик `scripts/install.sh` (macOS + Linux):
  - Автоопределение OS/ARCH, загрузка `latest` или `CTX_VERSION=vX.Y.Z` из GitHub Releases (`CTX_GITHUB_REPO`, поддержка `GITHUB_TOKEN`).
  - Обязательная fail-closed проверка SHA-256 по `checksums.txt` (`sha256sum` / `shasum -a 256`).
  - Установка в `${CTX_INSTALL_DIR:-$HOME/.local/bin}/ctx` (и опционально `ctx-serve` при `CTX_INSTALL_SERVER=1`).
- Добавить PowerShell-установщик `scripts/install.ps1` (Windows 10/11, PowerShell 5.1+ / pwsh):
  - Автоопределение `amd64` / `arm64`, загрузка `ctx-windows-<arch>.exe` и `checksums.txt` из GitHub Releases (поддержка `$env:CTX_VERSION`, `$env:CTX_GITHUB_REPO`, `$env:GITHUB_TOKEN`).
  - Обязательная fail-closed проверка SHA-256 через `Get-FileHash -Algorithm SHA256`.
  - Установка в `$env:LOCALAPPDATA\ctx\bin\ctx.exe` (или `$env:CTX_INSTALL_DIR`) и идемпотентное добавление в пользовательский `PATH`.
- Обновить `.github/workflows/release.yml`:
  - Добавить шаг `go vet ./...` и `go test ./...` до сборки релиза.
  - Публиковать GitHub Release как по тегу `v*`, так и по `workflow_dispatch` (с `tag_name`), прикрепляя `ctx-*`, `checksums.txt`, `install.sh`, `install.ps1`.
- Добавить публикацию на **GitHub Pages** (`.github/workflows/pages.yml` + `docs/site/index.html`):
  - Раздавать посадочную страницу установки (`/`), а также прямые скрипты `/install.sh` и `/install.ps1` с GitHub Pages (`https://<owner>.github.io/<repo>/install.sh` и `/install.ps1`).
  - Публиковать автоматически при `push` в `main`, теге `v*` и `workflow_dispatch` через официальные `actions/configure-pages`, `actions/upload-pages-artifact`, `actions/deploy-pages`.
- Добавить автоматические тесты в Go для проверки `scripts/install.sh` (mock HTTP-сервер, успешная установка и fail-closed отказ при несовпадении SHA-256) и валидации `scripts/install.ps1`, `.github/workflows/release.yml`, `.github/workflows/pages.yml` и `docs/site/index.html`.

## Boundaries & Constraints

- **Always:**
  - Проверка SHA-256 по `checksums.txt` обязательна и работает в режиме fail-closed (при несовпадении или отсутствии записи установка прерывается с ненулевым кодом).
  - Не логировать и не выводить `GITHUB_TOKEN`.
  - Сохранять совместимость с существующим `/install.sh` в `cmd/ctx-serve/downloads.go`.
- **Ask First:**
  - Изменение имени репозитория по умолчанию (сейчас `semyenov/sdd-harness` из `openspec/architecture.yaml`) или переход на сторонние инструменты вроде GoReleaser.
- **Never:**
  - Не отключать проверку SHA-256 и не устанавливать неподтвержденные бинарники.
  - Не добавлять Node.js/Python зависимости в установщики или workflow.

## Non-Goals

- Публикация в Homebrew Tap, Winget или Chocolatey (может быть отдельной задачей).
- Изменение логики `/install.sh` в `cmd/ctx-serve/downloads.go`.
