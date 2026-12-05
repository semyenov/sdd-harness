# Предложение: Простая человеческая команда ctx unlock и снятие блокировки в inline helper

## Why

Сейчас при появлении неразрешенного pre-action маркера аудита в `harnessd` пользователю приходится вручную набирать длинную команду:
`ctx audit reconcile --reason "..."`

Это избыточно сложно для повседневной работы человека. Нужна короткая команда `ctx unlock` (с необязательной причиной и интерактивным подтверждением `huh/v2`), а также автоматический пункт «Снять блокировку аудита» прямо в inline-помощнике `ctx`.

## What Changes

1. Добавить человеческую команду `ctx unlock [причина]` в `cmd/ctx/human_cmd.go` и `cmd/ctx/main.go`:
   - Показывает список неразрешенных маркеров аудита (агент, инструмент, фаза, короткий ID).
   - Если маркеров нет — сообщает, что блокировок нет.
   - В интерактивном TTY (без `-y`) показывает подтверждение `huh.NewConfirm` («Разблокировать» / «Отмена»); вне TTY — текстовый запрос `[y/N]` или мгновенное снятие с `-y`.
   - Причина необязательна (по умолчанию `"разблокировка оператором (ctx unlock)"`).
2. Добавить отображение и снятие блокировки аудита в `internal/tui/inlinehelper`:
   - При наличии неразрешенных маркеров в шапке появляется индикатор `блокировка аудита: N`, а в меню — пункт `Снять блокировку аудита (N)`.
   - После подтверждения в inline helper блокировка снимается, в scrollback печатается результат, а меню обновляется.
3. Заблокировать `ctx unlock` для ИИ-агентов в `PolicyEngine` (`internal/harness/policy.go`), обновить подсказку в `internal/harness/audit_spool.go` и `.agents/skills/sdd-harness/SKILL.md`.

## Boundaries & Constraints

- **Always:**
  - Сохранить fail-closed защиту: агенты не могут запускать `ctx unlock` или `ctx audit reconcile`.
  - Сохранить обратную совместимость `ctx audit status` и `ctx audit reconcile`.
- **Never:**
  - Не снимать блокировку аудита автоматически без участия человека.

## Impact

- `cmd/ctx/human_cmd.go`, `cmd/ctx/main.go`, `cmd/ctx/main_test.go`
- `internal/tui/inlinehelper/{helper.go,view.go,theme.go,helper_test.go}`
- `internal/harness/{policy.go,audit_spool.go,harness_test.go}`
- `.agents/skills/sdd-harness/SKILL.md`
