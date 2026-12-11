# Capability: openviking-and-context-pack

## ADDED Requirements

### Requirement: Progressive monotonic tier degradation in four-layer ContextPack budgets
When an item's `BodyText` exceeds the remaining quota of its layer in `ApplyLayeredBudget` / `fillLayer` (`internal/contextpack/layered_budget.go`), the system SHALL attempt monotonic progressive degradation before skipping:
- If `BodyText` is non-empty and `len(BodyText) <= remaining`, keep the item unchanged.
- Otherwise, if the item's `Tier` is NOT `"l0"` (case-insensitive) and `Overview` is non-empty with `len(Overview) <= remaining`, replace `BodyText` with `Overview`, set `Tier = "l1"`, and set `Truncated = false`.
- Otherwise, if `Abstract` is non-empty and `len(Abstract) <= remaining`, replace `BodyText` with `Abstract`, set `Tier = "l0"`, and set `Truncated = false`.
- Otherwise, if `remaining >= 128`, truncate the most compact eligible representation via UTF-8 safe `truncateUTF8` (`Abstract` with `Tier = "l0"`, else `Overview` with `Tier = "l1"` only when initial `Tier` is not `"l0"`, else `BodyText` keeping `Tier` or defaulting empty `Tier` to `"l2"`) and set `Truncated = true`.
- Otherwise (`remaining < 128` or no non-empty text), omit the item.

`fillLayer` MUST NEVER upgrade an `"l0"` item to `"l1"`. After `ApplyLayeredBudget`, `Assemble` (`internal/contextpack/pack.go`) MUST recompute `Response.TotalBytes` and `Response.TierCounts` from the post-degradation materials.

#### Scenario: Oversized L2 material degrades cleanly to L1 Overview within layer quota
- **GIVEN** an L2 material whose `BodyText` exceeds the remaining layer budget while its `Overview` fits within the remaining budget
- **WHEN** `ApplyLayeredBudget` packs the layer
- **THEN** the item is included with `BodyText == Overview`, `Tier == "l1"`, `Truncated == false`, and layer usage equals `len(Overview)`

#### Scenario: Material exceeding L1 Overview degrades to L0 Abstract or UTF-8 truncated body when remaining is at least 128 bytes
- **GIVEN** an L2 material whose `BodyText` and `Overview` both exceed the remaining layer budget
- **WHEN** `ApplyLayeredBudget` runs with a fitting `Abstract`, and then with multi-byte UTF-8 text exceeding a remaining budget `>= 128` bytes
- **THEN** the first item degrades cleanly to `Tier == "l0"` with `BodyText == Abstract` and `Truncated == false`
- **AND** the second item is truncated to valid UTF-8 (`utf8.ValidString == true`) within the remaining byte limit with `Truncated == true`

#### Scenario: L0 material never upgrades to L1 Overview during layered budget degradation
- **GIVEN** an item with `Tier == "l0"` whose `Overview` is shorter than `Abstract` or whose `Abstract` is empty while `BodyText` exceeds the remaining budget `>= 128` bytes
- **WHEN** `ApplyLayeredBudget` fits the item into the layer
- **THEN** the item retains `Tier == "l0"` (using `Abstract` or UTF-8 truncated `BodyText`) and NEVER upgrades to `Tier == "l1"`

#### Scenario: Oversized material is skipped when remaining layer budget is below 128 bytes
- **GIVEN** a material whose `BodyText`, `Overview`, and `Abstract` all exceed the remaining layer budget, and remaining budget is less than 128 bytes
- **WHEN** `ApplyLayeredBudget` packs the layer
- **THEN** the item is omitted and layer usage remains unchanged

### Requirement: Hybrid retrieval reason and per-channel canonical URI RRF deduplication
When `Assemble` (`internal/contextpack/pack.go`) emits ranked retrieval materials, it MUST set `MaterialItem.Reason` to `"hybrid"` whenever a candidate matched both Postgres FTS and OpenViking semantic retrieval (`hasFTS && hasSem`), `"semantic"` when matched only semantically, and `"fts"` when matched only by FTS.

