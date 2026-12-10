# Proposal: Local Pure-Go BM25 Degraded Fallback for OpenViking

## Problem

When OpenViking is temporarily unavailable (network error, HTTP 5xx/429, open circuit breaker) or busy reindexing (HTTP 409 `path_busy`), semantic search calls (`Find`, `FindScoped`) fail completely and return an error. Agents and control-plane workflows lose access to even recently seen or locally cached `L0`/`L1` resource summaries.

## Proposed Solution

1. Implement a compact, thread-safe, pure-Go in-memory Okapi BM25 index (`internal/openviking/bm25_fallback.go`) with zero CGO or external dependencies over `L0`/`L1` materials (`URI`, `Title`, `Abstract`, `Overview`, `Tags`, `Level`).
2. Add a `Degraded bool` marker (`json:"degraded,omitempty"`) to `SemanticHit`.
3. Attach the local BM25 index to `openviking.Client`, automatically warming it on successful `FindScoped`, `PutResource`, and `Rm` operations, and exposing `SeedFallback` / `FallbackIndex` for explicit pre-seeding.
4. On `Find` / `FindScoped` errors caused by OpenViking unavailability (`ErrUnavailable`) or reindexing contention (`ErrPathBusy`), automatically fall back to the local BM25 index when it has cached documents, returning ranked `SemanticHit` results with `Degraded: true`.

## Non-Goals

- Persistent on-disk inverted index or CGO-based search engines.
- Replacing OpenViking vector search when OpenViking is healthy.
- Bypassing URI validation or masking `context.Canceled` errors.
