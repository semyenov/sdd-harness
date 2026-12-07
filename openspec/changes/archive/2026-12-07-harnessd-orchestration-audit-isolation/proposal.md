# Proposal: harnessd-orchestration-audit-isolation

## Why

При параллельной работе субагентов в изолированных worktree выявились три дефекта изоляции маркеров аудита `harnessd`:
1. `isOrchestrationTool` ([internal/harness/policy.go](file:///Users/aleksandrsemenov/Alfa/work/sdd-harness/internal/harness/policy.go)) исключает из crash-маркеров только `subagent`, `invoke_subagent`, `ask_question`, `update_steps`, `manage_task`, но пропускает агентные инструменты оркестрации `send_message`, `manage_subagents`, `define_subagent`, `schedule`, `run_workflow`. В результате вызовы `send_message` создают crash-маркеры в корневой сессии репозитория.
2. Проверка `CheckGateBlocked` в `Engine.Handle` ([internal/harness/engine.go](file:///Users/aleksandrsemenov/Alfa/work/sdd-harness/internal/harness/engine.go)) освобождает от блокировки только `exemptCtxAgent`, но не `isOrchestrationTool`. Когда корневая сессия оказывается заблокирована незакрытым маркером, субагент не может даже отправить сообщение координатору через `send_message`, а координатор не может проверить список субагентов через `manage_subagents`.
3. `extractNestedWorktreeFromShell` распознает только префикс `^cd <dir> &&` или `^git -C <dir>`. Многострочные shell-команды или команды с переменными/флагами `--dir .../.worktrees/<name>` не привязываются к сессии вложенного worktree и протекают в корневую сессию репозитория, смешивая маркеры аудита разных worktree.

## What Changes

- Расширить `isOrchestrationTool` (`internal/harness/policy.go`) инструментами `send_message`, `manage_subagents`, `define_subagent`, `schedule`, `run_workflow` (без создания crash-маркеров, с обязательной записью события в `AuditSpool`).
- Разрешить вызовы `isOrchestrationTool` в `Engine.Handle` при наличии fail-closed блокировки аудита (наравне с `exemptCtxAgent`), сохраняя строгую fail-closed блокировку для всех файловых и shell-действий и `Stop`.
- Улучшить `extractNestedWorktreeFromShell` (`internal/harness/engine.go`), чтобы однозначное упоминание единственного пути `.worktrees/<name>` в shell-команде (включая многострочные команды и `--dir`) привязывало вызов к сессии этого worktree, при сохранении fail-safe отказа при `..` или наличии двух разных worktree в одной команде.

## Impact

- Затронутые capability: `remote-sdd-harness`.
- Затронутые файлы: `internal/harness/policy.go`, `internal/harness/engine.go`, `internal/harness/harness_test.go`.
- Fail-closed гарантии для всех контролируемых файловых и shell-действий, а также `ctx unlock` и `AuditSpool`, не ослабляются.
