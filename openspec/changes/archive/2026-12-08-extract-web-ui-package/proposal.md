---
wave: 2
depends_on: []
owned_paths:
  - internal/web/
  - internal/api/markdown_render.go
  - internal/api/ui_assets.go
---

# Proposal: Вынос рендера Markdown и статики UI в `internal/web` (`extract-web-ui-package`)

## Why

`internal/api` (13.3k LOC) смешивает Huma REST API, рендер Markdown с подсветкой Chroma и раздачу встроенных статических ресурсов (`/assets/*`). Вынос слоя рендера Markdown и реестра статики в новый пакет `internal/web` начинает отделение SSR-слоя от REST API без изменения `go.mod` и без поломки существующих UI-страниц и тестов.

## What Changes

1. Создать пакет `internal/web`:
   - `internal/web/markdown.go` — `TOCHeading`, `RenderMarkdown`, `RenderEditorialMarkdown`, `ExtractHeadings` на базе `goldmark` + `chroma/v2`.
   - `internal/web/assets.go` — `Asset`, `AssetRegistry`, `NewAssetRegistry`, `RegisterAssetRoutes` с content-hashed URLs и `ETag` / `If-None-Match` (`304 Not Modified`).
   - `internal/web/web_test.go` — модульные тесты рендера Markdown, подсветки кода и HTTP-кэширования статики.
2. В `internal/api/markdown_render.go` и `internal/api/ui_assets.go` оставить тонкие обертки, делегирующие в `internal/web`, сохраняя 100% обратную совместимость со всеми страницами и тестами `internal/api`.

## Boundaries & Constraints

- **Always:** строго нулевое изменение HTML-вывода, CSS-классов Chroma, заголовков `ETag`/`Cache-Control` и всех маршрутов `/assets/{file}`; не модифицировать `go.mod`; `go test -race ./internal/web/... ./internal/api/...` обязаны пройти полностью.
- **Ask First:** изменение политики экранирования HTML или URL-схемы `/assets/`.
- **Never:** не включать `html.WithUnsafe()` в `goldmark`.

## Non-Goals

- Перенос всех `*_page.go` и `page_templates.go` в рамках этого первого шага (делается инкрементально).
