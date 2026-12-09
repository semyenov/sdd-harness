# Capability: inline-tui-polish

## ADDED Requirements

### Requirement: Five-color semantic CTX palette
The inline TUI theme SHALL use a 5-color semantic palette (Warm Stone neutrals, Terracotta accent for Brand/Cursor/Spinner, Emerald for OK, Amber for Warn, Crimson for Err) adapted for both light and dark terminals via `lipgloss.LightDark`.

#### Scenario: Light and dark themes use semantic CTX palette
- **GIVEN** `NewTheme(false)` and `NewTheme(true)` are constructed
- **WHEN** the theme styles are inspected
- **THEN** Brand, Cursor, and Spinner use Terracotta tones, OK uses Emerald, Warn uses Amber, Err uses Crimson, and neutral styles use Warm Stone tones distinct between light and dark modes

### Requirement: Russian keyboard layout hotkey normalization
The inline TUI SHALL normalize Russian keyboard layout hotkeys (`й->q`, `о->j`, `л->k`, `к->r`, `а->f`, `ф->a`, `н->y`, `ч->x`, `г->u`, `щ->o`, `,->?`) in all navigation modes without altering text input in `modeStart` and `modeSearch`.

#### Scenario: Russian hotkeys work in navigation modes
- **GIVEN** the inline TUI is in a navigation mode (`modeMenu`, `modeApproveList`, `modeApproveDetail`, `modeWorktrees`, `modeUnlock`)
- **WHEN** the user presses a Russian layout equivalent hotkey (such as `о`, `л`, `ф`, `к`, `,`, `й`)
- **THEN** the TUI performs the corresponding navigation or action

#### Scenario: Russian text input is preserved in input modes
- **GIVEN** the inline TUI is in `modeStart` or `modeSearch`
- **WHEN** the user types Russian characters (such as `о`, `л`, `й`)
- **THEN** the characters are passed unchanged to the text input widget

### Requirement: Fast triage from approval list and canonical links
The inline TUI SHALL support direct approve (`a`/`y`) and reject (`r`/`x`) actions from `modeApproveList`, keeping focus in `modeApproveList` while pending items remain, and SHALL display canonical resource URLs (`/proposals/{id}`, `/specs/{slug}`, `/tasks/{id}`, `/pages/{id}`, `/timeline`).

#### Scenario: Fast triage returns focus to approval list when items remain
- **GIVEN** `modeApproveList` has two pending items
- **WHEN** the user presses `a` or `r` on the first item and the action completes
- **THEN** the item is triaged, a canonical URL is included in the result, and focus remains in `modeApproveList` for the remaining item

### Requirement: Snapshot header indicators
The inline TUI header (`renderHeader`) SHALL display compact indicators for `discovery_state` (when `needs_discovery` or `partial`), active agents count, and pending checkpoints count.

#### Scenario: Header renders discovery state, active agents, and pending checkpoints
- **GIVEN** a brief snapshot with `discovery_state=needs_discovery` (or `partial`), active agent leases, and pending checkpoints
- **WHEN** `View()` renders the header
- **THEN** the header includes compact indicators for discovery state, active agents, and pending checkpoints

### Requirement: Simplified main menu UX
The inline TUI main menu SHALL omit the duplicate static `Команды: ctx open ...` footer line and SHALL expose at most 9 menu items so every item is reachable via `1-9` shortcuts.

#### Scenario: Main menu has at most 9 items and no duplicate static command line
- **GIVEN** all conditional menu items are active
- **WHEN** `menuActions()` and `View()` are evaluated
- **THEN** `menuActions()` returns at most 9 items and `View()` does not contain the static `Команды: ctx open` line
