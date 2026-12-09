# Tasks: web-architecture-svg-diagram

- [x] 1. Реализовать pure-Go SVG C4-генератор (`internal/api/architecture_svg.go`) для видов `landscape` (Multi-repo), `c2` (C1/C2 система и контейнеры) и `c3` (C3 DAG компонентов) без inline `style=` и с полным XML/URL-экранированием.
- [x] 2. Интегрировать SVG-диаграмму и переключатель видов (`?view=landscape|c2|c3`) в `internal/api/architecture_page.go` и `internal/api/templates/architecture.html`, сохранив фильтры, карточки и `<details>Экспорт диаграммы (Mermaid)</details>`.
- [x] 3. Добавить Light/Dark CSS-стили для `.tg-arch-diagram-*` и `.tg-svg-*` в `internal/api/templates/styles.css`.
- [x] 4. Добавить тесты в `internal/api/architecture_svg_test.go`, прогнать `go vet ./...`, `go test -race ./internal/api/...`, `ctx agent arch check` и `ctx agent spec validate`.
