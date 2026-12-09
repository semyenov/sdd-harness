# Tasks: github-releases-and-installers

- [x] 1. Расширить таргет `release` в `Makefile` (добавить `windows/amd64`, `windows/arm64`, `ctx-serve` для darwin/windows и копирование `install.sh`/`install.ps1`).
- [x] 2. Создать `scripts/install.sh` (macOS/Linux, GitHub Releases, `CTX_VERSION`, `GITHUB_TOKEN`, fail-closed SHA-256 проверка).
- [x] 3. Создать `scripts/install.ps1` (Windows `amd64`/`arm64`, GitHub Releases, `$env:CTX_VERSION`, `$env:GITHUB_TOKEN`, fail-closed SHA-256 проверка, добавление в User `PATH`).
- [x] 4. Обновить `.github/workflows/release.yml` (шаг `go vet`/`go test`, публикация для `v*` и `workflow_dispatch`, прикрепление `install.sh` и `install.ps1`).
- [x] 5. Добавить `docs/site/index.html` и `.github/workflows/pages.yml` для публикации посадочной страницы, `/install.sh` и `/install.ps1` на GitHub Pages.
- [x] 6. Добавить герметичные тесты установщика, релизной и Pages-конфигурации в `cmd/ctx-serve/github_installer_test.go`, прогнать `sh -n scripts/install.sh`, `ctx agent check --dir <wt>` и `ctx agent arch check --dir <wt>`.
