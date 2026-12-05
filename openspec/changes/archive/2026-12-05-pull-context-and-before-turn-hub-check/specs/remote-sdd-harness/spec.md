# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Lightweight Control-Plane Check on Every BeforeTurn with On-Demand Agent Material Pull
`harnessd` SHALL NOT auto-materialize `.context/materials/` via `/api/v1/context/pack` on `SessionStart` or `BeforeTurn`; instead, `BeforeTurn` SHALL perform a lightweight, fast check against `control-plane` metadata (`specs` and `approved proposals`), remaining silent when nothing changed and injecting a concise delta notice only when new or updated specs or approved decisions appear.

#### Scenario: BeforeTurn stays silent when server has no new updates
- **WHEN** `BeforeTurn` polls `OnCheckHubUpdates` and the server snapshot matches the previously seen specs and approved proposals
- **THEN** `harnessd` SHALL allow the turn without adding hub-update noise or materializing `.context/materials/`

#### Scenario: BeforeTurn notifies agent when a new approved decision or updated spec appears
- **WHEN** `BeforeTurn` polls `OnCheckHubUpdates` and detects a newly approved proposal or a newer spec revision on the server
- **THEN** `harnessd` SHALL inject a concise `Team hub updated:` notice directing the agent to pull details via `ctx agent`, and SHALL flag `SPEC DRIFT` if the pinned remote spec SHA changed

#### Scenario: Offline control-plane does not block BeforeTurn
- **WHEN** `OnCheckHubUpdates` returns a network or timeout error on `BeforeTurn`
- **THEN** `harnessd` SHALL still allow the turn using local worktree state

### Requirement: Compact .ctx Worktree State Directory with Legacy Fallback
Local worktree state (`session.json`, `admission.json`, and explicit materialized artifacts) SHALL be written under `.ctx/` and excluded from Git via `.git/info/exclude` and `.gitignore`, while read paths SHALL transparently fall back to legacy `.context/` when `.ctx/` does not yet exist.

#### Scenario: New session binding writes to .ctx/session.json
- **WHEN** `ctxclient.SaveSessionBinding` saves a worktree session
- **THEN** it SHALL write `<worktree>/.ctx/session.json`, exclude `.ctx/` in `.git/info/exclude`, and `harnessd` SHALL resolve it on subsequent hook events

#### Scenario: Existing legacy .context/session.json continues to resolve
- **WHEN** a worktree still contains `.context/session.json` and has no `.ctx/session.json`
- **THEN** `harnessd` and `ctxclient.LoadSessionBinding` SHALL read the legacy `.context/session.json` without failing
