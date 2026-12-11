# Задачи: operator-action-queue-and-unified-apply

## 1. Спецификация и проверки контрактов
- [x] 1.1 Заполнить `proposal.md`, `design.md`, `specs/ctx-cli-and-home/spec.md` и `tasks.md` и пройти `ctx agent spec validate`.

## 2. Декларативная очередь операторских действий (`internal/ctxclient`)
- [x] 2.1 Написать Red-First тесты в `internal/ctxclient/operator_queue_test.go` (атомарное хранение в `<git-common-dir>/sdd-operator-queue.json` с `0600`, дедупликация, fail-closed отклонение неизвестных типов, симлинков, path traversal, защищенных путей, флагов `-...` и секретов).
- [x] 2.2 Реализовать `internal/ctxclient/operator_queue.go` и добавить `PendingOperatorActions` в `internal/ctxclient/brief.go`.

## 3. Команды `ctx agent ops` и единый `ctx apply` (`cmd/ctx`)
- [x] 3.1 Написать Red-First CLI-тесты в `cmd/ctx/apply_ops_test.go` и расширить `cmd/ctx/apply_test.go` (новые префиксы пакетов, `ctx agent ops add/list/clear`, видимость в `ctx status`/`ctx brief`, `ctx apply --dry-run`, non-TTY guard без `--yes`, полное выполнение `prune_worktree` + `commit_paths` + `apply_bundle` + `rebuild` + `git_push`, пошаговая очистка при частичном сбое).
- [x] 3.2 Реализовать `cmd/ctx/agent_ops_cmd.go` и подключить `Ops` в `cmd/ctx/agent_cmd.go`.
- [x] 3.3 Обновить `cmd/ctx/apply_cmd.go`, реализовать `cmd/ctx/apply_ops.go` и добавить отображение очереди в `cmd/ctx/core_cmd.go`.

## 4. Документация и полная верификация
- [x] 4.1 Обновить `AGENTS.md` правилом передачи операторских действий через `ctx agent ops add` и `ctx apply` без временных `.sh`-файлов и многострочного копипаста.
- [x] 4.2 Выполнить `ctx agent check --dir <worktree>`, `ctx agent spec validate`, `ctx agent arch check` и адверсариальное ревью перед финализацией.
