# Proposal: Tamper-Proof Oversight in `ctx hook`

## Why

Autonomous agents running under `ctx hook` (`PreToolUse`) can attempt to weaken or bypass their own governance perimeter by modifying control-plane files (such as `.agents/skills/ctx/`, `~/.config/ctx/credentials.json`, `~/.ctx/credentials.json`, or `openspec/architecture.yaml`) or by executing obfuscated shell payloads (`base64 -d | sh`, `eval $(...)`, `python -c ... exec(...)`) to evade static command checks.

All `ctx hook` checks must stay well within the `<25 ms` fast-path latency budget without introducing regex backtracking risks.

## What Changes

1. Add deterministic tamper-proof path protection in `internal/harness` (`PolicyEngine.Evaluate`) that blocks unauthorized agent writes and deletions targeting:
   - `.agents/skills/ctx/`
   - `~/.config/ctx/credentials.json`
   - `~/.ctx/credentials.json`
   - `openspec/architecture.yaml` (unless explicitly permitted via task context flag `AllowArchitectureEdit`)
2. Add a linear-time (`<1 ms`, zero-regex) shell obfuscation detector in `internal/harness` that denies:
   - `base64 -d` / `--decode` piped to a shell (`sh`, `bash`, `zsh`, etc.)
   - `eval $(...)` and backtick `eval` command substitutions
   - `python` / `python3 -c` payloads containing `exec(`
3. Return `hookwire.DecisionDeny` with a structured rule code in `Status` and a human-readable explanation in `Reason`.
4. Add unit tests and a Go benchmark verifying `<25 ms` hook policy evaluation budget.

## Impact

- Affected packages: `internal/harness/`
- New OpenSpec capability delta: `openspec/changes/tamper-proof-oversight/specs/harness-oversight/spec.md`
- No external dependencies, no database migrations, no breaking API changes.
