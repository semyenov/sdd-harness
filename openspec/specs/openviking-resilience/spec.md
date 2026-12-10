# Delta Specification: OpenViking Local BM25 Degraded Fallback

## ADDED Requirements

### Requirement: Pure-Go In-Memory BM25 Ranking Over L0/L1 Materials
`internal/openviking` SHALL provide a pure-Go, zero-CGO, thread-safe in-memory BM25 index (`BM25Index`) that indexes `L0`/`L1` resource metadata (`URI`, `Title`, `Abstract`, `Overview`, `Tags`, `Level`) and ranks matching documents by Okapi BM25 relevance with deterministic tie-breaking.

#### Scenario: BM25 ranks more relevant documents higher and respects filters
- GIVEN a `BM25Index` populated with multiple `L0`/`L1` documents across different `viking://resources/` subtrees and tags
- WHEN `Search` is invoked with a multi-term query and `FindOptions` (`TargetURIs`, `Tags`, `Limit`)
- THEN documents matching more rare query terms and title terms rank above less relevant documents, non-matching subtrees or tags are excluded, and every returned `SemanticHit` has `Degraded: true`.

### Requirement: Automatic Degraded Fallback on OpenViking Unavailability
`Client.Find` and `Client.FindScoped` SHALL automatically fall back to the client's local `BM25Index` when OpenViking fails with `ErrUnavailable` (including HTTP 5xx, network errors, or open circuit breaker) or `ErrPathBusy` (HTTP 409 during reindexing) and the local index is non-empty.

#### Scenario: Find returns degraded BM25 hits when OpenViking is down
- GIVEN an `openviking.Client` whose local BM25 index contains cached or seeded `L0`/`L1` documents and an OpenViking endpoint returning HTTP 503
- WHEN `Find` or `FindScoped` is called with a matching query
- THEN the call succeeds without error and returns ranked `SemanticHit` entries with `Degraded: true`.

#### Scenario: Find warms local cache on healthy search and fails over on subsequent outage
- GIVEN an `openviking.Client` that first completes a healthy `Find` against OpenViking
- WHEN OpenViking subsequently becomes unavailable (HTTP 503 or open circuit breaker) and `Find` is called again
- THEN the client serves the previously cached hits from the local BM25 index with `Degraded: true`.

#### Scenario: Empty fallback index and invalid URIs preserve strict errors
- GIVEN an `openviking.Client` with an empty local BM25 index
- WHEN `FindScoped` is called with an invalid `TargetURI` or when OpenViking is unavailable
- THEN invalid URIs return `ErrInvalidURI` and unavailable OpenViking returns `ErrUnavailable`.
