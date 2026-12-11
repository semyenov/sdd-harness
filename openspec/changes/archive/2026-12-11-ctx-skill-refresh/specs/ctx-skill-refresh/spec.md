# Capability: ctx-skill-refresh

## ADDED Requirements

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
