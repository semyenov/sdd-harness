# Design: cli-consolidate-specs-audit

## Overview

Инструмент аудита `openspec/specs/` работает локально и детерминированно на базе `openspec.LoadConfig(root)` и сканирования каталога `openspec/specs/`.

## Data Model (`internal/openspec/spec_audit.go`)

- `SpecAuditClassification`: `"canonical"` или `"non_canonical"`.
- `SpecAuditEntry`:
  - `Capability string` (`json:"capability"`)
  - `Classification string` (`json:"classification"`)
  - `SpecPath string` (`json:"spec_path"`)
  - `HasSpecFile bool` (`json:"has_spec_file"`)
  - `Requirements int` (`json:"requirements"`)
  - `Scenarios int` (`json:"scenarios"`)
- `SpecAuditSummary`:
  - `Total int` (`json:"total"`)
  - `Canonical int` (`json:"canonical"`)
  - `NonCanonical int` (`json:"non_canonical"`)
  - `TotalRequirements int` (`json:"total_requirements"`)
  - `TotalScenarios int` (`json:"total_scenarios"`)
- `SpecAuditReport`:
  - `Root string` (`json:"root"`)
  - `CanonicalConfigured int` (`json:"canonical_configured"`)
  - `Summary SpecAuditSummary` (`json:"summary"`)
  - `Entries []SpecAuditEntry` (`json:"entries"`)

Подсчет требований (`### Requirement: ...`) и сценариев (`#### Scenario: ...`) выполняется построчно с пропуском содержимого fenced code blocks (`` ``` `` и `~~~`), аналогично `ValidateSpecMarkdown`. Записи в `Entries` сортируются лексикографически по `Capability`.

Метод `(r *SpecAuditReport) FormatMarkdown() string` формирует читаемый Markdown/текстовый отчет с итоговой сводкой и таблицами/списками `canonical` и `non_canonical` каталогов.

## CLI Contract (`cmd/ctx/agent_spec_cmd.go`)

Подкоманда `ctx agent spec audit`:
- `--dir <path>` (по умолчанию `.`): корень репозитория с каталогом `openspec/`.
- `--json`: вывести `SpecAuditReport` в формате JSON.
- `--strict`: вернуть ошибку (exit code 1), если `Summary.NonCanonical > 0`.

## Security & C3 Boundaries

- Команда только читает локальные файлы `openspec/config.yaml` и `openspec/specs/*/spec.md`.
- Не обращается к сети, БД, OpenViking или `~/.ctx`.
- Соответствует C3-границам: `cmd/ctx` вызывает `internal/openspec`.
