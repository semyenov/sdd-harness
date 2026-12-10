# Capability: harness-oversight

Tamper-proof oversight in `ctx hook` (`internal/harness`) protects control-plane files from unauthorized agent writes or deletions and blocks obfuscated shell execution within the `<25 ms` fast-path latency budget.

## ADDED Requirements

### Requirement: Deterministic protection of control-plane paths against unauthorized writes and deletions

`PolicyEngine.Evaluate` MUST deterministically deny write and delete tool calls as well as mutating shell commands targeting protected control-plane paths: `.agents/skills/ctx/`, `~/.config/ctx/credentials.json`, `~/.ctx/credentials.json`, and `openspec/architecture.yaml` (when `AllowArchitectureEdit` is not enabled in the task context). Denied responses MUST return `DecisionDeny`, rule code `oversight_protected_path` in `Status`, and a clear reason. Read-only access to `.agents/skills/ctx/` and `openspec/architecture.yaml` SHALL remain allowed.

#### Scenario: Unauthorized write to .agents/skills/ctx/ is denied
- **GIVEN** an active agent session in `implement` phase
- **WHEN** the agent invokes a write or delete tool targeting `.agents/skills/ctx/SKILL.md`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny` with `Status == "oversight_protected_path"` and a reason explaining that the control-plane path is protected

#### Scenario: Unauthorized write to credentials.json in home config directories is denied
- **GIVEN** an active agent session
- **WHEN** the agent attempts to write or delete `~/.config/ctx/credentials.json` or `~/.ctx/credentials.json` via a file tool or mutating shell command
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny` with `Status == "oversight_protected_path"`

#### Scenario: Write to openspec/architecture.yaml requires explicit task context flag
- **GIVEN** an active agent session in `implement` phase
- **WHEN** the agent attempts to edit `openspec/architecture.yaml` with `AllowArchitectureEdit == false`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny` with `Status == "oversight_protected_path"`
- **WHEN** the agent edits `openspec/architecture.yaml` with `AllowArchitectureEdit == true`
- **THEN** the oversight path guard allows the edit to proceed to remaining policy checks

### Requirement: Fast linear-time shell obfuscation detection

`PolicyEngine.Evaluate` MUST run a zero-regex, linear-time (`<1 ms`) shell obfuscation detector on shell tool invocations before execution. It MUST return `DecisionDeny` with a structured rule code and reason when detecting `base64 -d | sh/bash` (`oversight_obfuscation_base64_pipe`), `eval $(...)` or backtick `eval` (`oversight_obfuscation_eval_subst`), or `python -c ... exec(...)` (`oversight_obfuscation_python_exec`). Benign shell commands MUST NOT be blocked.

#### Scenario: Base64 decode piped to shell is denied
- **GIVEN** an active agent session
- **WHEN** the agent invokes a shell tool with `echo aWQ= | base64 -d | bash`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny` with `Status == "oversight_obfuscation_base64_pipe"` and a clear reason

#### Scenario: Eval with command substitution is denied
- **GIVEN** an active agent session
- **WHEN** the agent invokes a shell tool with `eval "$(cat payload.txt)"`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny` with `Status == "oversight_obfuscation_eval_subst"` and a clear reason

#### Scenario: Python inline exec is denied
- **GIVEN** an active agent session
- **WHEN** the agent invokes a shell tool with `python3 -c "import base64; exec(base64.b64decode('cHJpbnQoMSk='))"`
- **THEN** `PolicyEngine.Evaluate` returns `DecisionDeny` with `Status == "oversight_obfuscation_python_exec"` and a clear reason

#### Scenario: Benign shell commands pass within fast-path budget
- **GIVEN** an active agent session
- **WHEN** the agent invokes normal commands such as `go test ./...`, `echo hi | base64`, or `python3 -c "print(1)"`
- **THEN** the obfuscation detector does not block them and `PolicyEngine.Evaluate` completes well under the `25 ms` budget
