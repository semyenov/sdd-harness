# Tasks: Теплая терракотовая палитра, типографика и отступы (`warm-terracotta-ui-palette`)

- [x] 1. Обновить цветовые токены (`--accent*`, `--link`, `--ok*`, `--hl-*`) в `internal/api/templates/styles.css` для светлой и темной тем (`:root`, `@media (prefers-color-scheme: dark)` и `:root[data-theme="dark"]`).
- [x] 2. Обновить правила типографики и вертикальных отступов (`.tg-page-head`, `.tg-page-head h1.tg-title`, `.tg-page-head .tg-subtitle`, `.tg-mail-item`, `.tg-section`) в `internal/api/templates/styles.css`.
- [x] 3. Добавить тест `internal/api/warm_palette_typography_test.go` и прогнать `make check` и `ctx agent arch check --dir .`.
