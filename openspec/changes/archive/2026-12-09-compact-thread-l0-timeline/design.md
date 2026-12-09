# Design: Компактный timeline для L0-событий (`compact-thread-l0-timeline`)

## Architecture

1. **Группировка в `internal/api/thread_page.go`:**
   - В `threadMessageView` добавить поля `IsCompactL0 bool` и `RepeatCount int` (по умолчанию `1`).
   - Для `status_note` с `Depth == 0` и без дочерних ответов выставлять `IsCompactL0 = true`.
   - При последовательном обходе отфильтрованных сообщений: если текущее и предыдущее сообщения имеют `IsCompactL0 == true`, одного `AuthorActorID` и одинаковый нормализованный `BodyMarkdown`, увеличивать `RepeatCount` у предыдущего и обновлять его `CreatedAt`, вместо добавления дублирующей карточки.
2. **Компактный рендер в `internal/api/templates/thread.html` и `styles.css`:**
   - В `thread.html` для `.IsCompactL0` рендерить `<article id="msg-{{.ID}}" class="tg-msg tg-msg-l0 depth-0">` в одну аккуратную строку (точка, автор, текст, опциональный `<span class="tg-pill">×{{.RepeatCount}}</span>`, ссылка-время) без кнопок «Ответить» / «Цитировать».
3. **Защита от no-op спама в `cmd/ctx/`:**
   - При переключении фазы в `ctx agent phase` проверять предыдущую фазу и спек из `ctx agent brief`/состояния worktree; если они не изменились — не вызывать `journalPhaseTransition`.
4. **Навык `.agents/skills/ctx/`:**
   - Обновить `SKILL.md` и `step-03-implement.md` четким критерием «писать `ctx agent log` только если это действительно нужно человеку или команде».

## Code Map

- `internal/api/page_templates.go` -- поля `IsCompactL0`, `RepeatCount` в `threadMessageView`.
- `internal/api/thread_page.go` -- определение `IsCompactL0` и схлопывание подряд идущих дубликатов `status_note`.
- `internal/api/templates/thread.html` -- компактная разметка `.tg-msg-l0`.
- `internal/api/templates/styles.css` -- стили `.tg-msg-l0`.
- `cmd/ctx/agent_journal.go` / `cmd/ctx/agent_cmd.go` -- пропуск no-op `L0`-журналирования при повторном `phase`.
- `.agents/skills/ctx/SKILL.md`, `.agents/skills/ctx/step-03-implement.md` -- правило осмысленных L0-заметок.
- `internal/api/thread_l0_timeline_test.go` -- тесты компактного рендера и схлопывания дубликатов.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

- 2026-12-09 (pass 1, self-review): `intent_gap=0`, `bad_spec=0`, `patch=0`, `defer=0`, `reject=0`. Компактный timeline, схлопывание дубликатов `×N`, защита от no-op `ctx agent phase` и правило в навыке проверены.

## Verification Strategy

- `go test -race ./internal/api/... ./cmd/ctx/...`
- `go vet ./...`
- `ctx agent spec validate --dir . --change compact-thread-l0-timeline`
- `ctx agent arch check --dir .`
