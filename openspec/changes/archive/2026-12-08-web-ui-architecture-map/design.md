# Design: `web-ui-architecture-map`

## Architecture

1. **`internal/api/architecture_page.go`**:
   - Регистрируется через `registerArchitecturePageRoutes(r, deps)` (вызывается из `registerAgentsPageRoutes` или `registerTeamPageRoutes` — нулевое пересечение с `server.go`!).
   - Загружает `deps.Repo.ListRepositories(ctx)` и для каждого `repo_id` — `deps.Repo.ListRepoDependencies(ctx, repo_id)`.
   - Поддерживает query-фильтры `?stack=go|jvm|ts|python|infra|docs` и `?drifted=1`.
   - Генерирует компактную Mermaid-диаграмму `flowchart LR` по отфильтрованным репозиториям и зависимостям.
2. **`internal/api/templates/architecture.html`**:
   - Использует существующие примитивы `.tg-shell`, `.tg-page-head`, `.tg-tabs`, `.tg-pill`, `.tg-banner` и новые `.tg-arch-cards` / `.tg-arch-card` в `styles.css`.
   - CSP + `Cache-Control: no-store` как на всех остальных SSR-страницах.

## Verification Strategy

- `go test -race -count=1 -run "TestArchitecturePage|TestTopNavSingleRow" ./internal/api/...`
- `go build ./... && go vet ./...`
