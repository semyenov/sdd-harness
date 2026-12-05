# Проектирование: Авто-разрешение чистых команд ctx agent без подтверждения

## Context

Пространство `ctx agent ...` физически не содержит человеческих команд governance (`approve`, `reject`, `unlock`, `audit reconcile`) и интерактивных TTY-команд (`tui`, `go`, `chat`, `web`). Поэтому любой одиночный вызов `ctx agent ...` без shell-метасимволов безопасен для автоматического выполнения без запросов подтверждения.

## Code Map

- `internal/harness/policy.go` — `rePureCtxAgentCmd` и `isPureCtxAgentCommand(cmd string) bool`, обход `reMutatingCmd` в `spec`/`review` для чистых `ctx agent ...`.
- `internal/harness/engine.go` — `isCtxAgentPreOrPostTool(req)` для пропуска через `AuditSpool` gate и исключения из crash-маркеров (с сохранением записи в аудит-лог).
- `internal/ctxclient/chat.go` — `WriteWorktreeHooks` для `codex` также пишет `.codex/rules/sdd-harness.rules` и исключает `.codex/rules/` из git.
- `deploy/docker/configs/codex-sdd-harness.rules`, `deploy/docker/Dockerfile.agent-host`, `Makefile` — установка правил Codex локально (`~/.codex/rules/sdd-harness.rules`) и в контейнере.

## Decisions

1. **Строгий запрет метасимволов оболочки**: `isPureCtxAgentCommand` возвращает `false`, если в строке команды есть `;`, `&&`, `||`, `|`, `` ` ``, `$(`, `>`, `<` или `\n`.
2. **Изолированный файл правил Codex**: используем `sdd-harness.rules` рядом с `default.rules`, чтобы не затрагивать личные правила пользователя.

## Spec Change Log

- Исходная версия `allow-all-ctx-agent-commands-without-approval`.

## Review Triage Log

- Без замечаний.
