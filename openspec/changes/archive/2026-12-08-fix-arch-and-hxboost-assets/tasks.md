# Tasks: fix-arch-and-hxboost-assets

- [x] 1. Добавить `gitops` в `harness.allowed_imports` в `openspec/architecture.yaml` и проверить `TestCheckArchitectureSddHarness`
- [x] 2. Добавить проверку смены хэша `styles.<hash>.css` / `ui_enhance.<hash>.js` при `hx-boost` в `internal/api/templates/ui_enhance.js` и тест в `internal/api/editorial_ui_test.go`