In both `Assemble` (`internal/contextpack/pack.go`) and `HybridSearch` (`internal/contextpack/search.go`), FTS hits and semantic hits (including `.abstract.md` and `.overview.md` directory sidecars resolved via `byDir`) MUST be deduplicated per canonical `VikingURI` per retrieval channel before RRF accumulation (`1/(60+rank+1)`), so each canonical `VikingURI` receives at most one FTS contribution and at most one semantic contribution from its earliest rank in that channel.

#### Scenario: Assemble assigns hybrid reason when a material hits both FTS and semantic channels
- **GIVEN** a material indexed in PostgreSQL that matches both FTS for the query and a semantic hit from OpenViking
- **WHEN** `contextpack.Assemble` runs for that query
- **THEN** the returned `MaterialItem` has `Reason == "hybrid"`

#### Scenario: Duplicate semantic direct and sidecar hits do not double-boost RRF score
- **GIVEN** OpenViking semantic results returning both a document's direct `VikingURI` and a `.abstract.md` or `.overview.md` sidecar resolving to that same document
- **WHEN** `contextpack.Assemble` and `contextpack.HybridSearch` compute RRF scores
- **THEN** the canonical document receives only a single semantic RRF increment from its earliest rank rather than summing duplicate channel hits

### Requirement: Hardened ProjectScopedTargetURIs validation and unified post-retrieval filtering
`ProjectScopedTargetURIs` (`internal/contextpack/layered_budget.go`) MUST sanitize `projectID` by rejecting multi-segment values containing `/` and values containing ASCII control characters (`< 0x20` or `0x7f`) or invalid URIs, falling back to `openviking.ProjectPrefixURI("default")`. For every requested target URI, `ProjectScopedTargetURIs` MUST reject empty strings, ASCII control characters (without trimming tabs or newlines), `//`-suffixed URIs, any URI failing `openviking.ValidateResourceURI` (including `..`, `.`, `%2e%2e`, backslashes, and non-resource roots), and any URI outside the active project prefix; if no requested URI passes validation, it MUST return `[]string{prefix}`.

Both `Assemble` (`internal/contextpack/pack.go`) and `HybridSearch` (`internal/contextpack/search.go`) MUST pass that exact validated/fallback target URI slice to BOTH `ScopedSearcher.FindScoped` AND post-retrieval `matchesTargetURIs` filtering.

#### Scenario: ProjectScopedTargetURIs rejects traversal, control characters, malformed URIs, and multi-segment projectIDs
- **GIVEN** `projectID = "payments"` with requested URIs mixing traversal (`../`, `%2e%2e`), backslashes, double slashes, ASCII control characters (`\x07`, `\t`, `\x7f`), out-of-scope URIs, and one valid project URI, plus malformed `projectID` values (`"../evil"`, `"payments/other"`, `"pay\tments"`)
- **WHEN** `ProjectScopedTargetURIs` evaluates each input
- **THEN** only the validated in-project URI survives in the mixed list, an all-invalid list falls back to `["viking://resources/projects/payments/"]`, and invalid `projectID` values fall back to `["viking://resources/projects/default/"]`

#### Scenario: Assemble and HybridSearch apply unified fallback target URIs to both FindScoped and post-retrieval filtering
- **GIVEN** materials in `proj-safe` and `proj-other`, and a request for `ProjectID: "proj-safe"` whose only requested target URI is a traversal URI `viking://resources/projects/proj-safe/../proj-other/repos/org/api/docs/secret.md`
- **WHEN** `contextpack.Assemble` and `contextpack.HybridSearch` execute
- **THEN** `ScopedSearcher.FindScoped` receives `["viking://resources/projects/proj-safe/"]`
- **AND** post-retrieval `matchesTargetURIs` uses the same fallback prefix so the valid `proj-safe` material is returned while `proj-other` is excluded

### Requirement: ADR relevance selection parity and strict byte budget accounting
`Assemble` (`internal/contextpack/pack.go`) MUST preserve `selectRelevantADRs` prioritization (`TicketKey` -> `C4Ref`/`C4Refs` + spec/repo structured and bare fallback -> query-filtered project/repo -> unscoped project/repo fallback), including resolving missing `TicketKey` and `ProjectID` via `repo.GetTask` when `TaskID` is provided.

