# Tasks: web-ui-visual-audit-polish

- [x] **1.1 Очистить сырой inline-markdown в сниппетах `/specs`** -- добавить `stripInlineMarkdownSnippet` в `internal/api/specs_page.go`.
- [x] **1.2 Выровнять `.tg-page-head` и добавить empty-state сводку на `/inbox`** -- обновить `internal/api/templates/{inbox,tasks,agents,team}.html` с выводом счетчиков `.Shell.PendingProposals` и `.Shell.ActiveAgentsCount` в empty-state `/inbox`.
- [x] **1.3 Сделать карточки `/agents` компактными, расширить `.tg-subtitle`, добавить локальное форматирование `<time>` и смягчить `Вся лента` на `/tasks`** -- обновить `templates/{agents,tasks}.html`, `templates/styles.css`, `templates/ui_enhance.js`.
- [x] **1.4 Улучшить `/architecture` C2 SVG и счетчики табов стека** -- увеличить лимит `truncateSVGText` в `internal/api/architecture_svg.go` и добавить счетчики стеков в `internal/api/architecture_page.go` + `templates/architecture.html`.
- [x] **1.5 Добавить автотесты в `internal/api/simplify_web_ui_test.go` и прогнать `go vet` + `go test -race ./internal/api/...`** -- подтвердить все визуальные контракты и отсутствие регрессий.
