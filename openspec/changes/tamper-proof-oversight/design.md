# Design: Tamper-Proof Oversight in `ctx hook`

## Architecture

All checks run synchronously inside `PolicyEngine.Evaluate` in `internal/harness/oversight.go` during `PreToolUse`, before CEL evaluation and before any tool execution.

### 1. Protected Control-Plane Paths

`checkProtectedPathWrite(in ToolCheckInput, rawPath, relPath string)` evaluates write/delete file tools:

- Resolves `~` and `$HOME` prefixes against `os.UserHomeDir()` (with `filepath.Clean` and slash normalization) to detect `~/.config/ctx/credentials.json` and `~/.ctx/credentials.json` even when the path is outside the worktree root.
- Normalizes `relPath` inside the worktree to detect:
  - `.agents/skills/ctx` or `.agents/skills/ctx/...`
  - `.config/ctx/credentials.json` and `.ctx/credentials.json`
  - `openspec/architecture.yaml` when `!in.AllowArchitectureEdit`
- Returns `DecisionDeny` with `Status: "oversight_protected_path"` and a descriptive `Reason` prefixed with `[oversight_protected_path]`.

For shell tools (`isShell && cmdText != ""`), `checkProtectedPathShellMutation(cmdText string, allowArchEdit bool)` checks whether a mutating shell command references any protected path and denies with `Status: "oversight_protected_path"`. Read-only shell commands (e.g. `cat .agents/skills/ctx/SKILL.md` or `cat openspec/architecture.yaml`) remain allowed.

### 2. Linear-Time Shell Obfuscation Guard

`detectShellObfuscation(cmd string) (ruleCode, reason string, blocked bool)` uses pure O(N) string scanning without `regexp` to prevent ReDoS and guarantee `<1 ms` execution:

- `oversight_obfuscation_base64_pipe`: splits command into pipe-separated stages (respecting quotes) and checks if any stage invokes `base64` with `-d`, `-D`, or `--decode` followed by a downstream stage invoking a shell (`sh`, `bash`, `zsh`, `dash`, `ash`, `ksh`, `eval`, `source`).
- `oversight_obfuscation_eval_subst`: scans command segments for an `eval` command token followed by `$(` or backtick command substitution.
- `oversight_obfuscation_python_exec`: scans command segments for `python` / `python3` with `-c` followed by `exec(`.

### 3. Performance Budget

- Zero regex compilation or backtracking in `oversight.go`.
- Verified via `BenchmarkPolicyEngineOversight` in `internal/harness/oversight_test.go` to stay orders of magnitude below the `<25 ms` `ctx hook` fast-path budget.
