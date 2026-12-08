---
wave: 1
depends_on: []
owned_paths:
  - openspec/architecture.yaml
  - internal/api/
---

# Proposal: Синхронизация `architecture.yaml` (`harness -> gitops`) и автоперезагрузка при смене хэша ассетов в `hx-boost` (`fix-arch-and-hxboost-assets`)

## Why

1. Коммит `0671452` (`fix(gitops,harness)`) добавил легитимный импорт `internal/gitops` в `internal/harness`, из-за чего C3 фитнес-функция `TestCheckArchitectureSddHarness` на `main` падает с `forbidden_import` до обновления `openspec/architecture.yaml`.
2. Топбар веб-UI использует `hx-boost="true"`, который подменяет только `<body>` и не обновляет `<head>` (`<link rel="stylesheet" href="/assets/styles.<hash>.css">` и `<script src="/assets/ui_enhance.<hash>.js">`). После пересборки и перезапуска `sdd-control-plane` открытая вкладка продолжает рендерить новые HTML-страницы (например, `/agents`) со старым CSS без новых классов, ломая верстку до ручного `Cmd+R`.

## What Changes

1. В `openspec/architecture.yaml` добавить `gitops` в `allowed_imports` компонента `harness`.
2. В `internal/api/templates/ui_enhance.js` добавить обработчик `htmx:beforeSwap` для `hx-boost` навигации:
   - Сравнивать путь `/assets/styles.<hash>.css` (и `/assets/ui_enhance.<hash>.js`) в пришедшем HTML-ответе с текущим `<link rel="stylesheet">` / `<script>` в документе.
   - При несовпадении хэша отменять partial swap (`evt.detail.shouldSwap = false`) и выполнять полную навигацию (`window.location.assign(...)`), чтобы браузер подгрузил актуальные стили и скрипты из нового `<head>`.
3. Добавить автоматизированный тест в `internal/api/editorial_ui_test.go`, проверяющий наличие механизма сверки хэша ассетов в `ui_enhance.js`, и прогнать `go test -race ./internal/openspec/...` и `go test ./internal/api/...`.

## Impact

- `openspec/architecture.yaml`
- `internal/api/templates/ui_enhance.js`
- `internal/api/editorial_ui_test.go`
