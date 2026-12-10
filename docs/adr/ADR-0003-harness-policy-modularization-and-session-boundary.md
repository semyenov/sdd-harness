---
title: Модуляризация движка политик harness и граница сессий по .git worktree
status: accepted
scope: platform
affects_c4:
  - ctx-daemon
  - ctx-hook
  - harness-policy-engine
---
# ADR-0003: Модуляризация движка политик harness и граница сессий по .git worktree

## Контекст и проблема

Движок локального перехвата хуков (`internal/harness`) обеспечивает детерминированное соблюдение правил SDD в бюджете `<25 ms`. По мере роста функциональности возникли две проблемы: монолитность `policy.go` и `engine.go`, а также утечка родительской сессии через границу `.git` worktree вверх по файловой системе (вплоть до `$HOME/.ctx`).

## Принятое решение

1. **Модульная декомпозиция fail-closed движка политик (`<25 ms`):**
   - `internal/harness/policy.go` -- оркестратор `PolicyEngine`, `DefaultCELRules`, `Evaluate`, `EvaluateProductionWriteGuard`.
   - `internal/harness/policy_shell.go` -- детерминированный разбор shell-команд и read-only allowlist (`isPureCtxAgentCommand`, `isReadOnlyShellCommand`, `splitReadOnlyShellSegments`).
   - `internal/harness/policy_paths.go` -- нормализация путей с проверкой симлинков (`resolveInsideWorktree`) и классификация инструментов (`isWriteTool`, `isReadOnlyTool`, `isSensitiveFile`).
2. **Выделение подсистемы активности и присутствия (`engine_presence.go`):** `updateSessionActivityAndPresence` и `updatePeerPresenceLocked` вынесены из `Engine.Handle` с сохранением мьютексов, троттлинга продления lease (`15s`) и 128-элементного LRU `peerPresence`.
3. **Граница разрешения сессии по `.git` worktree (`engine_sessions.go`):** `findNearestSessionRoot` останавливает обход вверх при обнаружении `.git`, предотвращая наследование сессии из каталогов-предков (`$HOME/.ctx`).

## Последствия

- Строгая fail-closed изоляция worktree и предсказуемая задержка `<25 ms`.
- Изолированное покрытие тестами: `policy_fail_closed_test.go`, `engine_sessions_boundary_test.go`, `nested_worktree_actor_test.go`.
