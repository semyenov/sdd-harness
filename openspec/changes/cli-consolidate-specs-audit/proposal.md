# Proposal: cli-consolidate-specs-audit

## Why

В `openspec/specs/` со временем накапливаются одноразовые и исторические каталоги возможностей, не входящие в канонический список `canonical_capabilities` из `openspec/config.yaml`. Без детерминированного CLI-инструмента аудита сложно оценить масштаб фрагментации, увидеть количество требований и сценариев в каждом каталоге и контролировать соблюдение таксономии в CI.

## What Changes

1. Добавить в `internal/openspec/spec_audit.go` функцию `AuditSpecs(root string) (*SpecAuditReport, error)`, которая читает `openspec/config.yaml` (`CanonicalCapabilities`), сканирует каталоги `openspec/specs/`, классифицирует каждый каталог как `canonical` или `non_canonical`, подсчитывает требования и сценарии и формирует структурированный отчет (JSON и текстовый/Markdown вывод).
2. Добавить в `cmd/ctx/` подкоманду `ctx agent spec audit [--dir .] [--json] [--strict]`. При `--strict` команда завершается с ненулевым кодом возврата при обнаружении `non_canonical` каталогов.
3. Покрыть аудит и CLI unit-тестами в `internal/openspec/spec_audit_test.go` и `cmd/ctx/agent_spec_cmd_test.go`.

## Boundaries & Constraints

- Реализация исключительно на чистом Go (`internal/openspec`, `cmd/ctx`), без внешних зависимостей и сетевых вызовов.
- Операция `ctx agent spec audit` строго read-only: не изменяет файлы в `openspec/`.
- Тесты герметичны (`t.TempDir()`, без обращения к `~/.ctx` или `.worktrees/`).

## Non-Goals

- Автоматическое слияние или удаление `non_canonical` каталогов из `openspec/specs/`.
- Изменение логики `ctx agent spec validate` или `ctx agent finish`.
