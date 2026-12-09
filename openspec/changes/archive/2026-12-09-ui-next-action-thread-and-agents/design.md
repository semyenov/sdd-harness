# Design: ui-next-action-thread-and-agents

## Architecture

- **Единый вычислитель следующего действия (`internal/api/next_action_status.go`):**
  - Функция `resolveNextAction(in nextActionInput) *nextActionView` детерминированно определяет приоритетное следующее действие:
    1. Открытый чекпоинт / запрос ревью (`WaitingPagePath != ""`, предварительно прошедший ACL): `Kind="review"`, `Tone="warn"`, `Label="Ждет ревью -> открыть чекпоинт"`, `Href=WaitingPagePath`.
    2. Открытая передача задачи (`HasOpenHandoff == true`): `Kind="handoff"`, `Tone="warn"`, `Label="Ждет принятия -> открыть передачу"`, `Href=HandoffPath` (на `/t/{id}`: `#task-handoffs` или `/t/{id}?view=docs#task-handoffs` при `view=messages`; на `/agents`: `/t/{task_id}#task-handoffs`).
    3. Конфликт файлов (`HasConflict == true` и непустой `TaskPath`): `Kind="conflict"`, `Tone="danger"`, `Label="Конфликт файлов -> открыть задачу"`, `Href=TaskPath`.
  - Если ни одно из условий не выполнено, возвращается `nil` и блок не рендерится.
- **Отображение на `/t/{id}` (`internal/api/thread_page.go`, `internal/api/templates/thread.html`):**
  - Для сохранения границ файлов без правки `page_templates.go` обработчики `/t/{id}` оборачивают `threadPageView` в локальную структуру `threadPageRenderView` с полем `NextAction *nextActionView`.
  - В `thread.html` внутри `#task-status-header` рендерится компактный блок `#task-next-action` с существующими классами `.tg-banner`.
- **Разделение `IsStaleHeartbeat` и отображение на `/agents` (`internal/api/agents_page.go`, `internal/api/views/agents.templ`):**
  - В `agents_page.go` агент с `IsStaleHeartbeat == true` учитывается в `StaleCount` и исключается из `WorkingCount` и фильтра `?filter=working`.
  - Поддерживается фильтр `?filter=stale` (`Без связи`) с отдельным empty-state.
  - Для карточек с `IsStaleHeartbeat == true` отображается явная подпись состояния `Связь не подтверждена` (вместо `Работает` для не-waiting агента, или дополнительным бейджем рядом со статусом для waiting-агента) и непульсирующий warning-индикатор.
  - Для сохранения границ файлов без правки `internal/api/views/types.go` дополнительные данные (`StaleCount`, `StaleURL`, `NextActions`) объявляются в `internal/api/views/agents.templ` через `AgentsPageExtra` и компонент `AgentsPageWithExtra` (с сохранением совместимой обертки `AgentsPage`).

## Code Map

- `internal/api/next_action_status.go` -- единый вычислитель `resolveNextAction` и модель `nextActionView`.
- `internal/api/thread_page.go` -- вычисление `NextAction` для задачи и передача через `threadPageRenderView`.
- `internal/api/templates/thread.html` -- рендер компактного блока `#task-next-action` в заголовке статуса задачи.
- `internal/api/agents_page.go` -- исключение `IsStaleHeartbeat` из `working`, подсчет `StaleCount`, фильтр `stale`, подпись `Связь не подтверждена`, предзагрузка открытых handoff по задачам и вычисление `NextAction` для карточек.
- `internal/api/views/agents.templ` -- таб фильтра `Без связи`, отображение статуса `Связь не подтверждена` и блока следующего действия на карточке агента.
- `internal/api/views/agents_templ.go` -- сгенерированный templ-код из `agents.templ`.
- `internal/api/ui_next_action_test.go` -- автоматизированные тесты для всех OpenSpec сценариев.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `go vet ./...`
- `go test -race -count=1 ./internal/api/...`
- `ctx agent arch check`
- `ctx agent spec validate --change ui-next-action-thread-and-agents`
