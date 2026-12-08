# Capability: fix-arch-and-hxboost-assets

## ADDED Requirements

### Requirement: Автоперезагрузка страницы при смене версии статических ассетов на `hx-boost`-переходах
When пользователь переходит по `hx-boost`-ссылке после пересборки `control-plane` и хэш `/assets/styles.<hash>.css` или `/assets/ui_enhance.<hash>.js` в ответе сервера отличается от загруженного в текущем `<head>`, `ui_enhance.js` SHALL отменить подмену `<body>` и выполнить полную навигацию `window.location.assign(...)`.

#### Scenario: Несовпадение хэша `styles.<hash>.css` при `hx-boost` вызывает полную перезагрузку
- **GIVEN** открытая вкладка со старым `/assets/styles.<old>.css` в `<head>`
- **WHEN** `htmx:beforeSwap` получает boosted HTML-ответ со ссылкой на `/assets/styles.<new>.css`
- **THEN** swap отменяется (`shouldSwap = false`) и выполняется полная загрузка URL с новым `<head>`

### Requirement: Разрешение зависимости `harness -> gitops` в `openspec/architecture.yaml`
When выполняется `CheckArchitecture` на `sdd-harness`, компонент `harness` SHALL иметь `gitops` в `allowed_imports` и проверка C3 SHALL возвращать `c3_status="passed"`.

#### Scenario: `TestCheckArchitectureSddHarness` проходит на актуальном `main`
- **GIVEN** `openspec/architecture.yaml` с `gitops` в `harness.allowed_imports`
- **WHEN** запускается `CheckArchitecture` на корне репозитория
- **THEN** `ManifestValid == true`, `C3Status == "passed"`, `len(Violations) == 0`
