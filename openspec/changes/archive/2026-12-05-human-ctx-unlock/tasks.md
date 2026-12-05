# Задачи: human-ctx-unlock

- [x] Реализовать `ctx unlock [причина]` в `cmd/ctx/human_cmd.go` и зарегистрировать в `cmd/ctx/main.go`
- [x] Добавить отображение и снятие блокировки аудита (`modeUnlock`) в `internal/tui/inlinehelper`
- [x] Заблокировать `ctx unlock` в `internal/harness/policy.go`, обновить подсказку в `audit_spool.go` и `SKILL.md`
- [x] Добавить тесты в `cmd/ctx/main_test.go`, `internal/harness/harness_test.go`, `internal/tui/inlinehelper/helper_test.go` и пройти `make check`
