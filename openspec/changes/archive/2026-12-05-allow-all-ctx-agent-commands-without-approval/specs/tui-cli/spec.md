# Capability: tui-cli

## ADDED Requirements

### Requirement: Codex Auto-Allow Rules for ctx agent Namespace
`ctx` worktree setup (`WriteWorktreeHooks` for `codex`) and local installation (`make install-local`) SHALL install a dedicated `sdd-harness.rules` file with `prefix_rule(..., decision="allow")` entries for `ctx agent` invocations so Codex CLI executes all `ctx agent ...` commands without prompting the user for confirmation.

#### Scenario: Preparing Codex hooks writes git-excluded sdd-harness.rules
- **WHEN** `ctxclient.WriteWorktreeHooks` configures Codex for a worktree
- **THEN** it SHALL write `.codex/rules/sdd-harness.rules` containing `prefix_rule(pattern=["ctx", "agent"], decision="allow")` and exclude `.codex/rules/` in `.git/info/exclude`
