# Tasks: harnessd-orchestration-audit-isolation

- [x] 1.1 Расширить `isOrchestrationTool` в `internal/harness/policy.go` инструментами `send_message`, `manage_subagents`, `define_subagent`, `schedule`, `run_workflow` и разрешить `EventPreTool` для `isOrchestrationTool` при активной блокировке `CheckGateBlocked` в `internal/harness/engine.go` (сохранив блокировку для `EventStop` и всех файловых/shell-инструментов).
- [x] 1.2 Расширить `extractNestedWorktreeFromShell` в `internal/harness/engine.go` безопасным распознаванием единственного однозначного `.worktrees/<name>` в многострочных командах и командах с `--dir` (с fail-safe отказом при `..` или нескольких разных worktree).
- [x] 1.3 Добавить автоматизированные тесты в `internal/harness/harness_test.go` на все сценарии дельта-спецификации и выполнить `ctx agent check`, `go test -race ./internal/harness/...` и `ctx agent spec validate`.
