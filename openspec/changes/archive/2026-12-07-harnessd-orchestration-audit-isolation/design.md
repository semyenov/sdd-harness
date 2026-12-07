# Design: harnessd-orchestration-audit-isolation

## Architectural Decisions

1. **Единый список инструментов оркестрации (`internal/harness/policy.go`):**
   - `isOrchestrationTool` расширяется до: `subagent`, `invoke_subagent`, `send_message`, `manage_subagents`, `define_subagent`, `ask_question`, `update_steps`, `manage_task`, `schedule`, `run_workflow`.
   - Эти инструменты не модифицируют файлы и не запускают произвольные shell-команды; они не создают crash-маркеров, но по-прежнему логируются через `spool.EnqueueEvent(auditEv)` на `PreToolUse` и `PostToolUse`.

2. **Доступность оркестрации при fail-closed блокировке (`internal/harness/engine.go`):**
   - В `Engine.Handle` условие проверки `spool.CheckGateBlocked(sessID)` применяется для `(EventPreTool || EventStop)` при `!exemptCtxAgent && !(req.Event == EventPreTool && isOrchestrationTool(req.ToolName))`.
   - Таким образом, `EventStop` и все файловые/shell-инструменты остаются строго fail-closed, а оркестрационные вызовы (`send_message`, `manage_subagents`, `update_steps`, `ask_question`) позволяют корректно сообщить об инциденте и не вызывают каскадной потери связи с субагентами.

3. **Безопасное выделение вложенного worktree из shell-команд (`internal/harness/engine.go`):**
   - `extractNestedWorktreeFromShell(cmd)` сохраняет текущий приоритет `^cd <dir> &&` и `^git -C <dir>` и дополняется fallback-поиском всех вхождений `.worktrees/<name>` в команде.
   - Инварианты безопасности:
     - При наличии `..` в команде возвращается `""`.
     - Если найдены ссылки на два разных каталога `.worktrees/<a-name>` и `.worktrees/<b-name>`, функция возвращает `""` (fail-safe без угадывания).
     - Если все найденные ссылки указывают на один и тот же `.worktrees/<name>`, возвращается путь к этому каталогу (относительный `.worktrees/<name>`), который затем проверяется через `resolveInsideWorktree` и `HasSessionFile` в `findNestedSessionRootForTool`.

## Verification Plan

- Unit-тесты в `internal/harness/harness_test.go`:
  1. `send_message` и `manage_subagents` не создают crash-маркеры на диске, записывают события в `AuditSpool` и остаются доступными, когда сессия заблокирована неразрешенным маркером, тогда как `edit_file` и `run_command` по-прежнему получают `DecisionDeny` (`audit_unavailable`).
  2. Многострочная shell-команда вида `WT=/repo/.worktrees/feat-a\ncd "$WT" && go test ./...` и команда с `--dir .worktrees/feat-a` маршрутизируются в сессию `.worktrees/feat-a`, а не в корневую сессию.
  3. Shell-команда, упоминающая два разных worktree (`.worktrees/feat-a` и `.worktrees/feat-b`) или `..`, не привязывается к вложенному worktree.
- `ctx agent check` (`go-vet`, `go-test`), `go test -race ./internal/harness/...`, `ctx agent spec validate`.

## Review Pass 1

- Проверен полный diff в `internal/harness/policy.go`, `internal/harness/engine.go`, `internal/harness/harness_test.go`.
- Учтен граничный случай Go-шаблонов `./...` (`parentDirSegmentRe` блокирует только сегменты `..`, не ломая `./internal/api/...`) и пересечение нескольких `.worktrees/<name>` без поглощения разделителя `/` в regex.
- Находки: `intent_gap=0, bad_spec=0, patch=0, defer=0, reject=0`.
