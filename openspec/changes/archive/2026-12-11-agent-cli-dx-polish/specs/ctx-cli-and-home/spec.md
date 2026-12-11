# Capability: ctx-cli-and-home

## ADDED Requirements

### Requirement: Compact default output for `ctx agent page wait`
`ctx agent page wait` SHALL omit `page.body_markdown` (set to empty string) from its JSON output by default so that checkpoint decisions do not re-inject multi-kilobyte OpenSpec bodies into agent context, while preserving all decision fields (`page.id`, `page.status`, `page.response`, `page_url`). Passing `--full` SHALL retain the full `page.body_markdown`.

#### Scenario: Default page wait strips body_markdown while keeping response fields
- **GIVEN** an answered action page with a large `body_markdown`
- **WHEN** an agent runs `ctx agent page wait --id <uuid>` without `--full`
- **THEN** the JSON output contains `page.status == "answered"`, `page.response.selected_ids`, `page.response.comment`, and `page_url`
- **AND** `page.body_markdown` is empty

#### Scenario: Full page wait preserves body_markdown
- **GIVEN** an answered action page with non-empty `body_markdown`
- **WHEN** an agent runs `ctx agent page wait --id <uuid> --full`
- **THEN** the JSON output preserves the original `page.body_markdown`

### Requirement: Fast and compact `ctx agent brief` with agent-oriented hints
`ctx agent brief` SHALL support `--full` (default `false`). When `--full` and `--json` are not set, `ctx agent brief` SHALL skip cross-worktree `O(N^2)` pairwise `merge-tree` scans and multi-worktree wave scans, cap printed linked worktrees to 5 prioritized entries with an overflow hint, summarize `WavePlan` in a single compact line, and emit `ctx agent ...` commands in `NextStep` / drift hints instead of human-only commands.

#### Scenario: Agent brief prints agent CLI hints and compact wave summary
- **GIVEN** a repository with active changes and no `--full` flag
- **WHEN** an agent runs `ctx agent brief --dir .`
- **THEN** the `Следующий:` hint references `ctx agent start <slug> --why "..."` (not `ctx start <slug>`)
- **AND** linked worktrees beyond 5 and full wave lists are summarized compactly with pointer commands

### Requirement: Explicit `--capability` flag on `ctx agent start`
`ctx agent start` SHALL accept an optional `--capability` (alias `--cap`) flag and pass it to `ScaffoldOpenSpecChange` so the initial delta spec is created directly under `specs/<capability>/spec.md`. When omitted, existing canonical fallback behavior SHALL be preserved.

#### Scenario: Start scaffolds directly into requested capability
- **GIVEN** a repository with `canonical_capabilities` containing `ctx-cli-and-home` and `context-pack`
- **WHEN** an agent runs `ctx agent start my-pack-fix --why "Fix pack" --capability context-pack`
- **THEN** `openspec/changes/my-pack-fix/specs/context-pack/spec.md` is created
- **AND** no extra `specs/ctx-cli-and-home/spec.md` placeholder is generated

### Requirement: Consistent `maintainers list` default output and `--task`/`--task-id` flag aliases
`ctx agent maintainers list` SHALL output compact human/agent-readable text by default and clean JSON without `$schema` when `--json` is passed. `ctx agent` subcommands accepting a task identifier (`page create`, `mail`, `close`, `lease register`, `handoff`, `maintainers resolve`) SHALL accept both `--task` and `--task-id`.

#### Scenario: Maintainers list defaults to compact text and strips schema in JSON
- **GIVEN** a configured capability maintainer in CTX Hub
- **WHEN** an agent runs `ctx agent maintainers list` without `--json`
- **THEN** compact text listing `capability -> reviewer` is printed
- **AND** with `--json`, valid JSON without `$schema` is printed

#### Scenario: Task flag aliases accepted across agent commands
- **GIVEN** an agent invoking `ctx agent page create --task <uuid>` or `ctx agent close --task-id <uuid>`
- **WHEN** the CLI parses arguments
- **THEN** both `--task` and `--task-id` bind to the task identifier without unknown-flag errors
