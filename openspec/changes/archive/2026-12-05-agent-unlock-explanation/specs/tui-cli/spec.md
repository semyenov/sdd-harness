# Capability: tui-cli

## ADDED Requirements

### Requirement: Agent-Drafted Unlock Explanation for Human Confirmation
The `ctx agent` namespace SHALL provide `ctx agent audit explain "<explanation>"` so a local agent can draft a human-readable explanation for unresolved audit markers without unlocking them, and `ctx unlock` plus the inline helper SHALL display and pre-fill that explanation (or a clear marker-based summary) for one-step human confirmation.

#### Scenario: Agent drafts unlock explanation and human confirms with ctx unlock
- **WHEN** an agent runs `ctx agent audit explain "Проверен git status, изменений нет"` and the developer runs `ctx unlock -y`
- **THEN** `ctx agent audit explain` SHALL NOT remove the unresolved markers, and `ctx unlock` SHALL display the drafted explanation, record it in the reconciliation event, clear the markers, and remove the draft note
