# Design: Local Pure-Go BM25 Degraded Fallback for OpenViking

## Architecture

### In-Memory BM25 Index (`internal/openviking/bm25_fallback.go`)

- `BM25Document` stores `URI`, `Title`, `Abstract` (L0), `Overview` (L1), `Tags`, and `Level`.
- `BM25Index` uses `sync.RWMutex` and pure Go stdlib (`math`, `sort`, `strings`, `unicode`).
- Tokenization splits Unicode letters and digits into lowercased tokens of length >= 2 (supporting Latin and Cyrillic terms).
- Title terms are weighted 2x relative to abstract/overview/URI tokens.
- Scoring uses Okapi BM25 (`k1 = 1.2`, `b = 0.75`) with non-negative Lucene-style IDF:
  `IDF(t) = ln((N - df(t) + 0.5) / (df(t) + 0.5) + 1.0)`.
- `Search(query string, opts FindOptions) []SemanticHit` applies `TargetURIs` prefix filtering, `Tags` filtering, `Level` filtering, `ScoreThreshold`, and `Limit` (default 10, max 25). Results are sorted deterministically by `Score DESC, URI ASC` and marked with `Degraded: true`.

### Client Failover Integration (`internal/openviking/client.go`, `internal/openviking/search.go`, `internal/openviking/interfaces.go`)

- `SemanticHit` gains `Degraded bool` (`json:"degraded,omitempty"`).
- `Client` holds `fallback *BM25Index` initialized in `NewClientWithConfig`.
- `Client.SeedFallback(docs ...BM25Document)` and `Client.FallbackIndex()` allow callers to pre-populate or inspect the local index.
- Cache warming:
  - Successful `FindScoped` upserts returned hits into `c.fallback`.
  - Successful `PutResource` upserts the published resource title/summary/tags into `c.fallback`.
  - Successful `Rm` deletes the removed URI (or prefix when `recursive` is true) from `c.fallback`.
- Failover trigger in `FindScoped` (and `Find` via delegation):
  - URI validation runs first (`ErrInvalidURI` is never masked).
  - If `doSDKCall` fails with `ErrUnavailable` or `ErrPathBusy` (and not `context.Canceled`) and `c.fallback.Len() > 0`, `FindScoped` returns `c.fallback.Search(query, opts), nil` with `Degraded: true` on each hit.
  - If `c.fallback.Len() == 0`, the original error is returned unchanged.
