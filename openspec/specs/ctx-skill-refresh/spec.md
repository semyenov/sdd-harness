# Capability: ctx-skill-refresh

## Requirements

### Requirement: Complete `ctx agent` CLI Reference Coverage
The skill reference `.agents/skills/ctx/references/cli-and-ops.md` SHALL document all 28 top-level `ctx agent` commands defined in `cmd/ctx/agent_cmd.go` (`team-task`, `page`, `mail`, `log`, `propose`, `brief`, `start`, `phase`, `task`, `spec`, `pack`, `search`, `proposal`, `check`, `diff`, `finish`, `close`, `merge-sync`, `sync`, `lease`, `handoff`, `maintainers`, `audit`, `checkpoint`, `wave`, `ov`, `arch`, `discover`) and their agent-accessible subcommands (`spec audit`, `arch init`, `ov status|consistency|skills`, `wave plan|status`, `maintainers list|resolve`, `handoff create|list|accept|complete|decline`).

#### Scenario: Agent looks up coordination and diagnostic commands
- GIVEN an agent reading `.agents/skills/ctx/references/cli-and-ops.md`
- WHEN the agent needs to check parallel wave overlaps, resolve capability maintainers, hand off a task, audit OpenSpec canonicality, or diagnose OpenViking
- THEN the reference lists the exact `ctx agent` subcommands (`wave plan|status`, `maintainers list|resolve`, `handoff create|list|accept|complete|decline`, `spec audit`, `ov status|consistency|skills`) and key `ctx agent start` coordination flags (`--ticket`, `--wave`, `--owned-path`, `--depends-on`) without exposing operator-only governance commands as agent-callable.

#### Scenario: Operator-only commands remain separated
- GIVEN `.agents/skills/ctx/references/cli-and-ops.md`
- WHEN an agent checks which commands are restricted to human operators
- THEN governance and admin commands (`ctx approve`, `ctx unlock`, `ctx ov reindex`, `ctx wave up|merge`, `ctx maintainers set|remove`) are clearly marked as human-only.

### Requirement: Lean Progressive Disclosure in `SKILL.md` and Step Files
`.agents/skills/ctx/SKILL.md` SHALL remain a concise router (<= 100 lines) following Progressive Disclosure, delegating flag-level syntax to `references/cli-and-ops.md`, while step files (`step-01`, `step-02`, `step-04`, `step-05`) SHALL reference the updated `ctx agent` workflow commands (`brief --dir .` without `--json` by default, `wave plan`, `maintainers resolve`, `handoff create`, `spec audit`).

#### Scenario: Default briefing avoids JSON context bloat
- GIVEN an agent following `.agents/skills/ctx/step-01-brief-and-route.md`
- WHEN performing the interactive session briefing
- THEN the step instructs using text `ctx agent brief --dir .` by default rather than `--json` to avoid large JSON payloads in the agent context.

### Requirement: Skill Evals Coverage for Updated `ctx agent` Capabilities
`.agents/skills/ctx/evals/evals.json` SHALL use `skill_name: "ctx"`, remain valid JSON with all referenced fixture files present, and include evaluation scenarios covering parallel wave/handoff coordination and OpenViking/OpenSpec diagnostics (`ov consistency`, `spec audit`).

#### Scenario: Evals manifest integrity check
- GIVEN `.agents/skills/ctx/evals/evals.json`
- WHEN validated for JSON syntax and referenced `files` paths
- THEN the manifest parses cleanly, has `skill_name == "ctx"`, preserves existing eval cases, and every file listed in `evals[].files` exists under `.agents/skills/ctx/`.

### Requirement: Self-Consistent Skill Router and Non-Feature Routing Table
`.agents/skills/ctx/SKILL.md` SHALL stay within 85 lines, contain zero dangling cross-references or phantom artifacts (such as `tasks.json`, `progress.jsonl`, `BlindReviewBundle`, or removed sections), provide a concise routing table for non-feature requests (knowledge search, diagnostics, parallel waves, handoff/maintainers, team tasks), and define the single canonical `CHECKPOINT` formatting and SSE wait protocol referenced by step files without copy-paste duplication.

