# Architecture Check Specification

## ADDED Requirements

### Requirement: No-orphan package coverage policy

`CheckArchitecture` SHALL verify that every Go package under `cmd/` and `internal/` belongs to ровно одному C3-компоненту в `openspec/architecture.yaml`, respecting the configured `fitness.orphan_mode` (`error`, `warning`, or `off`, defaulting to `error`).

#### Scenario: Orphan package reported as violation by default
- GIVEN a Go repository with a package `internal/orphan` not matched by any C3 component in `openspec/architecture.yaml`
- AND `fitness.orphan_mode` is not set
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `failed` and `Violations` contains an `uncovered_package` entry for `internal/orphan`

#### Scenario: Orphan package reported as warning when configured
- GIVEN a Go repository with a package `internal/orphan` not matched by any C3 component in `openspec/architecture.yaml`
- AND `fitness.orphan_mode` is set to `warning`
- WHEN `CheckArchitecture` runs on the repository
- THEN `C3Status` is `passed`
- AND `Warnings` contains an `uncovered_package` entry for `internal/orphan`

### Requirement: Agent Legibility Go AST file line budget

`CheckArchitecture` SHALL deterministically count lines of `.go` files under `cmd/` and `internal/` using `go/parser` and `go/token`, and emit a `file_line_budget` warning when a file exceeds `fitness.max_file_lines` (default `1200`).

#### Scenario: Oversized Go file emits file_line_budget warning
- GIVEN a Go repository with a `.go` file under `internal/` whose AST line count exceeds `fitness.max_file_lines`
- WHEN `CheckArchitecture` runs on the repository
- THEN `Legibility.OversizedFiles` includes that file with its exact line count
- AND `Warnings` contains a `file_line_budget` warning referencing the file path
- AND `C3Status` remains `passed` when there are no C3 import violations

### Requirement: AGENTS.md diet lint

`CheckArchitecture` SHALL inspect `AGENTS.md` in the repository root and emit warnings when its line count exceeds `fitness.agents_md_max_lines` (default `150`) or its estimated token count exceeds `fitness.agents_md_max_tokens` (default `1500`).

#### Scenario: Compact AGENTS.md passes diet lint without warnings
- GIVEN a repository with `AGENTS.md` containing at most 150 lines and at most 1500 estimated tokens
- WHEN `CheckArchitecture` runs on the repository
- THEN `AgentsMD.Present` is `true` and `AgentsMD.WithinBudget` is `true`
- AND `Warnings` contains no `agents_md_line_budget` or `agents_md_token_budget` entries

#### Scenario: Oversized AGENTS.md emits line and token budget warnings
- GIVEN a repository with `AGENTS.md` exceeding the configured line and token budgets
- WHEN `CheckArchitecture` runs on the repository
- THEN `AgentsMD.Present` is `true` and `AgentsMD.WithinBudget` is `false`
- AND `Warnings` contains `agents_md_line_budget` and `agents_md_token_budget` warnings