`Assemble` MUST account for every returned ADR's byte size (`len(adr.Title) + len(adr.BodyMD)`) against `remaining = maxBytes - Response.TotalBytes` and add those bytes to `Response.TotalBytes`:
- If `len(adr.Title) + len(adr.BodyMD) <= remaining`, include the ADR in full.
- Else if `len(adr.Title) <= remaining` and `remaining - len(adr.Title) >= 128`, truncate `adr.BodyMD` via UTF-8 safe `truncateUTF8(adr.BodyMD, remaining - len(adr.Title))` and include it.
- Otherwise, omit the ADR so `Response.TotalBytes <= maxBytes` always holds and `Response.TotalBytes` equals the exact sum of `ArchitectureOverview`, `Materials`, and `ADRs`.

#### Scenario: Assemble preserves TicketKey, C4Ref, and GetTask fallback ADR matching under project isolation
- **GIVEN** a task with `TicketKey` and `ProjectKey`, accepted ADRs matched by `TicketKey`, structured `C4Ref`, and bare legacy spec slug in the same project, plus a cross-project ADR with the same `TicketKey` and `C4Ref`
- **WHEN** `contextpack.Assemble` runs with `TaskID`, `ProjectID`, `RepoName`, `SpecSlug`, and `C4Ref`
- **THEN** all three same-project ADRs are returned in `Response.ADRs` and the cross-project ADR is excluded

#### Scenario: Assemble accounts for ADR bytes and truncates or omits oversized ADR bodies within maxBytes
- **GIVEN** a project repository with materials and multiple ADRs whose combined multi-byte UTF-8 `BodyMD` exceeds `MaxBytes`
- **WHEN** `contextpack.Assemble` runs with a medium `MaxBytes` and then with a tight `MaxBytes` leaving less than `len(Title) + 128` bytes
- **THEN** `Response.TotalBytes <= MaxBytes` always holds and equals `len(ArchitectureOverview) + sum(len(m.BodyText)) + sum(len(a.Title) + len(a.BodyMD))`
- **AND** truncated ADR bodies are valid UTF-8, while ADRs that cannot fit `len(Title) + 128` bytes are omitted

### Requirement: Strict project-isolated C4 L1 ArchitectureOverview reservation in L0
When `projectID` is non-empty, `buildC4L1ArchitectureOverview` / `repoMatchesProject` (`internal/contextpack/pack_arch_l1.go`) MUST include a repository only if `rec.ProjectID` equals `projectID` (case-insensitively) when `rec.ProjectID` is non-empty, or if `rec.ProjectID` is empty and `rec.RepoID` starts with `<projectID>/` (case-insensitively). `repoMatchesProject` MUST NOT bypass `ProjectID` isolation solely because `repoName` matches `rec.RepoID`. When a matching project-scoped repository exists, `Assemble` MUST reserve its C4 L1 `ArchitectureOverview` within the L0 budget quota.

#### Scenario: Project-scoped repository reserves C4 L1 ArchitectureOverview in L0
- **GIVEN** a repository `org/payments` registered with `ProjectID: "proj-pay"` along with an ADR and materials in `proj-pay`
- **WHEN** `contextpack.Assemble` runs with `ProjectID: "proj-pay"`, `RepoName: "org/payments"`, `Phase: "implement"`, and `PathScopes`
- **THEN** `Response.ArchitectureOverview` is reserved in L0 and contains `org/payments`

#### Scenario: Cross-project repository is excluded from C4 L1 ArchitectureOverview even when RepoName matches
- **GIVEN** a repository `org/payments` whose stored `ProjectID` is `"org"` (derived or explicit) rather than `"proj-pay"`
- **WHEN** `contextpack.Assemble` runs with `ProjectID: "proj-pay"` and `RepoName: "org/payments"`
- **THEN** `Response.ArchitectureOverview` does NOT include `org/payments`
