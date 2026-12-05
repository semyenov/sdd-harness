# Capability: tui-cli

## ADDED Requirements

### Requirement: Idiomatic Charm v2 Inline Helper Ergonomics
The inline terminal helper (`internal/tui/inlinehelper`) SHALL adopt Bubble Tea v2 and Lip Gloss v2 inline conventions: reactive light/dark styling via `tea.BackgroundColorMsg` and `lipgloss.LightDark`, persistent scrollback output via `tea.Println`, animated spinner with terminal `ProgressBar`/`ProgramStatus`, real terminal cursor forwarding via `tea.View.Cursor`, Markdown preview via `glamour/v2` in a scrollable `viewport`, and adaptive `bubbles/v2/help` keybindings.

#### Scenario: Adaptive theme reacts to BackgroundColorMsg
- **WHEN** the inline helper receives `tea.BackgroundColorMsg`
- **THEN** it SHALL update its Light/Dark palette without blocking I/O and continue rendering with `AltScreen = false`

#### Scenario: Text inputs expose a real terminal cursor
- **WHEN** the inline helper enters `modeStart` or `modeSearch`
- **THEN** `tea.View.Cursor` SHALL be non-nil and positioned at the active text input coordinates

#### Scenario: Busy operations animate spinner and report terminal progress
- **WHEN** an async action (`sync`, `search`, `approve`, `done`, `check`) is running in the inline helper
- **THEN** the view SHALL render an animated spinner and set `View.ProgressBar` and `View.ProgramStatus` to working state, and emit a `tea.Println` scrollback summary upon completion

#### Scenario: Approval preview renders Markdown in a scrollable viewport
- **WHEN** a user opens a pending proposal or draft specification in `modeApproveDetail`
- **THEN** the helper SHALL render its Markdown body via `glamour/v2` inside a scrollable `viewport`

### Requirement: Interactive Huh v2 Inline Forms for Direct Human Approve/Reject
When `ctx approve` or `ctx reject` is run in an interactive TTY without `--json` or `-y`, `ctx` SHALL present inline `charm.land/huh/v2` selection and confirmation forms (with Markdown preview) while preserving non-interactive output outside a TTY.

#### Scenario: Direct ctx approve in non-TTY preserves scriptable output
- **WHEN** `ctx approve` is run outside a TTY or with `--json` or `-y`
- **THEN** `ctx` SHALL bypass interactive `huh/v2` forms and keep deterministic non-interactive behavior
