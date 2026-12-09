# Tasks: Компактный timeline для L0-событий (`compact-thread-l0-timeline`)

- [x] 1. Добавить `IsCompactL0` и `RepeatCount` в `threadMessageView` (`internal/api/page_templates.go`) и реализовать схлопывание подряд идущих дубликатов `status_note` в `internal/api/thread_page.go`.
- [x] 2. Добавить компактный рендер `.tg-msg-l0` в `internal/api/templates/thread.html` и стили в `internal/api/templates/styles.css`.
- [x] 3. Предотвратить no-op `L0`-спам при повторном переходе в ту же фазу в `cmd/ctx/`.
- [x] 4. Добавить правило «писать L0-заметку только при реальной пользе» в `.agents/skills/ctx/SKILL.md` и `.agents/skills/ctx/step-03-implement.md`.
- [x] 5. Добавить тест `internal/api/thread_l0_timeline_test.go` и прогнать `go vet ./...`, `go test -race ./internal/api/... ./cmd/ctx/...`, `ctx agent spec validate` и `ctx agent arch check`.
