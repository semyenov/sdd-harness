# Design: web-ui-visual-audit-polish

## Architecture

Все правки локализованы в SSR-шаблонах и презентационных обработчиках `internal/api/` без изменения схемы БД, OpenAPI или `internal/store/`.

1. **Очистка сниппетов `/specs`:** в `specs_page.go` helper `stripInlineMarkdownSnippet(s)` убирает `` ` ``, `**`, `__` из превью карточки спецификации (не меняя исходный `BodyText` и `Title`).
2. **Единая шапка `.tg-page-head`:** убрать `<div class="tg-page-eyebrow">...</div>` в `inbox.html`, `tasks.html`, `agents.html`, `team.html` (при условии отсутствия жестких проверок в тестах; если тест проверяет класс, проверить и скорректировать аккуратно).
3. **Сводка в empty-state `/inbox`:** использовать уже доступные в `.Shell` счетчики (`PendingProposals`, `ActiveAgentsCount`) в `inbox.html` — нулевые доп. запросы к БД!
4. **Компактные карточки `/agents`:** перевести `.tg-agent-card` в плотную 2-3 строчную раскладку (шапка + прогресс в одной строке, метаданные + кнопки действий в одной строке, `title="Копировать worktree_key"`).
5. **Относительное/локальное время:** в `ui_enhance.js` добавить `formatRelativeTimestamps()`, форматирующий `<time data-utc="...">` в локальный/относительный вид с сохранением оригинального UTC в `title`.
6. **`/architecture` и `/team`:** увеличить `truncateSVGText` в `renderC2SVG` для описаний контейнеров с ~56 до 82 символов; передать счетчики стеков в `architecture.html`; расширить `.tg-subtitle` (`max-width: 78ch`).

## Code Map

- `internal/api/specs_page.go` -- очистка inline-markdown в сниппетах карточек `/specs`.
- `internal/api/architecture_svg.go`, `internal/api/architecture_page.go`, `internal/api/templates/architecture.html` -- расширенные описания контейнеров в C2 SVG и счетчики на табах стека.
- `internal/api/templates/inbox.html` -- сводка активных предложений/агентов в empty-state и выравнивание шапки.
- `internal/api/templates/agents.html`, `internal/api/templates/tasks.html`, `internal/api/templates/team.html` -- выравнивание шапки, компактные карточки агентов, вторичный стиль `Вся лента`.
- `internal/api/templates/styles.css`, `internal/api/templates/ui_enhance.js` -- стили компактных карточек `/agents`, широкий `.tg-subtitle`, клиентское форматирование `<time>`.
- `internal/api/simplify_web_ui_test.go` -- автотесты всех новых визуальных контрактов.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->

## Verification Strategy

- `go vet ./...`
- `go test -race -count=1 ./internal/api/...`
- `ctx agent spec validate --dir <wt> --change web-ui-visual-audit-polish`
