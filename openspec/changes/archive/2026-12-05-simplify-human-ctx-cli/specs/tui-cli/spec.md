# Capability: tui-cli

## ADDED Requirements

### Requirement: Simplified Human CLI Verbs and Clean Help Output
The `ctx` CLI SHALL present a concise set of everyday human commands (`go`, `start`, `status`, `next`, `done`/`finish`, `approve`, `reject`, `sync`, `search`, `web`) plus `agent` in `ctx --help`, while keeping legacy and plumbing commands (`brief`, `pack`, `check`, `spec`, `proposal`, `worktree`, `audit`, `chat`, `tui`) hidden from default help yet fully functional.

#### Scenario: Human runs ctx --help or non-TTY ctx
- **WHEN** a developer runs `ctx --help` or runs `ctx` without arguments outside a TTY
- **THEN** the output SHALL highlight the everyday human commands (`go`, `start`, `status`, `next`, `done`, `approve`, `sync`, `search`, `web`) and the `ctx agent` namespace without cluttering the screen with hidden plumbing commands

#### Scenario: Positional agent shortcut in ctx go
- **WHEN** a developer runs `ctx go codex` (or `ctx go agy` / `ctx go pigo`)
- **THEN** `ctx` SHALL select that agent without requiring the `--agent` flag, while continuing to accept `--agent` for backward compatibility

### Requirement: Human-Friendly Status, Unified Sync, Clean Search, and One-Step Done
The `ctx` CLI SHALL provide readable, low-friction defaults for human status inspection, context synchronization, search, and feature completion.

#### Scenario: Readable ctx status with Web Portal and pending count
- **WHEN** a developer runs `ctx status`
- **THEN** `ctx` SHALL display the worktree branch, phase, active tasks, linked worktrees, control-plane reachability, Web Portal URL, pending proposals count, and recommended next step (or JSON when `--json` is passed)

#### Scenario: Unified ctx sync refreshes both control-plane and local context
- **WHEN** a developer runs `ctx sync` in a worktree
- **THEN** `ctx` SHALL trigger control-plane source sync and refresh local `.context/` files in a single command

#### Scenario: Compact human ctx search
- **WHEN** a developer runs `ctx search <query>`
- **THEN** `ctx` SHALL print compact UTF-8-safe human-readable hits without `$schema` boilerplate (and full JSON when `--json` is passed)

#### Scenario: One-command ctx done with auto-detected change
- **WHEN** a developer runs `ctx done` (or `ctx finish`) inside a feature worktree without specifying a change name
- **THEN** `ctx` SHALL automatically resolve the active OpenSpec change, archive and validate it, and when `-m`/`--merge` is supplied, merge into `main`, trigger sync, and clean up the linked worktree and branch unless `--no-cleanup` is set

### Requirement: Frictionless Governance Approval and Web Portal Shortcut
The `ctx` CLI SHALL let humans approve or reject pending proposals and draft specs without manually copying 64-character SHA-256 hashes, and open the Web Portal directly.

#### Scenario: List pending governance items with ctx approve
- **WHEN** a developer runs `ctx approve` with no arguments
- **THEN** `ctx` SHALL list pending proposals and draft specifications with short IDs/slugs, titles, and short SHA-256 prefixes

#### Scenario: Approve a proposal or spec by ID prefix or slug
- **WHEN** a developer runs `ctx approve <id-or-slug>` and confirms `[y/N]` (or passes `-y`/`--yes`)
- **THEN** `ctx` SHALL fetch the current record, display its summary and short SHA-256, and submit the exact `expected_sha256` (and `expected_revision` for specs) to control-plane

#### Scenario: Reject a pending proposal with reason
- **WHEN** a developer runs `ctx reject <id> [reason]` and confirms `[y/N]` (or passes `-y`/`--yes`)
- **THEN** `ctx` SHALL submit `POST /api/v1/proposals/{id}/reject` using the exact fetched `blob_sha256`

#### Scenario: Print or open Web Portal URL with ctx web
- **WHEN** a developer runs `ctx web --print`
- **THEN** `ctx` SHALL output the effective control-plane Web Portal URL without launching a browser
