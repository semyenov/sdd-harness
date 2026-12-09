# Tasks: ui-universal-card-system

- [x] 1. Добавить систему стилей универсальной 3-поясной карточки `.tg-ucard` (`head` / `body` / `foot`, `.tg-state-pill`, модификаторы `--warn`/`--danger`/`--muted`/`--compact`, адаптив) в `internal/api/templates/styles.css` с сохранением всех Soft-UI и editorial CSS-контрактов.
- [x] 2. Добавить общий `templ`-компонент `internal/api/views/card.templ` (`StatePill`), обновить `internal/api/views/agents.templ` и `internal/api/views/tasks.templ`, перегенерировать `*_templ.go`.
- [x] 3. Перевести шаблоны `inbox.html`, `proposals.html`, `specs.html`, `architecture.html` и `events.html` на единую 3-поясную структуру `.tg-ucard`.
- [x] 4. Добавить комплексный тест `internal/api/universal_card_test.go`, проверяющий `.tg-ucard` (header / body / footer, позицию статуса справа в header, приоритет действий в footer, ACL/CSRF, отсутствие `style=""` и `border-left`) на всех 7 страницах.
- [x] 5. Прогнать `go vet ./...`, `go test -race ./internal/api/...`, `ctx agent arch check` и `ctx agent spec validate`.
