# Delta: c4-architecture-and-multirepo (harden-mcp-and-store-adr-isolation)

## ADDED Requirements

### Requirement: PGStore ADR UUID Validation and Cross-Project Link Enforcement

`PGStore` (`internal/store/adrs_postgres.go`) MUST match `MemoryStore` (`internal/store/adrs_memory.go`) for ADR UUID validation, existence checks, and cross-project link isolation:
- When `PGStore.CreateADRLink` is called, it MUST validate that both `fromID` and `toID` are valid UUIDs (returning `store.ErrNotFound` if either is malformed), verify that both source and target ADR records exist in `adrs` (returning `store.ErrNotFound` if either is missing or triggers FK violation `23503`), and verify that `from.ProjectID == to.ProjectID`, rejecting cross-project links with `"cannot link ADRs across different projects"` without inserting into `adr_links`.
- When `PGStore.GetADR`, `PGStore.ApproveADR`, or `PGStore.SupersedeADR` is called with a malformed UUID, it MUST return `store.ErrNotFound` instead of leaking a raw `pgconn.PgError` (`22P02`), while `SupersedeADR` MUST continue rejecting self-superseding (`oldID == newID`) with an error before UUID lookup.

#### Scenario: PGStore.CreateADRLink rejects cross-project links matching MemoryStore
- **GIVEN** ADR `adrA` in `project-a` and ADR `adrB` in `project-b` stored in both `PGStore` (PostgreSQL 17) and `MemoryStore`
- **WHEN** `CreateADRLink(ctx, adrA.ID, adrB.ID, contracts.ADRLinkRelatesTo)` is called on both stores
- **THEN** both stores reject the link with an error matching `"cannot link ADRs across different projects"` and persist no row in `adr_links`

#### Scenario: PGStore.CreateADRLink returns ErrNotFound for missing ADR or malformed UUID
- **GIVEN** an existing ADR `adrA` in `project-a` stored in `PGStore`
- **WHEN** `CreateADRLink` is called with a nonexistent target UUID or with a malformed UUID such as `"not-a-uuid"`
- **THEN** `CreateADRLink` returns an error matching `errors.Is(err, store.ErrNotFound)` and does not leak a raw `pgconn.PgError`

#### Scenario: PGStore.GetADR, ApproveADR, and SupersedeADR return ErrNotFound for malformed UUIDs
- **GIVEN** an initialized `PGStore` (PostgreSQL 17)
- **WHEN** `GetADR(ctx, "bad-uuid")`, `ApproveADR(ctx, "bad-uuid")`, `SupersedeADR(ctx, "bad-uuid", validUUID, ts)`, and `SupersedeADR(ctx, validUUID, "bad-uuid", ts)` are called
- **THEN** every call returns `errors.Is(err, store.ErrNotFound)` without leaking a raw PostgreSQL `22P02` error

### Requirement: PGStore ListADRs ILIKE Wildcard Escaping and TicketKey Search Parity

When `filter.Query` is non-empty, `PGStore.ListADRs` (`internal/store/adrs_postgres.go`) MUST escape SQL LIKE metacharacters (`\`, `%`, `_`) via `escapeLikePattern` with `ESCAPE '\'` on every `ILIKE` predicate and MUST search `COALESCE(ticket_key, '')` alongside `title`, `body_md`, and `source_path` so its search behavior matches `MemoryStore.ListADRs`.

#### Scenario: PGStore.ListADRs treats % and _ in query as literal characters
- **GIVEN** two ADRs in `project-a`: one titled `"100% coverage for a_b"` and another titled `"1000 coverage for axb"`
- **WHEN** `PGStore.ListADRs` is called with `Query: "100%"` and separately with `Query: "a_b"`
- **THEN** each query returns only the ADR containing the literal `"100%"` or `"a_b"` substring and excludes `"1000 coverage for axb"`

#### Scenario: PGStore.ListADRs matches ADRs by ticket_key with MemoryStore parity
- **GIVEN** an ADR in `project-a` with `TicketKey: "SDD-777"` whose title, body, and source path do not contain `"SDD-777"`, stored in both `PGStore` and `MemoryStore`
- **WHEN** `ListADRs` is called with `ProjectID: "project-a"` and `Query: "sdd-777"` on both stores
- **THEN** both `PGStore` and `MemoryStore` return the ADR matching `ticket_key`
