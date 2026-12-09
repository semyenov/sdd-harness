# Design: cmdk-vector-search

## Architecture
1. **API Contract (`/api/v1/ui/search`)**:
   - Keep the existing Huma v2 query parameter (`q`) and optional `mode` (`all` default, `exact`, `semantic`).
   - Add a `match_type` (`exact` | `semantic`) and optional `score` / `uri` (`viking://...`) field to search result items.
   - Return a `degraded` boolean or `warnings` list when OpenViking times out or is unreachable, without failing the HTTP 200 response.

2. **Concurrent Fan-Out & Timeout**:
   - In the search handler (`internal/api/`), run the PostgreSQL substring query and the OpenViking `SearchContext` call in parallel using `errgroup` or `context.WithTimeout` (default 300ms budget for vector search).
   - Minimum query length for semantic search: 3 characters (short 1-2 character queries run exact search only to avoid noisy vector hits).

3. **Ranking, Deduplication & UI**:
   - Deduplicate results that map to the same canonical entity (e.g., a spec slug or task ID already present in exact matches).
   - Render semantic `viking://` hits in a dedicated "Semantic Context" group in the `Cmd+K` modal with a subtle badge and deep link to the corresponding spec/resource view.
   - Pure Go SSR + minimal vanilla JS in the existing `Cmd+K` component (no Node.js/TypeScript build step).

4. **Security & Privacy**:
   - Filter OpenViking results by the authenticated user's project/workspace scope.
   - Never log raw user search queries containing potential PII in audit logs; log only query length, latency, and result counts.
