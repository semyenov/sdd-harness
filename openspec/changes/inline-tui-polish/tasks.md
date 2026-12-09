# Tasks: inline-tui-polish

## Phase 1: Implementation

- [x] **1.1 Обновить 5-цветную палитру CTX в `theme.go`**
  - Заменить сине-циановые цвета на Warm Stone, Terracotta, Emerald, Amber, Crimson для светлой и темной тем.
- [x] **1.2 Добавить нормализацию русской раскладки хоткеев**
  - Реализовать `normalizeNavKey` в `helper.go` и применять в `update.go` для навигационных режимов, не затрагивая `modeStart` и `modeSearch`.
- [x] **1.3 Реализовать быстрый триаж `a`/`r` из списка и канонические ссылки**
  - Поддержать `a`/`r` в `updateApproveList`, сохранять фокус в `modeApproveList` при наличии оставшихся элементов, выводить канонические URL (`/proposals/{id}`, `/specs/{slug}`, `/tasks/{id}`, `/pages/{id}`, `/timeline`).
- [x] **1.4 Обновить шапку-снапшот (`renderHeader`)**
  - Добавить компактную индикацию `discovery_state` (`needs_discovery`/`partial`), активных агентов и ожидающих чекпоинтов.
- [x] **1.5 Упростить UX главного меню**
  - Убрать дублирующую статическую строку `Команды: ...` из `renderMenu` и ограничить `menuActions()` максимум 9 пунктами.
- [x] **1.6 Добавить и обновить автоматизированные тесты и прогнать проверки**
  - Покрыть тестами все 5 пунктов в `helper_test.go`, прогнать `go vet ./...`, `go test -race ./internal/tui/...`, `ctx agent arch check`.
