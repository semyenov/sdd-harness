---
wave: 1
depends_on: []
owned_paths:
  - README.md
---

# Proposal: Актуализация `README.md` под 2 бинарника (`ctx` + `ctx-serve`), релизы, онбординг команды и C4/Multi-Repo (`docs-readme-two-binaries-and-c4`)

## Why

`README.md` описывает старую архитектуру из 4 бинарников (`ctx`, `harnessd`, `harness-hook`, `control-plane`) и ручной установки через `git clone` + Go + `make install-local`. За последние итерации проект перешел на 2 бинарника (`ctx` и `ctx-serve`), обзавелся `make release` + `.github/workflows/release.yml`, `/install.sh`, `ctx setup`/`init`/`upgrade`/`doctor --fix`, уведомлениями ОС, исполняемой C4-архитектурой (`openspec/architecture.yaml`, `ctx agent arch`) и Multi-Repo фундаментом.

## What Changes

1. Обновить `README.md`:
   - Быстрый старт для нового коллеги (2 команды: `curl -fsSL <url>/install.sh | sh` и `ctx setup --url <url> --token-stdin` или кнопка из `/team`).
   - Архитектура 2 бинарников (`ctx` с `ctx hook`, `ctx daemon`, `argv[0]` BusyBox-совместимостью и `ctx-serve` с `/install.sh`, `/downloads`, `/api/v1/version`, `X-SDD-Version`).
   - Сборка релизов (`make release`, GitHub Actions `.github/workflows/release.yml`) и самообновление (`ctx upgrade`).
   - Работа в любом репозитории (`ctx init`, `ctx init --local`, `ctx doctor --fix`, desktop-уведомления `SDD_DESKTOP_NOTIFY`).
   - Исполняемая C4-архитектура (`openspec/architecture.yaml`, `ctx agent arch init|check`, `ctx agent repo sync|list|graph`, `/architecture`).

## Impact

- `README.md`
