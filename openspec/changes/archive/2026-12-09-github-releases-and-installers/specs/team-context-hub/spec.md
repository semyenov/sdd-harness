# Delta Specification: team-context-hub

## ADDED Requirements

### Requirement: Кросс-платформенная сборка и публикация GitHub Releases (macOS, Linux, Windows)
Сборка релиза (`make release`) и workflow `.github/workflows/release.yml` SHALL собирать бинарники `ctx` для `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, `windows/amd64` (`.exe`), `windows/arm64` (`.exe`), генерировать `checksums.txt` с SHA-256 и публиковать бинарники, `checksums.txt`, `install.sh` и `install.ps1` в GitHub Releases после прохождения `go vet` и `go test`.

#### Scenario: Релизный workflow включает проверки и Windows-артефакты
- GIVEN репозиторий содержит `Makefile` и `.github/workflows/release.yml`
- WHEN запускается публикация релиза по тегу `v*` или `workflow_dispatch`
- THEN сначала выполняются `go vet ./...` и `go test ./...`
- AND в ассеты релиза попадают `ctx-windows-amd64.exe`, `ctx-windows-arm64.exe`, бинарники macOS/Linux, `checksums.txt`, `install.sh` и `install.ps1`

### Requirement: Автономные установщики с fail-closed проверкой SHA-256
Установщики `scripts/install.sh` (macOS/Linux) и `scripts/install.ps1` (Windows) MUST загружать целевой бинарник и `checksums.txt` из GitHub Releases (или `CTX_BASE_URL`), проверять совпадение SHA-256 в режиме fail-closed и устанавливать бинарник только при успешной проверке.

#### Scenario: Успешная установка через scripts/install.sh с проверкой SHA-256
- GIVEN `CTX_BASE_URL` отдает бинарник `ctx-<os>-<arch>` и корректный `checksums.txt`
- WHEN выполняется `scripts/install.sh` с `CTX_INSTALL_DIR` во временном каталоге
- THEN скрипт завершается с кодом `0` и устанавливает исполняемый файл `ctx` в `CTX_INSTALL_DIR`

#### Scenario: Fail-closed отказ при несовпадении SHA-256
- GIVEN `CTX_BASE_URL` отдает бинарник `ctx-<os>-<arch>` и `checksums.txt` с неверной контрольной суммой
- WHEN выполняется `scripts/install.sh`
- THEN скрипт завершается с ненулевым кодом и не устанавливает бинарник в `CTX_INSTALL_DIR`

### Requirement: Публикация страницы установки и скриптов на GitHub Pages
Workflow `.github/workflows/pages.yml` SHALL публиковать на GitHub Pages статическую страницу `docs/site/index.html` вместе с копиями `scripts/install.sh` (`/install.sh`) и `scripts/install.ps1` (`/install.ps1`) при обновлении ветки `main`, публикации тега `v*` или ручном запуске `workflow_dispatch`.

#### Scenario: Сборка артефакта GitHub Pages включает index.html, install.sh и install.ps1
- GIVEN в репозитории присутствуют `.github/workflows/pages.yml`, `docs/site/index.html`, `scripts/install.sh` и `scripts/install.ps1`
- WHEN запускается workflow `pages.yml`
- THEN в артефакт GitHub Pages включаются `index.html`, `install.sh`, `install.ps1` и `.nojekyll` и выполняется деплой через `actions/deploy-pages`
