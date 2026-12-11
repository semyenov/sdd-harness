# Capability: inline-tui-polish

## Requirements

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

### Requirement: Guided four-stage rollout indicator and contextual actions
The inline TUI SHALL evaluate a four-stage rollout state from `brief` and `workDir`:
1. Hub connected (`brief.ControlPlane.Reachable`),
2. Repository initialized (`.agents/hooks.json`, `.codex/hooks.json`, `.openspec`, or `openspec/` exists in `workDir`),
3. Brownfield Discovery completed (`discovery_state` is neither `needs_discovery` nor `partial`),
4. Ready to work (all three stages completed).

While not all three stages are completed, the inline TUI header SHALL render a compact single-line rollout progress indicator using the five-color semantic theme palette, and the main menu SHALL surface a contextual first recommended action for the current incomplete stage (Hub setup/doctor hint, inline `ctx init` via `ctxclient.InitRepoHooks`, or inline Brownfield Discovery via `openspec.DiscoverRepository`) while keeping the menu at most 9 items and preserving Russian hotkey normalization. When all three stages are completed, the rollout indicator and rollout menu items SHALL be hidden to avoid visual noise.

#### Scenario: Hub offline shows step 1 active and setup hint
- **GIVEN** a brief snapshot with `ControlPlane.Reachable == false`
- **WHEN** `View()` and `menuActions()` are evaluated
- **THEN** the header renders the compact rollout indicator with Hub as the current step and the menu surfaces the Hub setup/doctor guidance with `ctx setup --url ... --token-stdin`

#### Scenario: Hub reachable but repository uninitialized shows step 2 active and inline init action
- **GIVEN** a brief snapshot with `ControlPlane.Reachable == true` and a `workDir` without `.agents/hooks.json`, `.codex/hooks.json`, `.openspec`, or `openspec/`
- **WHEN** `View()` and `menuActions()` are evaluated
- **THEN** the header renders `[✓] Hub` and `[→] Init` and the first recommended menu item is `Инициализировать репозиторий (ctx init)` which runs `ctxclient.InitRepoHooks`

#### Scenario: Repository initialized but discovery needed shows step 3 active and inline discover action
- **GIVEN** a brief snapshot with `ControlPlane.Reachable == true`, an initialized repository, and `DiscoveryState.Status` equal to `needs_discovery` or `partial`
- **WHEN** `View()` and `menuActions()` are evaluated
- **THEN** the header renders `[✓] Hub`, `[✓] Init`, and `[→] Discovery` and the first recommended menu item is `Запустить Brownfield Discovery (ctx agent discover)` which runs `openspec.DiscoverRepository`

#### Scenario: All rollout stages completed hides rollout indicator
- **GIVEN** a brief snapshot with `ControlPlane.Reachable == true`, an initialized repository, and `DiscoveryState.Status` equal to `complete` (or `greenfield` / nil)
- **WHEN** `View()` and `menuActions()` are evaluated
- **THEN** the header omits the `Внедрение:` rollout progress line and no rollout-only setup/init/discover items are added to the menu

### Requirement: Snapshot loading timeout budget and concurrent review fetch without starvation
When `Model.loadSnapshotCmd` (`internal/tui/inlinehelper/commands.go`) loads the TUI snapshot, it SHALL allocate a context timeout budget sufficient for `ctxclient.BuildBrief` plus follow-up Hub review queries (at least `8s`, replacing the starved `3s` timeout).
When `brief.ControlPlane.Reachable` is true, `loadSnapshotCmd` SHALL fetch `ListProposals` and `ListSpecs` concurrently using `sync.WaitGroup` with bounded per-call timeouts and deterministic ordering (proposals followed by unapproved specs) so Hub latency does not starve review items.

#### Scenario: TUI snapshot succeeds and loads review items when Hub and brief calls take over 2 seconds
- **GIVEN** a local test git repository and an `httptest.Server` serving health, proposals, inbox, leases, and specs with moderate latency
- **WHEN** `Model.loadSnapshotCmd()` executes
- **THEN** `snapshotMsg` completes with `err == nil`, a non-nil `brief`, and both pending proposals and unapproved specs in `reviewItems`

### Requirement: Post-cleanup workDir reset to repository root in inline TUI
When `Model.runDoneOption` (`internal/tui/inlinehelper/modes.go`) completes `ctxclient.FinishChange` with `res.CleanedUp == true`, it SHALL emit `actionDoneMsg` with `refresh: true` and `goToMenu: true` so the TUI triggers a state refresh after deleting the active worktree.
When `Model.loadSnapshotCmd` (`internal/tui/inlinehelper/commands.go`) runs on the Bubble Tea update loop and detects that `m.workDir` no longer exists on disk, it SHALL synchronously resolve the surviving main repository root (checking `m.cfg.WorkDir`, surviving `.git` ancestors of `m.workDir`, and `m.brief.LinkedWorktrees` via `ctxclient.ListWorktrees`), reset `m.workDir` to that repository root on the main goroutine without data races, and refresh the snapshot from the repository root so subsequent TUI operations do not run in a deleted directory.

#### Scenario: Finishing and cleaning up the active linked worktree resets m.workDir to the repository root
- **GIVEN** an inline TUI `Model` whose `m.workDir` points to a linked feature worktree `.worktrees/feat-demo` with a ready-to-finish change
- **WHEN** `runDoneOption(1)` executes `FinishChange` with `Merge: true, Cleanup: true` (`res.CleanedUp == true`) and the resulting `actionDoneMsg` is processed by `Model.Update`
- **THEN** `m.workDir` is reset to the surviving main repository root on disk
- **AND** `Model.Update` triggers a snapshot refresh against that repository root with no data race under `-race`
