# Tasks: cmdk-vector-search

- [x] Extend `/api/v1/ui/search` Huma v2 response schema with `match_type`, optional `score`, `uri`, and `degraded` flag.
- [x] Implement concurrent fan-out to OpenViking semantic search with a 300ms timeout and minimum 3-char query threshold.
- [x] Deduplicate semantic hits against exact PostgreSQL matches and enforce project scope filtering.
- [x] Update the `Cmd+K` frontend template/script to display the "Semantic Context" section and handle degraded mode cleanly.
- [x] Add unit and integration tests covering hybrid results, deduplication, timeout fallback, and short-query bypass.
- [x] Run `make check` and `ctx agent arch check --dir .`.
