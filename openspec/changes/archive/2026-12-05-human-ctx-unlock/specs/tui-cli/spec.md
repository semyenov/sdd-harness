# Capability: tui-cli

## ADDED Requirements

### Requirement: Simple Human Audit Unlock Command and Inline Helper Action
The `ctx` CLI SHALL provide a single-word human command `ctx unlock [reason]` (with optional reason and interactive `huh/v2` confirmation in a TTY) and an inline helper action when unresolved audit markers exist, while keeping `ctx audit reconcile` working for compatibility.

#### Scenario: Human runs ctx unlock when markers exist
- **WHEN** a developer runs `ctx unlock -y` (or confirms interactively in a TTY) with unresolved audit markers present
- **THEN** `ctx` SHALL reconcile the audit gap with a default or provided reason and clear the unresolved markers

#### Scenario: Inline helper surfaces unresolved audit markers
- **WHEN** unresolved audit markers exist in the local `AuditSpool`
- **THEN** `internal/tui/inlinehelper` SHALL display the blocked marker count and offer an interactive unlock action that reconciles the markers and returns to the refreshed menu
