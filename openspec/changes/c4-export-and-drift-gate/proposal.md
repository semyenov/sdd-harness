# Proposal: C4 Export (Structurizr DSL / Mermaid C4) and C4 Drift Gate

## Summary

Add deterministic export of `openspec/architecture.yaml` into Structurizr DSL and Mermaid C4 diagrams (`ctx arch export`), and add automated C1/C2 architecture drift detection (`CheckC4Drift`) surfaced in `arch check` and CHECKPOINT 2 verification.

## Motivation

`openspec/architecture.yaml` is the single source of truth for C1/C2/C3 architecture in CTX repositories. Today:
1. Teams and reviewers cannot export `openspec/architecture.yaml` into standard visual diagram formats (Structurizr DSL or Mermaid C4) without manual transcription, which quickly diverges from the manifest.
2. `ctx agent arch check` enforces C3 package import boundaries (`allowed_imports`, `stdlib_only`), but does not detect C1/C2 drift — such as adding a new binary entrypoint under `cmd/` that is missing from `openspec/architecture.yaml`, or declaring an `exposes` contract slug whose `openspec/specs/<slug>/spec.md` does not exist.

## Goals

- Provide deterministic, byte-stable export of `ArchitectureManifest` to:
  - Structurizr DSL (`--format structurizr`)
  - Mermaid C4 (`--format mermaid`)
- Expose export via `ctx arch export --format structurizr|mermaid [--dir .] [--out <file>]`.
- Provide automated C1/C2 drift detection (`internal/openspec/arch_drift.go`) comparing actual repository entrypoints (`cmd/*`) and `openspec/specs/<slug>/spec.md` against `openspec/architecture.yaml`.
- Surface C1/C2 drift findings in `arch check` (human-readable and JSON) so CHECKPOINT 2 catches architectural drift before merge.

## Non-Goals

- Rendering PNG/SVG images or bundling Node.js/Mermaid/Structurizr CLI runtimes (pure Go text generation only).
- Bidirectional sync (parsing `.dsl` or `.mmd` back into `openspec/architecture.yaml`).
- Modifying C3 import-boundary rules or other C4 worker files outside the isolated zone.

## Owned Scope

- `internal/openspec/arch_export.go` (and unit tests `internal/openspec/arch_export_test.go`)
- `internal/openspec/arch_drift.go` (and unit tests `internal/openspec/arch_drift_test.go`)
- `cmd/ctx/arch_export_cmd.go` (and unit tests `cmd/ctx/arch_export_cmd_test.go`)
