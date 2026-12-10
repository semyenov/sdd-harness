# Spec Drift and Rework Telemetry Specification

## ADDED Requirements

### Requirement: Detect orphan production code changes without spec updates

`DetectSpecDrift` SHALL inspect `changedFiles` and identify production code files under `cmd/` or `internal/` (excluding `*_test.go`) that were modified without any companion edit under `openspec/specs/` or `openspec/changes/`.

#### Scenario: Production code edited without spec updates emits orphan_changes
- GIVEN `changedFiles` contains `internal/openspec/spec_drift.go` and `cmd/ctx/main.go` and no files under `openspec/specs/` or `openspec/changes/`
- WHEN `DetectSpecDrift` is called
- THEN `Status` is `"orphan_changes"`
- AND `OrphanCodeFiles` contains `cmd/ctx/main.go` and `internal/openspec/spec_drift.go` in sorted order

#### Scenario: Production code edited alongside a spec change is clean
- GIVEN `changedFiles` contains `internal/openspec/spec_drift.go` and `openspec/changes/spec-drift-and-rework-telemetry/specs/spec-drift/spec.md`
- WHEN `DetectSpecDrift` is called
- THEN `Status` is `"clean"`
- AND `OrphanCodeFiles` is empty

#### Scenario: Test-only and non-production edits are clean
- GIVEN `changedFiles` contains only `internal/openspec/spec_drift_test.go` and `README.md`
- WHEN `DetectSpecDrift` is called
- THEN `Status` is `"clean"`
- AND `OrphanCodeFiles` is empty

### Requirement: Compute short-term rework churn across a commit window

`ComputeShortTermChurn` SHALL aggregate file edits across `commitFiles`, compute `TotalEdits`, `UniqueFiles`, `ReworkRatio` (fraction of unique files edited at least twice), and return `HighChurnFiles` sorted lexicographically.

#### Scenario: Repeated edits to the same files produce rework ratio and high-churn list
- GIVEN a 3-commit window where `internal/a.go` is edited in 3 commits, `internal/b.go` in 2 commits, and `internal/c.go` and `internal/d.go` in 1 commit each
- WHEN `ComputeShortTermChurn` is called
- THEN `TotalEdits` is 7
- AND `UniqueFiles` is 4
- AND `ReworkRatio` is 0.5
- AND `HighChurnFiles` is `["internal/a.go", "internal/b.go"]`

#### Scenario: Empty commit window returns zero churn
- GIVEN an empty `commitFiles` slice
- WHEN `ComputeShortTermChurn` is called
- THEN `TotalEdits` is 0
- AND `UniqueFiles` is 0
- AND `ReworkRatio` is 0
- AND `HighChurnFiles` is empty
