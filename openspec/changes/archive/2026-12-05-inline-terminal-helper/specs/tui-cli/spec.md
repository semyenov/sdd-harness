# Capability: tui-cli

## ADDED Requirements

### Requirement: Default Inline Terminal Helper for Interactive ctx
When invoked with no arguments inside an interactive TTY, `ctx` SHALL launch a compact inline terminal helper (`AltScreen = false`) rather than a fullscreen alt-screen TUI, while preserving `ctx tui` for the legacy fullscreen workbench and concise usage output outside a TTY.

#### Scenario: Inline helper renders without alt-screen takeover
- **WHEN** the inline terminal helper renders its view
- **THEN** `tea.View.AltScreen` SHALL be `false` and the view SHALL display worktree status, control-plane status, and an interactive menu navigable via arrows, numbers, `Tab`, `Enter`, and `q`/`Esc`

#### Scenario: Quick actions return to refreshed inline menu
- **WHEN** a user runs a quick action (`sync`, `search`, `approve`, `reject`, `done`, or `web`) inside the inline terminal helper
- **THEN** the helper SHALL execute the action, display a concise result, refresh local/control-plane summary, and remain in the inline menu until the user exits with `q`/`Esc`

#### Scenario: Agent launch hands off the native TTY cleanly
- **WHEN** a user chooses to launch an agent (from the current worktree, a linked worktree, or after creating a new feature) in the inline terminal helper
- **THEN** the helper SHALL exit cleanly with a `LaunchAgent` result so `ctx` launches the selected agent (`agy`, `codex`, or `pigo`) directly on the native terminal without an embedded PTY

#### Scenario: Non-TTY invocation prints concise usage without hanging
- **WHEN** `ctx` is invoked with no arguments outside a TTY
- **THEN** `ctx` SHALL print the concise Russian usage summary and exit with code 0
