# Capability: context-pack

## ADDED Requirements

### Requirement: Query-gated team decision injection in Context Pack
`contextpack.Assemble` SHALL NOT unconditionally inject up to 3 arbitrary active `team_decision` materials before hybrid search when a non-empty search `query` is present. When `query != ""`, `ZoneTeam` decisions SHALL enter the pack only when matched by pinned URIs, relations, or hybrid search (Postgres FTS / OpenViking semantic). When `query == ""` and `IncludeTeamDecisions` is enabled, `contextpack.Assemble` SHALL retain fallback injection of up to 3 active `team_decision` materials.

#### Scenario: Non-empty query excludes unrelated team decisions
- **GIVEN** active `ZoneTeam` decisions unrelated to `"postgres migrations"` and an active `ZoneConfirmed` spec matching `"postgres migrations"`
- **WHEN** `contextpack.Assemble` is called with `Query: "postgres migrations"` and `IncludeTeamDecisions: true`
- **THEN** the unrelated `ZoneTeam` decisions are NOT injected with `Reason: "team_decision"`
- **AND** the matching `ZoneConfirmed` spec is returned in `Response.Materials`

#### Scenario: Empty query retains fallback team decisions
- **GIVEN** active `ZoneTeam` decisions and no search query (`Query: ""` and no `SpecSlug`)
- **WHEN** `contextpack.Assemble` is called with `IncludeTeamDecisions: true`
- **THEN** up to 3 active `ZoneTeam` decisions are included with `Reason: "team_decision"`
