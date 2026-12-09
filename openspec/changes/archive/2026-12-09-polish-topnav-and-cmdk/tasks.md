# Tasks: Улучшение хедера TopNav и палитры команд Cmd+K (`polish-topnav-and-cmdk`)

- [x] 1. Обновить стили `TopNav` в `internal/api/templates/styles.css` (разделитель бренда, чистый активный пункт, ghost-стиль для `Еще` и профиля, выравнивание счетчика).
- [x] 2. Обновить стили `#tg-cmdk` в `internal/api/templates/styles.css` (ширина 640px, устранение обрезания `.tg-cmdk-meta`, чистая подсветка `.tg-cmdk-item.is-active` без `inset 2px 0 0`).
- [x] 3. Добавить отображение `⌘K` на macOS для `.tg-cmdk-trigger .tg-kbd` в `internal/api/templates/ui_enhance.js`.
- [x] 4. Добавить тест `internal/api/topnav_cmdk_polish_test.go` и прогнать `go vet ./...`, `go test -race ./internal/api/...`, `ctx agent spec validate` и `ctx agent arch check`.
