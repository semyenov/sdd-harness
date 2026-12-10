# Tasks: C4 Export and C4 Drift Gate

## 1. Deterministic C4 Export (`internal/openspec/arch_export.go`)
- [ ] Implement `ExportArchitecture`, `ExportArchitectureStructurizr`, and `ExportArchitectureMermaid` in `internal/openspec/arch_export.go`.
- [ ] Ensure deterministic sorting, identifier sanitization, and escaping for Structurizr DSL and Mermaid C4 outputs.
- [ ] Add unit tests in `internal/openspec/arch_export_test.go` covering Structurizr DSL export, Mermaid C4 export, determinism across reordered inputs, escaping of special characters, and error handling for nil/invalid format.

## 2. C1/C2 Drift Detection (`internal/openspec/arch_drift.go`)
- [ ] Implement `CheckC4Drift`, `C4DriftReport`, and `C4DriftFinding` in `internal/openspec/arch_drift.go`.
- [ ] Implement `cmd/*` entrypoint discovery (`package main`) and matching against `containers` / `components.packages`.
- [ ] Implement `exposes` contract slug verification against `openspec/specs/<slug>/spec.md`.
- [ ] Implement `missing_c1_system` warning check and deterministic finding sorting.
- [ ] Add unit tests in `internal/openspec/arch_drift_test.go` covering clean repo, undeclared `cmd/*` entrypoint, missing exposed spec, missing `c1.system` warning, and deterministic ordering.

## 3. CLI and CHECKPOINT 2 Gate (`cmd/ctx/arch_export_cmd.go`)
- [ ] Implement `ctx arch export --format structurizr|mermaid [--dir .] [--out <file>]` in `cmd/ctx/arch_export_cmd.go`.
- [ ] Integrate C1/C2 drift output and error gating into `arch check` reporting helpers.
- [ ] Add hermetic CLI tests in `cmd/ctx/arch_export_cmd_test.go` covering stdout export, `--out` file export, unsupported format error, and C1/C2 drift check pass/fail output.

## 4. Verification
- [ ] Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
- [ ] Run `ctx agent arch check --dir .` on the repository itself to verify zero drift.
