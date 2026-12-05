# Предложение: Разрешить агентам все чистые команды ctx agent без подтверждения

## Why

Сейчас при работе через Codex CLI пользователю приходится вручную подтверждать каждый отдельный вызов `./bin/ctx agent ...` (что порождает одноразовые записи в `~/.codex/rules/default.rules`). Кроме того, в `harnessd` команды `ctx agent ...` могут ложно блокироваться правилом `reMutatingCmd` в фазах `spec`/`review` (если в аргументе текста встречается слово вроде `git commit` или `rm`) или попадать под fail-closed блокировку `AuditSpool`, не давая агенту даже выполнить `ctx agent audit` / `ctx agent audit explain`.

Агенту всегда должны быть доступны все команды из его собственного безопасного пространства `ctx agent ...` без подтверждений, при сохранении жесткой защиты от shell-инъекций и человеческих governance-команд.

## What Changes

1. В `internal/harness/policy.go` и `internal/harness/engine.go`:
   - Добавить строгий предикат `isPureCtxAgentCommand(cmd string) bool`: совпадает только с одиночным вызовом `ctx agent ...` (допускает путь вида `./bin/ctx`, `/usr/local/bin/ctx`, `~/.local/bin/ctx`), строго запрещая shell-склейку, подстановки и перенаправления (`;`, `&&`, `||`, `|`, backticks, `$(`, `>`, `<`, перенос строки).
   - В `PolicyEngine.Evaluate`: чистые команды `ctx agent ...` не блокируются `reMutatingCmd` в фазах `spec` и `review` (при сохранении проверок `reDestructiveCmd`, `reCredReadCmd`, `reGovernanceBypassCmd`, `reInteractiveTTYCmd`).
   - В `Engine.Handle`: чистые команды `ctx agent ...` освобождены от fail-closed блокировки `AuditSpool` и не создают pre-action crash-маркеры (событие по-прежнему пишется в `AuditSpool` для аудита).
2. Для OpenAI Codex CLI:
   - Добавить `deploy/docker/configs/codex-sdd-harness.rules` с `prefix_rule(..., decision="allow")` для `ctx agent`, `./bin/ctx agent` и `/usr/local/bin/ctx agent`.
   - В `internal/ctxclient/chat.go` (`WriteWorktreeHooks` для `codex`) записывать `<workDir>/.codex/rules/sdd-harness.rules` (исключенный в `.git/info/exclude`), включая путь к установленному локальному `ctx`.
   - В `Makefile` (`install-local`) устанавливать `~/.codex/rules/sdd-harness.rules` (не трогая `~/.codex/rules/default.rules`).
   - В `deploy/docker/Dockerfile.agent-host` устанавливать `codex-sdd-harness.rules` в `/home/dev/.codex/rules/sdd-harness.rules`.

## Boundaries & Constraints

- **Always:**
  - Запрещать любую shell-склейку или перенаправление в `isPureCtxAgentCommand`, чтобы `ctx agent brief && rm -rf /` или `ctx agent brief > main.go` никогда не получали исключение.
  - Сохранить жесткую блокировку человеческих команд (`ctx approve`, `ctx reject`, `ctx unlock`, `ctx audit reconcile`, `ctx tui`, `ctx go`, `ctx web`).
- **Never:**
  - Не перезаписывать пользовательский `~/.codex/rules/default.rules` (использовать отдельный файл `sdd-harness.rules`).

## Impact

- `internal/harness/{policy.go,engine.go,harness_test.go}`
- `internal/ctxclient/{chat.go,ctxclient_test.go}`
- `deploy/docker/configs/codex-sdd-harness.rules`, `deploy/docker/Dockerfile.agent-host`, `Makefile`
