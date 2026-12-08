---
wave: 1
depends_on: []
owned_paths:
  - internal/api/architecture_page.go
  - internal/api/architecture_page_test.go
  - internal/api/templates/architecture.html
  - internal/api/page_templates.go
  - internal/api/templates/styles.css
---

# Proposal: Go SSR Web UI карта C4-архитектуры и `CONTRACT DRIFT` (`/architecture`) (`web-ui-architecture-map`)

## Why

После регистрации репозиториев и их контрактных зависимостей в `ctx-serve` команде нужен наглядный браузерный экран `/architecture` в том же Go SSR стиле, где видны все сервисы/библиотеки/схемы воркспейса, фильтры по стеку (`go`, `jvm`, `ts`, `python`, `infra`, `docs`) и мгновенная подсветка `CONTRACT DRIFT`.

## What Changes

1. Добавить Go SSR обработчик `GET /architecture` (`internal/api/architecture_page.go`, регистрация рядом с `/agents` в `internal/api/agents_page.go` или `internal/api/ui_pages.go` без конфликта с `server.go`) и шаблон `internal/api/templates/architecture.html`:
   - Сводка по воркспейсу: всего репозиториев, всего связей по контрактам, число дрифтующих (`drifted`).
   - Фильтры по стеку (`stack`) и дрифту (`drifted=1`).
   - Карточки репозиториев: `repo_id`, `kind`, `stack`, `default_branch`, `architecture_sha256`, список исходящих контрактных зависимостей с бейджем `CONTRACT DRIFT` / `OK` и копируемым блоком Mermaid `flowchart LR`.
2. Добавить стили карточек `/architecture` в `internal/api/templates/styles.css` и ссылку `/architecture` в Command Palette (`Ctrl+K`) / навигации (без поломки однострочного топбара).
3. Добавить тесты `internal/api/architecture_page_test.go` (авторизация, пустое состояние, фильтрация по стеку, отображение `CONTRACT DRIFT`).

## Impact

- `internal/api/architecture_page.go`, `internal/api/architecture_page_test.go`
- `internal/api/templates/architecture.html`, `internal/api/page_templates.go`, `internal/api/templates/styles.css`
