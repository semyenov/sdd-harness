---
owned_paths:
  - cmd/ctx/agent_page.go
  - cmd/ctx/agent_page_test.go
  - cmd/ctx/core_cmd.go
  - cmd/ctx/agent_cmd.go
  - cmd/ctx/maintainers.go
  - cmd/ctx/agent_mail.go
  - cmd/ctx/agent_close.go
  - cmd/ctx/agent_lease.go
  - cmd/ctx/agent_dx_polish_test.go
  - internal/ctxclient/brief.go
  - internal/ctxclient/workflow.go
---

# Proposal: Полировка Agent DX для команд `ctx agent`

## Why

Реальная эксплуатация `ctx agent` выявила 5 системных проблем удобства для ИИ-агентов (Agent DX):
1. `ctx agent brief --dir .` выполняется ~24с и выводит 42 КБ текста (последовательный обход всех linked worktrees, `O(N^2)` попарные `git merge-tree`, полный дамп 58 волн), а в подсказках `Next:` печатает человеческие команды (`ctx start <slug>`, `ctx worktree sync`, `ctx spec repin`) вместо `ctx agent ...`.
2. `ctx agent page wait` возвращает полный 15–17 КБ `body_markdown` чекпоинта обратно в контекст агента, хотя для реакции на решение нужны только метаданные и `page.response`.
3. `ctx agent start <slug>` хардкодит пустую `capability` в `ScaffoldOpenSpecChange`, из-за чего создается лишняя заглушка `specs/ctx-cli-and-home/spec.md` даже для других capabilities.
4. `ctx agent maintainers list` игнорирует отсутствие `--json` и всегда выводит сырой JSON с `"$schema"`, выбиваясь из стиля остальных `list`-команд (`spec list`, `task list`, `lease list`).
5. Встречается разнобой флагов `--task` vs `--task-id` и `--repo` vs `--dir` между `page`, `mail`, `close`, `lease`, `handoff`.

## What Changes

- **`ctx agent page wait` (`cmd/ctx/agent_page.go`):** добавить флаг `--full` (по умолчанию `false`). При `!c.Full` очищать `page.body_markdown` перед выводом JSON, сохраняя полную схему `actionPageEnvelope` (`page.id`, `page.status`, `page.response`, `page_url`).
- **`ctx agent brief` (`internal/ctxclient/brief.go`, `cmd/ctx/core_cmd.go`):**
  - Добавить `BriefOptions{Full bool}` и `BuildBriefWithOptions` (при этом `BuildBrief` сохраняет прежнее поведение `Full: true`).
  - Распараллелить обход linked worktrees (bounded concurrency) и запросы к `CTX Hub` (`ListProposals`, `/api/v1/inbox`, `/api/v1/leases`).
  - В быстром режиме по умолчанию (`--full=false` и `--json=false`): пропускать `O(N^2)` попарные `merge-tree` между чужими ветками и меж-worktree обход волн, ограничивать вывод linked worktrees до 5 наиболее активных и сворачивать `WavePlan` в 1 строку сводки.
  - В `BriefCmd.Run` для агентского контекста (`cli.executorKind == "agent"`) выводить агентские подсказки `ctx agent ...` (`ctx agent start <slug> --why "..."`, `ctx agent sync`, `ctx agent spec validate/repin`).
- **`ctx agent start --capability` (`cmd/ctx/agent_cmd.go`, `cmd/ctx/core_cmd.go`, `internal/ctxclient/workflow.go`):** добавить флаг `--capability` (алиас `--cap`) и пробрасывать `opts.Capability` в `ScaffoldOpenSpecChange` (при пустом значении сохраняется прежний канонический fallback).
- **`ctx agent maintainers list` (`cmd/ctx/maintainers.go`):** выводить компактный текст по умолчанию (JSON только с `--json`), убирать служебное поле `"$schema"` при JSON-выводе `maintainers list|resolve`.
- **Алиасы флагов (`cmd/ctx/agent_page.go`, `agent_mail.go`, `agent_close.go`, `agent_lease.go`):** унифицировать двусторонние алиасы `--task` / `--task-id` и `--repo` / `--dir` (в `close`), не ломая существующие вызовы.

## Boundaries & Constraints

- **Always:**
  - Сохранять 100% обратную совместимость существующих JSON-схем, флагов и всех существующих unit-тестов (`agent_page_test.go`, `wave4_cli_test.go`, `openspec_scaffold_canonical_test.go`, `brief_leases_test.go`).
  - Использовать только Go stdlib и существующие зависимости проекта.
- **Ask First:**
  - Изменение HTTP API контрактов `ctx-serve` (в рамках этого изменения серверный API не меняется).
- **Never:**
  - Не удалять и не ослаблять существующие тесты.
  - Не менять поведение `BuildBrief` (без Options) в сторону потери полей, ожидаемых существующими тестами.

## Non-Goals

- Изменение REST API `ctx-serve` или схемы БД.
- Изменение `.agents/skills/ctx/` (обновляется отдельно после мержа CLI).
