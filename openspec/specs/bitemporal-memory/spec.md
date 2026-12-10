# Delta Specification: Bi-Temporal Memory Metadata in OpenViking

## ADDED Requirements

### Requirement: Bi-Temporal Memory Record and Thread-Safe Store
`internal/openviking` SHALL provide a `TemporalRecord` type (`URI`, `Title`, `Summary`, `ValidFrom`, `ValidUntil`, `SupersededBy`) and a thread-safe `TemporalStore` supporting `Upsert`, `Supersede`, and `ActiveAt`.

#### Scenario: Upsert and point-in-time ActiveAt filtering
- GIVEN a `TemporalStore` populated via `Upsert` with records having distinct `ValidFrom` timestamps and optional `ValidUntil` timestamps
- WHEN `ActiveAt(at)` is called for a specific point in time `at`
- THEN only records satisfying `ValidFrom <= at` and (`ValidUntil == nil` or `at < *ValidUntil`) are returned in deterministic order by `URI`.

#### Scenario: Supersede closes old record validity and links replacement
- GIVEN a `TemporalStore` containing an active record `oldURI` valid from `t0`
- WHEN `Supersede(oldURI, newURI, t1)` is called
- THEN the old record has `ValidUntil` set to `t1` and `SupersededBy` set to `newURI`, `ActiveAt(t)` includes `oldURI` for `t0 <= t < t1`, and `ActiveAt(t1)` excludes `oldURI`.

#### Scenario: Supersede rejects missing or invalid URIs
- GIVEN a `TemporalStore` without `missingURI`
- WHEN `Supersede("missingURI", "newURI", t1)` or `Supersede` with an empty `oldURI` or `newURI` is called
- THEN `Supersede` returns a non-nil error without mutating existing records.

#### Scenario: Concurrent reads and writes remain race-free
- GIVEN a shared `TemporalStore`
- WHEN multiple goroutines concurrently invoke `Upsert`, `Supersede`, and `ActiveAt`
- THEN all operations complete without data races or panics and returned records are isolated from subsequent store mutations.
