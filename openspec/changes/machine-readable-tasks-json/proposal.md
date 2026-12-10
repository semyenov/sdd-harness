# Proposal: Machine-Readable `tasks.json` Registry and Append-Only `progress.jsonl`

## Context

OpenSpec changes track human-readable checklists in `tasks.md` and behavioral scenarios in `specs/<capability>/spec.md`. Automated agents and verification pipelines need a deterministic, machine-readable registry of scenarios (`tasks.json`) and an immutable verification audit log (`progress.jsonl`) to track scenario status transitions (`pending`, `failing`, `passing`) and verification evidence hashes without parsing prose.

## Goals

- Define Go data structures `TaskRegistry`, `ScenarioTask`, and `ProgressEntry` in `internal/openspec/tasks_registry.go`.
- Implement `GenerateTaskRegistryFromSpecs(changeDir string) (*TaskRegistry, error)` to deterministically parse `#### Scenario:` headings from `specs/*/spec.md`, compute a canonical `SpecSHA256`, and generate `tasks.json`.
- Implement `RecordScenarioVerification(changeDir, scenarioID string, passed bool, evidenceHash, actor, sessionID string) error` to atomically update `tasks.json` and append a JSON line to `progress.jsonl`.

## Non-Goals

- Replacing `tasks.md` for human checklists.
- Integrating with database tables or HTTP endpoints (covered by separate changes).
