# Capability: ctx-skill-refresh

## ADDED Requirements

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
`.agents/skills/ctx/SKILL.md` and `step-03`..`step-05` SHALL enforce a clear work-visibility protocol so the user can always observe agent progress in both chat and `CTX Hub`: maintaining a live step checklist (when the client supports it), announcing phase transitions and background operations with concise 1-2 line updates (`[Шаг X/5]`, concrete files/checks with PASS/FAIL), recording milestone L0 notes via `ctx agent log --dir <wt>` in `/tasks/{id}`, and surfacing links to active tasks, checkpoints, and subagents in the bottom `>`-block.

#### Scenario: User sees structured progress during implementation and review
- **GIVEN** an agent executing `step-03-implement.md` and `step-04-review.md`
- **WHEN** completing a task batch, running background verification, or transitioning to review
- **THEN** the skill instructs updating the live checklist, emitting a 1-2 line factual status (stage, changed files, check PASS/FAIL), and posting a milestone L0 note via `ctx agent log` to `/tasks/{id}` without spamming routine micro-steps
