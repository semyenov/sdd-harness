# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Stdlib-Only Fast Hook Shim and Local Daemon IPC
The harness SHALL split into a long-lived daemon (`harnessd` listening on `/run/harness/harnessd.sock`) and a thin `harness-hook` binary using ONLY the Go standard library so every hook invocation completes with minimal latency (<5 ms IPC overhead) and normalizes `pi-go`, `codex`, and `agy` payloads into one canonical contract.

#### Scenario: Architecture test enforces stdlib-only imports in harness-hook
- **GIVEN** the Go module dependency graph of `cmd/harness-hook`
- **WHEN** `go test` runs the dependency guard test
- **THEN** any non-stdlib external import in `cmd/harness-hook` fails the test

#### Scenario: Native agent hook payloads normalize identically
- **GIVEN** equivalent `PreToolUse` payloads from `pi-go`, `codex` (`snake_case`), and `agy` (`camelCase`) targeting a blocked command
- **WHEN** `harness-hook` forwards each payload to `harnessd`
- **THEN** `harnessd` evaluates the exact same policy and `harness-hook` emits native `{"decision":"deny",...}` for `agy` and exit code `2` with stderr reason for `codex` and `pi-go`

### Requirement: Worktree Binding and Sandbox-Safe Context Materialization
On `SessionStart` and whenever `harnessd` receives `spec.updated` or `context.updated` over SSE, `harnessd` SHALL verify that the session runs inside a dedicated `git worktree` and materialize `.context/brief.md`, `.context/spec.md`, and `.context/materials/` (sharding Markdown >12 KiB by `## ` headings), registering `.context/` in the worktree's `.git/info/exclude`.

#### Scenario: Live team context update refreshes active worktree without dirtying Git
- **GIVEN** Developer A has an active agent session in `/workspace/worktrees/task-1`
- **WHEN** Developer B approves a new decision in `control-plane` emitting `context.updated`
- **THEN** `harnessd` updates `.context/materials/` and `.context/brief.md` inside `/workspace/worktrees/task-1`, `git status --porcelain` remains clean, and the next `before_turn` hook injects a compact (<1 KiB) update notice

#### Scenario: Implement phase refuses unapproved or missing spec
- **GIVEN** a session configured in SDD phase `implement` without an approved `spec_id` and `spec_sha256`
- **WHEN** `SessionStart` or `before_turn` runs
- **THEN** `harnessd` blocks execution with an explicit error explaining that an approved spec binding is required

### Requirement: SDD Phase and Boundary Policy Enforcement on PreToolUse
`harnessd` MUST evaluate `PreToolUse` calls using `cel-go` rules plus `filepath.EvalSymlinks` boundary checks to enforce SDD phase permissions (`spec`, `implement`, `review`), prevent path escapes outside the worktree, and block destructive or credential-reading commands.

#### Scenario: Spec phase blocks code edits
- **GIVEN** a session in SDD phase `spec`
- **WHEN** the agent invokes a file write or edit targeting `internal/api/server.go`
- **THEN** `PreToolUse` denies the tool call and allows writes only under `openspec/`, `specs/`, or `docs/`

#### Scenario: Implement phase blocks silent edits to frozen approved spec
- **GIVEN** a session in SDD phase `implement` pinned to approved `openspec/specs/auth/spec.md`
- **WHEN** the agent attempts to modify `openspec/specs/auth/spec.md` directly
- **THEN** `PreToolUse` denies the edit and instructs the agent to file a spec-delta proposal instead

#### Scenario: Symlink path traversal outside worktree is denied
- **GIVEN** a symlink inside the worktree pointing to `/etc/passwd` or another repository
- **WHEN** the agent attempts to write or read through that symlink
- **THEN** `filepath.EvalSymlinks` detects the root escape and `PreToolUse` denies the call

#### Scenario: Review phase enforces strict read-only tools
- **GIVEN** a session in SDD phase `review`
- **WHEN** the agent invokes `write`, `edit`, or a mutating shell command
- **THEN** `PreToolUse` denies the call

### Requirement: Prompt Secret Blocking on Before-Turn
On `before_turn` (`UserPromptSubmit` in `codex`, `PreInvocation` in `agy`, pre-turn in `pi-go`), `harnessd` MUST scan the user prompt with `gitleaks/v8/detect` and fail closed if a secret is present.

#### Scenario: Secret pasted in prompt is blocked before model invocation
- **GIVEN** an active session for `agy` or `codex`
- **WHEN** a prompt contains an AWS secret key or private PEM block
- **THEN** `before_turn` blocks the model call (`terminationBehavior: "terminate"` for `agy`, exit code `2` for `codex`/`pi-go`) without logging the raw secret

### Requirement: File-Write SHA-256 Evidence and Redacted Audit on PostToolUse
On `PostToolUse`, `harnessd` SHALL compute a bounded (<=32 MiB) `O_NOFOLLOW` SHA-256 hash of files written inside the worktree and enqueue a redacted audit event to `control-plane` (never containing raw file bodies or prompts).

#### Scenario: Successful file edit produces verifiable SHA-256 audit record
- **GIVEN** an agent completes an edit to `internal/harness/policy.go`
- **WHEN** `PostToolUse` runs
- **THEN** `harnessd` hashes the canonical file via `O_NOFOLLOW`, records `file_path` and `file_sha256`, and uploads the redacted audit event to `control-plane`

### Requirement: Deterministic Stop Verification Gate and Circuit Breaker
On `Stop` in phase `implement`, `harnessd` MUST inspect actual `git status` and `git diff` (never relying on model claims), verify no unacknowledged spec drift occurred, execute `.harness/checks.json`, force continuation on failure up to a bounded retry limit, and write `.context/admission.json` + submit `POST /api/v1/admissions` on green checks.

#### Scenario: Failing unit test forces agent to continue and fix
- **GIVEN** modified Go code in the worktree and `.harness/checks.json` defining `go test ./...`
- **WHEN** `Stop` fires and `go test ./...` fails on attempt `1` (below circuit breaker limit `3`)
- **THEN** `harnessd` returns `continue` (`agy`) or exit code `2` (`codex`/`pi-go`) with the truncated failing test output and increments the turn's retry counter

#### Scenario: Circuit breaker halts infinite Stop-fix loop
- **GIVEN** `Stop` has already forced continuation `3` times in the current turn (`stop_retries >= max_stop_retries`)
- **WHEN** `Stop` fires again with failing checks
- **THEN** `harnessd` allows termination with an explicit `checks_failed_limit_reached` status, writes no passing `admission.json`, and records the failed state in `control-plane`

#### Scenario: Green checks produce immutable SHA-bound admission
- **GIVEN** clean tracked state or committed branch `HEAD = C1`, pinned approved `spec_sha256 = S1` with no drift, and all `.harness/checks.json` commands passing
- **WHEN** `Stop` runs
- **THEN** `harnessd` writes `.context/admission.json` binding `(spec_id, spec_sha256=S1, commit_sha=C1, checks_passed=true)` and posts the admission to `control-plane`
