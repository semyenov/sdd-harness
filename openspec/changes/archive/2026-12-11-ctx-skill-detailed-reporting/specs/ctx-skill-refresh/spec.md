# Capability: ctx-skill-refresh

## MODIFIED Requirements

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
