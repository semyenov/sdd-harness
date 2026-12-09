# Design: Кросс-платформенные GitHub Releases и установщики

## Architecture

1. **`Makefile` (`release` target):**
   - Собирает `CGO_ENABLED=0` бинарники:
     - `ctx`: `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, `windows/amd64` (`.exe`), `windows/arm64` (`.exe`).
     - `ctx-serve`: `linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64`, `windows/amd64` (`.exe`).
   - Копирует `scripts/install.sh` и `scripts/install.ps1` в `dist/$(VERSION)/`.
   - Генерирует `checksums.txt` для всех `ctx-*`.
2. **`scripts/install.sh` (POSIX sh):**
   - Переменные окружения: `CTX_GITHUB_REPO` (по умолчанию `semyenov/sdd-harness`), `CTX_VERSION` (по умолчанию `latest`), `CTX_INSTALL_DIR` (по умолчанию `$HOME/.local/bin`), `CTX_INSTALL_SERVER` (`0`/`1`), `CTX_BASE_URL` (опциональный override для локальных/тестовых зеркал), `GITHUB_TOKEN` (опционально для приватных репо).
   - Формирует URL загрузки: если `CTX_VERSION=latest` -> `https://github.com/$REPO/releases/latest/download`, иначе `https://github.com/$REPO/releases/download/$CTX_VERSION`.
   - Скачивает `checksums.txt` и целевой бинарник во временный каталог (`mktemp -d`, очистка через `trap`), сверяет SHA-256 (fail-closed), устанавливает атомарно (`mv` + `chmod +x`).
3. **`scripts/install.ps1` (Windows PowerShell 5.1+ / pwsh):**
   - Аналогичные переменные `$env:CTX_GITHUB_REPO`, `$env:CTX_VERSION`, `$env:CTX_INSTALL_DIR` (по умолчанию `$env:LOCALAPPDATA\ctx\bin`), `$env:CTX_INSTALL_SERVER`, `$env:CTX_BASE_URL`, `$env:GITHUB_TOKEN`.
   - Определяет архитектуру (`amd64` / `arm64`), скачивает `ctx-windows-<arch>.exe` и `checksums.txt`, проверяет `Get-FileHash -Algorithm SHA256` (fail-closed), копирует в `ctx.exe` и идемпотентно добавляет каталог в User `PATH`.
4. **`.github/workflows/release.yml`:**
   - Шаг `Verify (go vet + go test)` перед сборкой.
   - `make release VERSION="$VERSION"`.
   - `softprops/action-gh-release@v2` с `tag_name: ${{ env.VERSION }}` работает и для `push` тегов `v*`, и для `workflow_dispatch`, публикуя `ctx-*`, `checksums.txt`, `install.sh`, `install.ps1`.
5. **GitHub Pages (`.github/workflows/pages.yml` + `docs/site/index.html`):**
   - Собирает каталог `_site/` из `docs/site/index.html`, `scripts/install.sh` -> `_site/install.sh`, `scripts/install.ps1` -> `_site/install.ps1` и `.nojekyll`.
   - Деплоит на GitHub Pages через `actions/configure-pages@v5`, `actions/upload-pages-artifact@v3`, `actions/deploy-pages@v4` (`permissions: contents: read, pages: write, id-token: write`).

## Code Map

- `Makefile` -- расширить таргет `release` на Windows и копирование установщиков.
- `scripts/install.sh` -- POSIX-установщик с GitHub Releases и SHA-256 проверкой.
- `scripts/install.ps1` -- Windows PowerShell установщик с GitHub Releases и SHA-256 проверкой.
- `.github/workflows/release.yml` -- добавить проверки, поддержку `workflow_dispatch` и публикацию установщиков.
- `.github/workflows/pages.yml` -- сборка и деплой GitHub Pages (`index.html`, `install.sh`, `install.ps1`).
- `docs/site/index.html` -- статическая страница установки для GitHub Pages с командами для macOS/Linux и Windows.
- `cmd/ctx-serve/github_installer_test.go` -- герметичный тест `scripts/install.sh` против `httptest.Server` (успех + fail-closed SHA-256 mismatch) и проверка `Makefile`, `release.yml`, `pages.yml`, `install.ps1`, `docs/site/index.html`.

## Spec Change Log

<!-- Append-only log -->

## Review Triage Log

<!-- Append-only log -->

## Verification Strategy

- `go test ./cmd/ctx-serve/...` -- тест `scripts/install.sh` (успешная установка + отказ при подмене SHA-256) и проверка `Makefile` / `release.yml` / `install.ps1`.
- `sh -n scripts/install.sh` -- проверка синтаксиса POSIX sh.
- `ctx agent check --dir <wt>` и `ctx agent arch check --dir <wt>`.
