# Tasks: agent-cli-dx-polish

- [x] 1. Обновить `cmd/ctx/agent_page.go`: добавить `--full` в `AgentPageWaitCmd` (по умолчанию очищать `page.body_markdown`) и `aliases:"task"` в `AgentPageCreateCmd`.
- [x] 2. Обновить `internal/ctxclient/brief.go` и `cmd/ctx/core_cmd.go`: добавить `BriefOptions{Full}` / `BuildBriefWithOptions`, распараллелить обход worktrees и HTTP-запросы, сделать компактный default-вывод (`<= 5` worktrees, 1-строчная сводка `WavePlan`, без `O(N^2)` `merge-tree` в fast-режиме) и агентские подсказки `ctx agent ...`.
- [x] 3. Добавить `--capability` (`aliases:"cap"`) в `AgentStartCmd` / `StartCmd` и пробросить `StartFeatureOptions.Capability` в `ScaffoldOpenSpecChange`.
- [x] 4. Обновить `cmd/ctx/maintainers.go`: текст по умолчанию в `MaintainersListCmd` (JSON только по `--json`) и удаление `"$schema"` из JSON-вывода `list`/`resolve`.
- [x] 5. Унифицировать алиасы `--task`/`--task-id` (в `agent_mail.go`, `agent_close.go`, `agent_lease.go`) и `--dir` (в `agent_close.go`).
- [x] 6. Добавить автоматические тесты в `cmd/ctx/agent_dx_polish_test.go` и прогнать `go test -race ./cmd/ctx/... ./internal/ctxclient/...`, `ctx agent spec validate`, `ctx agent arch check`.
