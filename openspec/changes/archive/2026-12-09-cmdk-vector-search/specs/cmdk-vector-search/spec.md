# Spec: cmdk-vector-search

## ADDED Requirements

### Requirement: Hybrid Exact and Semantic Search in Cmd+K
The `/api/v1/ui/search` endpoint MUST combine exact PostgreSQL substring matches with semantic vector search results from OpenViking (`viking://`) for queries of at least 3 characters, while degrading gracefully if OpenViking is unavailable or exceeds its latency budget.

#### Scenario: Hybrid results returned for conceptual query
- **GIVEN** an authenticated user opens `Cmd+K` and enters a conceptual query of at least 3 characters (e.g., "secret scanning fail closed")
- **WHEN** the client requests `GET /api/v1/ui/search?q=secret+scanning+fail+closed`
- **THEN** the server queries PostgreSQL exact matches and OpenViking semantic search concurrently
- **AND** returns HTTP 200 containing both `exact` and `semantic` items deduplicated by canonical target.

#### Scenario: Graceful degradation on OpenViking timeout
- **GIVEN** OpenViking is unreachable or does not respond within the 300ms search budget
- **WHEN** the client requests `GET /api/v1/ui/search?q=authentication+flow`
- **THEN** the server returns HTTP 200 with exact PostgreSQL matches and marks the response as degraded without returning a 5xx error.
