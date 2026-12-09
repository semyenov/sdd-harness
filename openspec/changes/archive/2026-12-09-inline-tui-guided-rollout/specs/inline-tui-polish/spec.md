# Delta Specification: inline-tui-polish

## ADDED Requirements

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
