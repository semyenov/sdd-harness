# Proposal: c4-enforceable-c3-gates

## Why

The repository already defines C4/C3 component boundaries in `openspec/architecture.yaml` and provides deterministic verification via `openspec.CheckArchitecture`, but C3 fitness checks are currently enforced only when invoked manually via `ctx agent arch check`. Without automatic enforcement in `harness.RunChecks` (used by `ctx agent check` and the `harnessd` Stop-gate in `phase=implement`) and in `ctxclient.FinishChange` (`ctx agent finish`), agents can introduce forbidden cross-component imports or `stdlib_only` violations and ship them before anyone notices.

## What Changes

- Automatically run `openspec.CheckArchitecture` as the deterministic `arch_fitness` check inside `harness.RunChecks` (`internal/harness/stop_gate.go`) whenever `openspec/architecture.yaml` is present in the worktree, failing closed on violations and skipping cleanly when the manifest is absent or when `go` is unavailable in `PATH` (for example in a minimal `launchd` environment).
- Enforce a fail-closed C3 architecture pre-flight gate inside `ctxclient.FinishChange` (`internal/ctxclient/agent_ops.go`) before archiving, committing, or merging whenever `openspec/architecture.yaml` is present, reporting violations in a clear `component -> forbidden_import` format and skipping cleanly when the manifest is absent or `stack != "go"`.
- Add hermetic unit tests (`internal/ctxclient/c4_gates_test.go` and `internal/harness/c4_stop_gate_test.go`) covering every OpenSpec scenario.

## Boundaries & Constraints

- **Always:** Preserve backward compatibility for repositories and tests without `openspec/architecture.yaml`, keep all tests hermetic with `t.TempDir()`, and respect existing C3 component import boundaries in `openspec/architecture.yaml`.
- **Ask First:** Any changes to `openspec/architecture.yaml` schema, `internal/openspec/*` parser/fitness logic, or files outside Wave 1 scope.
- **Never:** Cause infinite Stop-gate retry loops when `go` is missing from `PATH`, mutate worktree state before pre-flight failure in `FinishChange`, or bypass SDD phase gates.

## Non-Goals

- Modifying `internal/openspec/*`, `internal/api/*`, `internal/jobs/*`, `internal/contextpack/*`, `internal/ctxclient/checkpoint.go`, or `internal/ctxclient/brief.go`.
- Adding non-Go C3 boundary analyzers (non-Go manifests remain `skipped_non_go`).
