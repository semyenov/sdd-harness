---
wave: 1
depends_on: []
owned_paths:
  - internal/ctxclient/
---

# Proposal: Декомпозиция `internal/ctxclient/agent_ops.go` по зонам ответственности (`refactor-ctxclient-agent-ops-split`)

## Why

`internal/ctxclient/agent_ops.go` вырос до 1923 строк и смешивает оркестрацию `FinishChange`/задач/diff, строгую валидацию путей и симлинков, безопасный staging/commit/rollback со снимком ревью и семантическое 3-way слияние OpenSpec. Разделение по тематическим файлам упрощает сопровождение и аудит безопасности.

## What Changes

Чистая декомпозиция внутри пакета `ctxclient` без изменения логики и сигнатур:
1. `internal/ctxclient/agent_ops.go` — `FinishChange`, `CleanReviewDiff`, `MarkTaskDone`, `ResolveActiveChangeName`, `ListChangeTasks`.
2. `internal/ctxclient/agent_finish_paths.go` — валидация имен, preflight merge target, защита путей/симлинков и запрещенных каталогов.
3. `internal/ctxclient/agent_finish_commit.go` — безопасный staging, проверка снимка ревью, коммит, rollback и сбор производных файлов архива.
4. `internal/ctxclient/agent_finish_merge.go` — семантическое 3-way слияние `openspec/specs/*/spec.md` и helpers `gitUnmergedPaths`/`gitHasMergeHead`.

## Boundaries & Constraints

- **Always:** строго нулевое изменение поведения, сигнатур и проверок безопасности путей/снимков; `go test -race ./internal/ctxclient/...` обязан проходить полностью.
- **Ask First:** любое изменение правил staging/rollback или фильтрации путей.
- **Never:** не ослаблять проверки симлинков, запрещенных файлов или снимка ревью.

## Non-Goals

- Изменение алгоритма `FinishChange` или `CleanReviewDiff`.
