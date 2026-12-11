# Capability: openviking-and-context-pack

## ADDED Requirements

### Requirement: Full-depth Tree scan and extended scan timeout in OpenViking client
`openviking.Client.Tree` SHALL pass explicit `TreeOptions` with deep traversal limits (`LevelLimit >= 16`, `NodeLimit >= 10000`, `IncludeAbstract = false`, `IncludeOverview = false`) and use `scanTimeout()` (at least `writeTimeout`, default `30s`) instead of the short `2s` `readTimeout`. `openviking.Client.CheckConsistency` SHALL also use `scanTimeout()`.

#### Scenario: Deep resources and consistency checks do not fail on 2s read timeout or depth-3 limit
- **GIVEN** an OpenViking client configured with default timeouts (`readTimeout = 2s`, `writeTimeout = 30s`) and resources nested 5-6 levels under `viking://resources/`
- **WHEN** `Client.Tree` or `Client.CheckConsistency` is invoked
- **THEN** `Client.Tree` requests deep traversal (`level_limit >= 16`, `node_limit >= 10000`) and both `Tree` and `CheckConsistency` use `scanTimeout()` instead of failing at `2s`

### Requirement: Truncated-Tree Guard in OpenViking Watchdog
`Watchdog.findMissingMaterials` SHALL normalize resource URIs (trimming trailing slashes) and MUST NOT trigger a blind mass republish of all materials when `Browser.Tree` returns directory entries (`dirCount > 0`) with zero leaf file entries. In that case, `findMissingMaterials` SHALL attempt `Browser.Glob` and probe via `Browser.Stat`; if a probed material already exists in OpenViking while no leaf entries were listed, `findMissingMaterials` MUST return an inspection error instead of classifying all materials as missing.

#### Scenario: Truncated directory-only Tree does not trigger mass republish when resources exist
- **GIVEN** 3 active PostgreSQL materials that already exist in OpenViking (`Stat` succeeds), while `Browser.Tree` returns only directory entries (0 leaf files) and `Browser.Glob` returns empty
- **WHEN** `Watchdog.RunOnce` runs
- **THEN** `Watchdog` records a `degraded` inspection error and publishes `0` resources instead of mass-republishing all materials

#### Scenario: Truly empty OpenViking still heals normally
- **GIVEN** active PostgreSQL materials where `Browser.Tree` returns empty (or only empty directories), `Browser.Glob` returns empty, and `Browser.Stat` returns `ErrNotFound`
- **WHEN** `Watchdog.RunOnce` runs
- **THEN** `Watchdog` identifies the materials as missing and republishes them normally
