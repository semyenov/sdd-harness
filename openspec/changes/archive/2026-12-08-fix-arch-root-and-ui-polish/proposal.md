---
wave: 1
depends_on: []
owned_paths:
  - internal/openspec/arch_fitness.go
  - internal/api/templates/styles.css
  - internal/api/editorial_ui_test.go
---

# Proposal: Исправление `stdlib_only` для корневого пакета `.` и верстки `.tg-doc-tabs` / `.tg-topnav` (`fix-arch-root-and-ui-polish`)

## Why

1. В `internal/openspec/arch_fitness.go` проверка `stdlib_only` через `go list -deps -json` помечает корневой пакет модуля (`dep.ImportPath == modPath`, компонент `embed` из `embed_skills.go`) как внешнюю зависимость, из-за чего `TestCheckArchitectureSddHarness` падает на `main`.
2. На странице `/p/{id}` (чекпоинт):
   - Панель вкладок OpenSpec (`.tg-doc-tabs`) при длинном имени спецификации (`Spec: consolidate-two-binaries`) переносит кнопку «Показать все целиком» на вторую пустую строку.
   - В топбаре (`.tg-topnav`) правый блок (`Переход Ctrl+K`, `Team Admin`) при ширине ~1160–1240px может выходить за правый край видимой области (`Team Admin` обрезается до `Tea`), если `width`/`overflow` контейнера не ограничены и нет достаточного запаса справа.

## What Changes

1. В `internal/openspec/arch_fitness.go`: пропускать собственный пакет компонента (`dep.ImportPath == modPath` или `pkgToComp[dep.ImportPath].ID == compID`) в `stdlib_only`-проверке.
2. В `internal/api/templates/styles.css`:
   - `.tg-doc-tabs`: `flex-wrap: nowrap; overflow-x: auto; scrollbar-width: none;`, `.tg-doc-tab`: `white-space: nowrap; flex-shrink: 0;` — все вкладки и «Показать все целиком» остаются в одной строке без висячего переноса.
   - `.tg-topnav`: добавить `width: 100%; overflow: hidden;` (с `min-width: 0` у `.tg-topnav-left` и `overflow-x: auto` у `.tg-topnav-links`), чтобы правая кнопка профиля (`Team Admin`) гарантированно не обрезалась за правым краем.
3. Обновить/добавить проверки в `internal/api/editorial_ui_test.go` и прогнать `go test -race ./internal/openspec/...` и `go test ./internal/api/...`.

## Impact

- `internal/openspec/arch_fitness.go`
- `internal/api/templates/styles.css`
- `internal/api/editorial_ui_test.go`
