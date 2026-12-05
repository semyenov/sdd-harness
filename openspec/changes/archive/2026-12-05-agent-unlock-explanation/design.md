# Проектирование: Пояснение к разблокировке аудита от локального агента

## Context

`AuditSpool` хранит маркеры в `<stateDir>/audit_spool/markers/` и отметки сверки в `<stateDir>/audit_spool/reconciled/`. Черновик пояснения от агента хранится рядом в `<stateDir>/audit_spool/unlock_note.json` (0600) с ID текущих маркеров, чтобы устаревшая заметка от прошлых инцидентов не подставлялась к новым маркерам.

## Code Map

- `internal/harness/audit_spool.go` — `UnlockNote`, `SaveUnlockNote`, `LoadUnlockNote`, `BuildDefaultUnlockReason`, очистка заметки при `ReconcileAuditGap`.
- `cmd/ctx/agent_cmd.go` — `AgentAuditCmd` с `Status` (`default:"1"`) и `Explain`.
- `cmd/ctx/human_cmd.go` — `UnlockCmd` подхватывает `LoadUnlockNote` (или `BuildDefaultUnlockReason`), отображает его и передает в `ReconcileAuditGap`.
- `internal/tui/inlinehelper/{helper.go,view.go}` — загрузка `unlockNote` в `snapshotMsg`, отображение в `modeUnlock` и передача в `ReconcileAuditGap`.

## Decisions

1. **Привязка к набору маркеров**: `UnlockNote` сохраняет отсортированный список `ActionID` активных маркеров; `LoadUnlockNote` возвращает заметку только если она соответствует текущим маркерам.
2. **Ограничение и очистка**: текст заметки обрезается до 400 рун и автоматически удаляется после успешного `ReconcileAuditGap`.

## Spec Change Log

- Исходная версия `agent-unlock-explanation`.

## Review Triage Log

- Без замечаний.
