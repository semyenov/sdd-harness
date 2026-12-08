---
wave: 1
depends_on: []
owned_paths:
  - internal/harness/
---

# Proposal: Декомпозиция `internal/harness/engine.go` по фазам жизненного цикла хуков (`refactor-harness-engine-split`)

## Why

`internal/harness/engine.go` вырос до 2080 строк и объединяет 4 слабо связанных слоя: ядро движка и маршрутизацию `Handle`/уведомлений, сборку SDD-guidance (`SessionStart`/`BeforeTurn`), обработчики `PreTool`/`PostTool`/`Stop` и разрешение/привязку вложенных worktree-сессий. Это усложняет навигацию, ревью и точечные правки.

## What Changes

Чистая декомпозиция без изменения логики, сигнатур и поведения:
1. `internal/harness/engine.go` — типы, `NewEngine`, `RegisterSession`, `BroadcastNotice*`, `Handle`, pending-маркеры.
2. `internal/harness/engine_guidance.go` — `handleSessionStart`, `checkHubUpdates`, `handleBeforeTurn`, `buildGuidanceBlock`, `DeriveSkillStep`, `deriveWorkflowStepFile`, `deriveNextStepHint`, `lookupPromptTickets`, `readOpenTasksSummary`, `listActiveOpenSpecChanges`, `detectLocalSpecChange`, `listExistingCapabilities`.
3. `internal/harness/engine_hooks.go` — `handlePreTool`, `handlePostTool`, `handleStop`, `formatSafeActivitySummary`, `safeShellCommandPrefix`, `sanitizeActivityText`.
4. `internal/harness/engine_sessions.go` — `resolveSession`, `findNearestSessionRoot`, `findMatchingNestedWorktreeForSession`, `findSingleActiveNestedWorktree`, `findNestedSessionRootForTool`, `extractNestedWorktreeFromShell`, `refreshSessionFromDisk`, `EvictSession`, `tryAttachNestedWorktree`, `FindWakeTargets`, `loadSessionFile`, `canonicalDir`, `firstNonEmpty`, `diskOwnerSignature`.

## Boundaries & Constraints

- **Always:** строго нулевое изменение логики, экспортируемых символов и семантики хуков; `go test -race ./internal/harness/...` обязан проходить полностью.
- **Ask First:** любое изменение поведения политик или правил блокировки.
- **Never:** не менять логику проверок безопасности или аудита при переносе функций.

## Non-Goals

- Изменение алгоритма policy/audit/lease.
