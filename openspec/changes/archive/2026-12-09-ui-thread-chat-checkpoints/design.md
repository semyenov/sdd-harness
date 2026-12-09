# Design: ui-thread-chat-checkpoints

## Architecture

Представление страницы `/tasks/{id}` строится в `internal/api/thread_page.go` и рендерится шаблоном `internal/api/templates/thread.html`.

В `threadPageView` (`internal/api/page_templates.go`) добавляется единый хронологический список `Timeline []threadTimelineItemView`, где каждый элемент имеет тип `Kind` (`"message"` или `"checkpoint"`), временную метку `SortAt time.Time`, и указатель на `Message *threadMessageView` либо `Page *threadTaskPageView`.

Порядок элементов в `Timeline`:
- В режиме `view=all`: объединяются все видимые `TaskPages` (чекпоинты/документы) и `Messages` (переписка), отсортированные стабильно по `CreatedAt` по возрастанию (при равенстве — `checkpoint` перед `message`, затем по `ID`). Вложенные ответы (`Depth > 0`) следуют за своим корневым сообщением в хронологической позиции корня.
- В режиме `view=docs`: в единой ленте показываются чекпоинты/документы (`TaskPages`) и зафиксированные решения (`decision_note`), плюс блок передач (`#task-handoffs`) и баннер ревью при наличии.
- В режиме `view=messages`: в единой ленте показываются только сообщения (`Messages`), без чекпоинтов и без `#task-handoffs`.

Компактная чат-карточка чекпоинта:
- Аватар/бейдж уровня гейта (`L0`–`L3`) слева, как у чат-сообщений.
- Шапка: автор (`CreatedByName`), бейдж роли/агента (`CreatedByBadge`), получатель (если задан), статус (`● Ответ записан` / `● Ожидает ответа` / `● Закрыт`), время (`CreatedAt`).
- Тело карточки: заголовок (`Title` как ссылка на `/pages/{id}`), краткий `Subtitle` (если есть), одна строка итога решения (`ResponseSummary` + `ResponseTime`) для отвеченных/закрытых чекпоинтов и кнопка-ссылка `Открыть ->` на `/pages/{id}`.
- Инлайн-раскрытие полного `BodyHTML` документа в треде удаляется.

## Code Map

- `internal/api/page_templates.go` -- добавить `threadTimelineItemView` и поле `Timeline` в `threadPageView`.
- `internal/api/thread_page.go` -- собирать единую хронологическую ленту `Timeline` с учетом `viewFilter` (`all`, `docs`, `messages`) и стабильной сортировкой по `CreatedAt`.
- `internal/api/templates/thread.html` -- рендерить единую ленту `#task-messages` с компактными чат-карточками чекпоинтов (`data-timeline-kind="checkpoint"`) и сообщениями (`data-timeline-kind="message"`).
- `internal/api/templates/styles.css` -- перегенерировать при изменении Tailwind-классов.
- `internal/api/thread_chat_checkpoints_test.go`, `internal/api/task_workspace_test.go`, `internal/api/detail_ui_polish_test.go`, `internal/api/inbox_triage_test.go` -- тесты хронологического порядка, компактной карточки чекпоинта и фильтрации вкладок.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/api/...`
- `ctx agent spec validate --dir . --change ui-thread-chat-checkpoints`
- `ctx agent arch check --dir .`
