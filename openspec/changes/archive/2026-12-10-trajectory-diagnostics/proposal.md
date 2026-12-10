# Proposal: trajectory-diagnostics

## Summary

Add deterministic trajectory anti-pattern detection and error-lifecycle diagnosis to `internal/contracts` so agent execution traces can be analyzed without LLM calls or external state.

## Motivation

Long-running coding agents frequently exhibit repeatable failure modes:
- Consecutive search loops without making edits or running verification.
- Repeatedly re-reading the same target without intervening edits.
- Completing edits without running tests or verification afterward.
- Leaving earlier errors unresolved while continuing to execute steps.

A deterministic, pure-Go diagnostic function in `internal/contracts` provides a shared, testable contract for telemetry, review gates, and post-mortem analysis.

## Scope

- `openspec/changes/trajectory-diagnostics/`: OpenSpec proposal, design, tasks, and capability specification.
- `internal/contracts/trajectory_diagnose.go`: `TrajectoryEvent`, `AntiPatternFinding`, `TrajectoryDiagnosis`, and `DiagnoseTrajectory`.
- `internal/contracts/trajectory_diagnose_test.go`: Unit tests covering all anti-patterns, error recovery, unresolved root-cause attribution, and edge cases.
