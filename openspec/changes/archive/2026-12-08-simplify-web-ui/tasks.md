# Tasks: simplify-web-ui

- [x] 1. Обновить верхнюю навигацию (`page_templates.go`, `styles.css`, `ui_enhance.js`): 4 основных пункта + нативное меню `<details class="tg-nav-more">` (`Предложения`, `Архитектура`, `События`, `Команда`), убрать `overflow: hidden` с `.tg-topnav`, добавить `/architecture` в `Ctrl+K` и хоткей `g r`, убрать дублирующие кикеры.
- [x] 2. Добавить стриппинг YAML frontmatter на этапе рендера в `action_page_sections.go` и `thread_page.go` с компактной строкой метаданных без изменения `ContentSHA256`.
- [x] 3. Упростить шаблоны и хэндлеры `/inbox`, `/specs`, `/s/{slug}`, `/architecture`, `/login`, `/proposals`, `/tasks` (свернутые мейнтейнеры и Mermaid, кликабельные `/s/{slug}` в архитектуре, русский статус на `/s/{slug}`, убрать дубли SHA и технический жаргон).
- [x] 4. Добавить и обновить тесты в `internal/api/simplify_web_ui_test.go` (и проверить совместимость существующих тестов в `internal/api/`), пройти `go test ./internal/api/...`, `go vet ./...`, `./bin/ctx agent arch check` и визуальную проверку страниц.