#### Scenario: No dangling references or missing required CLI flags across skill files
- **GIVEN** all markdown files under `.agents/skills/ctx/`
- **WHEN** audited for internal cross-references and `ctx agent start` invocations
- **THEN** no file references removed `SKILL.md` sections (`Scope Standard`, `Actionable, Logical, Testable`) or unimplemented artifacts (`tasks.json`, `BlindReviewBundle`)
- **AND** every `ctx agent start <slug>` example includes `--why` (and mentions `--capability` where applicable)

### Requirement: Operational Failure Modes and Updated Agent DX Coverage
`.agents/skills/ctx/references/cli-and-ops.md` and `step-01`..`step-05` SHALL document updated `ctx agent` defaults (`start --capability`, compact `brief` with `--full`, compact `page wait` with `--full`, text default for `maintainers list`, `--task`/`--task-id` aliases) and explicit recovery procedures for real operational failure modes: switching worktree to `phase=review` before waiting on `CHECKPOINT 2`, handling `dirty main` during `finish --merge` without discarding user work, and respecting `ctx hook` read-only shell rules and `oversight_protected_path`.

#### Scenario: Recovery guidance covers dirty main and oversight blocks
- **GIVEN** an agent consulting `step-05-finalize-and-sync.md` or `references/cli-and-ops.md`
- **WHEN** `ctx agent finish --merge` fails due to uncommitted changes on `main` or `ctx hook` blocks a write with `oversight_protected_path`
- **THEN** the instructions explicitly forbid silently resetting `main` or bypassing hooks and provide safe operator handoff steps (`git stash` / `[K]` or patch bundle)

### Requirement: Structured `team-task-chat.md` and Expanded Failure-Mode Evals
`.agents/skills/ctx/team-task-chat.md` SHALL organize its instructions under clear Markdown sections while preserving all existing workflow rules, and `.agents/skills/ctx/evals/evals.json` SHALL include scenarios and existing fixture files covering `start --capability`, `oversight_protected_path`, and `dirty main` handling.

#### Scenario: All 11 eval scenarios and fixtures validate cleanly
- **GIVEN** `.agents/skills/ctx/evals/evals.json`
- **WHEN** parsed as JSON and checked against `.agents/skills/ctx/`
- **THEN** it contains all prior scenarios (`id: 1..8`) plus new failure-mode scenarios (`id: 9, 10, 11`), and every referenced fixture file exists

### Requirement: Explicit Work Visibility Protocol for the User
`.agents/skills/ctx/SKILL.md` and `step-02`..`step-05` SHALL enforce a detailed, structured progress-reporting protocol so the user clearly observes every stage of work in both chat and `CTX Hub`:
- maintaining a live step checklist (`update_steps` when available);
- emitting a structured 5-10 line progress update at each stage transition and logical task batch containing: stage/progress marker (`[Шаг X/5 · этап · M/N]`), concrete findings (`path:line` / logs), changed files with rationale, exact verification commands with `PASS`/`FAIL` and duration (including root cause and fix if anything failed), and next action / background status;
- removing artificial `<= 15-20 lines` compression on checkpoints in favor of structured scannability in chat while keeping full OpenSpec documents on `/pages/{id}`;
- logging milestone L0 notes via `ctx agent log --dir <wt>` into `/tasks/{id}` at 4 milestones: post-research findings, per-batch implementation + test outcomes, review triage results, and blockers/waits.

#### Scenario: Agent reports detailed stage progress and logs milestones to CTX Hub
- **GIVEN** an agent executing `step-02-spec.md` through `step-05-finalize-and-sync.md`
- **WHEN** completing research, an implementation batch, or review triage (including recovering from a failed test)
- **THEN** the agent outputs a structured progress report with `[Шаг X/5]`, concrete `path:line` findings, per-file change rationale, actual check results (`PASS`/`FAIL` with timing), and the next step
- **AND** records milestone L0 updates via `ctx agent log --dir <wt>` so the `/tasks/{id}` timeline reflects live progress
