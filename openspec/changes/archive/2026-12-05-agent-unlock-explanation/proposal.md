# Предложение: Подготовка пояснения к разблокировке аудита локальным агентом

## Why

При возникновении неразрешенного маркера аудита человек не должен вручную сочинять техническую причину разблокировки: локальный агент (`codex`, `agy`, `pigo`), работающий в сессии, уже видит контекст (какой инструмент прервался, чистый ли git, есть ли побочные изменения) и может сам подготовить краткое понятное пояснение на русском. При этом право снять блокировку остается строго за человеком (`ctx unlock` или inline helper `ctx`).

## What Changes

1. В `internal/harness/audit_spool.go`:
   - Добавить `UnlockNote`, `SaveUnlockNote(text, author)`, `LoadUnlockNote()`, `BuildDefaultUnlockReason(markers)` и автоматическую очистку черновика в `ReconcileAuditGap`.
2. В `cmd/ctx/agent_cmd.go`:
   - Расширить `ctx agent audit`: без подкоманд по-прежнему показывает статус маркеров (`default:"1"`), а `ctx agent audit explain "<пояснение>"` сохраняет черновик пояснения для человека (не снимая блокировку и не удаляя маркеры).
3. В `cmd/ctx/human_cmd.go` (`UnlockCmd`) и `internal/tui/inlinehelper/{helper.go,view.go}` (`modeUnlock`):
   - Автоматически подхватывать пояснение, оставленное агентом (или строить понятную русскую сводку по маркеру и состоянию worktree), показывать его человеку и использовать при подтверждении.
4. Обновить `.agents/skills/sdd-harness/SKILL.md` и добавить тесты.

## Boundaries & Constraints

- **Always:** `ctx agent audit explain` никогда не снимает fail-closed блокировку и не удаляет маркеры.
- **Never:** Не сохранять в пояснении секреты, токены или сырые промпты (текст проходит через redaction/ограничение длины).

## Impact

- `internal/harness/audit_spool.go`
- `cmd/ctx/agent_cmd.go`, `cmd/ctx/human_cmd.go`, `cmd/ctx/main_test.go`
- `internal/tui/inlinehelper/{helper.go,view.go,helper_test.go}`
- `.agents/skills/sdd-harness/SKILL.md`
