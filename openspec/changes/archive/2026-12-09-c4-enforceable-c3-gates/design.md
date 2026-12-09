# Design: c4-enforceable-c3-gates

## Architecture Overview

`openspec.CheckArchitecture(ctx, worktreeRoot)` is the single deterministic C3 architecture fitness engine. Both `internal/harness` and `internal/ctxclient` already have `openspec` in their `allowed_imports` in `openspec/architecture.yaml`.

### 1. Deterministic `arch_fitness` step in `harness.RunChecks` (`internal/harness/stop_gate.go`)

`harness.RunChecks` is invoked by:
- `harnessd` Stop-gate in `phase=implement` (`internal/harness/engine_hooks.go`),
- `ctx agent check` (`cmd/ctx/core_cmd.go`),
- `ctx next --run` and the TUI inline helper.

After all configured `.harness/checks.json` steps pass (and even when `plan == nil` or `len(plan.Steps) == 0`), `RunChecks` calls `runArchFitnessCheck(ctx, worktreeRoot)`:
- If `openspec/architecture.yaml` does not exist in `worktreeRoot`, skip without adding a result (backward compatible).
- Run `openspec.CheckArchitecture` under a bounded timeout (`defaultStepTimeoutSec`).
- If `rep.C3Status == openspec.C3StatusFailed` with a single `go_list_error` violation and `exec.LookPath("go")` fails, skip gracefully instead of failing so minimal `launchd` environments without Go in `PATH` do not enter an infinite Stop-gate retry loop.
- If `!rep.ManifestValid`, `rep.C3Status == openspec.C3StatusFailed`, or `len(rep.Violations) > 0`, append a failed `contracts.CheckResult` named `arch_fitness` (`Passed: false, ExitCode: 1`) containing formatted violations (`[rule] component -> forbidden_import: message`) and return `passed = false`.
- Otherwise (`C3StatusPassed` or `C3StatusSkippedNonGo`), append a passing `arch_fitness` `contracts.CheckResult` and return `passed = true`.

### 2. Pre-flight C3 gate in `ctxclient.FinishChange` (`internal/ctxclient/agent_ops.go`)

Before `FinishChange` mutates anything (before `ArchiveChange`, `commitFinishChanges`, or `git merge`), it calls `checkFinishArchitectureGate(ctx, absDir)`:
- If `openspec/architecture.yaml` does not exist, return `nil` (backward compatible with repos and tests without C4 manifests).
- Call `openspec.CheckArchitecture(ctx, absDir)`.
- If `rep.C3Status == openspec.C3StatusMissing` or `rep.C3Status == openspec.C3StatusSkippedNonGo`, return `nil`.
- If `!rep.ManifestValid`, `rep.C3Status == openspec.C3StatusFailed`, or `len(rep.Violations) > 0`, return a descriptive error listing all violations (`[rule] component -> forbidden_import: message`), aborting `FinishChange` fail-closed with zero side effects.

## Verification Strategy

- `internal/harness/c4_stop_gate_test.go`: tests `harness.RunChecks` and `harness.Engine` Stop-gate in `phase=implement` for C3 violation blocking, clean module admission, missing `openspec/architecture.yaml` pass-through, and missing `go` binary in `PATH` graceful skip.
- `internal/ctxclient/c4_gates_test.go`: tests `harness.RunChecks` and `ctxclient.FinishChange` for C3 violation blocking (verifying active change is not archived), clean module success, non-Go manifest pass-through, and missing `openspec/architecture.yaml` pass-through.
