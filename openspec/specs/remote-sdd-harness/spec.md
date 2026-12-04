# Capability: remote-sdd-harness

## Requirements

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

## ADDED Requirements

### Requirement: Durable Redacted Audit Spool
The daemon SHALL persist each redacted audit event with stable producer and event IDs on a durable local state volume before reporting it successfully audited, and retain it until a complete matching `audit.v1` acknowledgement identifies the producer, batch, and every event ID and payload hash. It MUST retain the batch on generic success, incompatible, incomplete, malformed or mismatched acknowledgements, and retry unknown outcomes without silent loss. The spool SHALL be access-restricted and MUST NOT contain raw prompts, credentials, PII, or file bodies.

#### Scenario: Audit survives outage and restart
- **GIVEN** an audit event has been durably spooled and the control-plane is unavailable
- **WHEN** the daemon restarts and the control-plane becomes available
- **THEN** the daemon retries the same producer and event ID and removes the event only after a complete matching acknowledgement

#### Scenario: Unknown or incompatible audit acknowledgement
- **GIVEN** a batch was accepted but its acknowledgement was lost, or an older server returns generic HTTP success
- **WHEN** the daemon receives no matching `audit.v1` acknowledgement
- **THEN** it retains the entire batch and retries with the same IDs and payloads without silently downgrading

### Requirement: Audit Failure Hook Semantics
Before allowing an action requiring post-action audit, the harness MUST durably persist a uniquely correlated pending-action marker; if it cannot do so, it MUST deny the action. It SHALL atomically resolve the marker only after final audit evidence or explicit reconciliation is durable. At startup it MUST scan unresolved markers before accepting gated actions or admissions and fail closed for affected sessions, or all sessions if their scope cannot be determined. If a pre-action hook cannot durably enqueue required evidence, the harness MUST deny the pending action. If a post-action hook cannot enqueue evidence, the harness MUST report the audit failure without claiming to undo the completed action, block subsequent gated actions and successful admission, and require explicit recovery and reconciliation of the audit gap. If a gap marker cannot be persisted, restart MUST remain fail-closed until operator recovery.

#### Scenario: Pre-action spool failure
- **GIVEN** the spool is full or unwritable before a gated action
- **WHEN** its pre-action hook requires an audit event
- **THEN** the hook denies the pending action with an explicit sanitized audit error

#### Scenario: Post-action spool failure
- **GIVEN** an action has already completed and the spool is unwritable
- **WHEN** its post-action hook cannot record evidence
- **THEN** the harness reports that audit failed without asserting that the action was prevented, blocks later gated actions and successful admission, and requires explicit gap recovery

#### Scenario: Crash before post-action audit
- **GIVEN** the pre-action marker is durable and the action may have completed
- **WHEN** the daemon crashes before the post-action hook durably records evidence and restarts
- **THEN** the unresolved marker blocks the session's gated actions and admission until explicit operator reconciliation records the outcome or audit gap

#### Scenario: Marker storage unavailable at startup
- **GIVEN** marker storage cannot be read and affected sessions cannot be identified
- **WHEN** the daemon starts
- **THEN** it blocks all gated actions and admissions until the storage is restored and unresolved markers are reconciled

### Requirement: Durable SSE Processing Cursor
The daemon SHALL process SSE events in order and persist a control-plane-scoped stream epoch and cursor only after required context and drift effects, including pending work for unavailable sessions, are durable. Effects MUST be idempotent under replay. The daemon SHALL use the server's explicit retention-gap and stream-reset protocol, not assume numeric sequence continuity. Cursor persistence, parsing, ordering, incompatible protocol, and explicit replay-gap failures SHALL be surfaced and MUST NOT silently advance the cursor. Recovery SHALL use all pages of one authorized `recovery.v1` snapshot and its bounded lease, atomically install its complete state and snapshot-bound cursor, and hand off to replay while the lease remains valid. An expired or invalid lease, mixed snapshot or failed installation MUST leave the previous cursor unadvanced and require a fresh recovery attempt.

#### Scenario: Crash between effects and checkpoint
- **GIVEN** an event's effects are durable but its cursor checkpoint is not
- **WHEN** the daemon restarts and reconnects using the previous `Last-Event-ID` and stream epoch
- **THEN** the event is replayed safely without losing or duplicating logical effects and the cursor advances after successful processing

#### Scenario: Materialization or checkpoint failure
- **GIVEN** an event requires context refresh or drift marking
- **WHEN** a required effect or cursor write fails
- **THEN** the daemon reports the failure and does not advance past the event, which remains eligible for retry

#### Scenario: Explicit replay gap or reset
- **GIVEN** the server returns HTTP `409` with `replay_gap` or `stream_reset` for the saved cursor
- **WHEN** the daemon reconnects
- **THEN** it stops incremental processing, reports recovery required and resumes only after a full authoritative resynchronization and new snapshot-bound cursor

#### Scenario: Recovery expires during pagination
- **GIVEN** the daemon has fetched only some recovery snapshot pages
- **WHEN** the retention lease expires before replay handoff
- **THEN** the daemon discards the partial attempt, does not advance its old cursor, and requests a fresh snapshot

#### Scenario: Crash during snapshot installation
- **GIVEN** recovery has fetched every snapshot page but installation has not durably completed
- **WHEN** the daemon crashes and restarts
- **THEN** it does not expose a partial snapshot or advance the cursor and resumes only with a valid complete snapshot and lease or a fresh recovery

#### Scenario: Numeric sequence jump
- **GIVEN** valid increasing event IDs have a numeric gap but the server confirms the cursor is within retained history
- **WHEN** the daemon processes the replay
- **THEN** it processes the events in order without treating the numeric gap alone as lost history
