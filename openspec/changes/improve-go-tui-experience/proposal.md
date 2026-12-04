# Proposal: Improve the Go TUI Experience

Status: implementation strategy superseded by approved change `rebuild-go-tui`. Migration export, local-client handoff safety, and regression contracts defined here remain carried forward by `rebuild-go-tui`.

## Why

Operators need a clearer, more responsive terminal experience without losing the existing SDD, team governance, and worktree workflows. Crush offers useful high-level UX inspiration for discoverability, keyboard navigation, and feedback, but its source is not an implementation dependency or a template for this change.

## What Changes

- Improve the existing Go `ctx tui` with discoverable contextual actions, clear focus and progress feedback, responsive layout, and predictable cancellation and recovery.
- Remove embedded chat from the Go TUI and hand off to an operator-selected supported local client instead; do not change OpenTUI or its chat.
- Preserve task/worktree ownership, contextual handoff, existing SDD hooks and local and remote workflows, refresh on client exit, authorization, confirmations, and offline behavior.
- Specify migration and regression tests, including unavailable clients and failed launches; record that this change is approved while retaining the coordination and migration gates before production implementation.
- Specify independent implementation and review boundaries: no copying Crush FSL-licensed code or assets. Any proposal to fork Crush is outside this change and requires separate license review and approval before work begins.

## Capabilities

### Modified Capabilities
- `operator-tui`: operator interaction, workflow continuity, accessibility and responsiveness.
- `tui-cli`: existing navigation, local discovery and interactive agent handoff remain available.

## Non-Goals

No fork or incorporation of Crush code, assets, or branding; no replacement of the Go TUI with OpenTUI; no control-plane API, agent adapter, governance, or scripted CLI redesign; no UI monolith, personal mail/chat feeds, or extra trackers. This is a specification only, not a production implementation.
