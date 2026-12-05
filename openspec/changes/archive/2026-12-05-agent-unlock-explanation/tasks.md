# Задачи: agent-unlock-explanation

- [x] Добавить `UnlockNote`, `SaveUnlockNote`, `LoadUnlockNote`, `BuildDefaultUnlockReason` и очистку заметки в `internal/harness/audit_spool.go`
- [x] Добавить `ctx agent audit explain "<пояснение>"` (сохраняя `ctx agent audit` для статуса) в `cmd/ctx/agent_cmd.go`
- [x] Поддержать предзаполненное пояснение в `ctx unlock` (`cmd/ctx/human_cmd.go`) и `modeUnlock` (`internal/tui/inlinehelper`)
- [x] Обновить `.agents/skills/sdd-harness/SKILL.md`, добавить тесты и пройти `make check`
