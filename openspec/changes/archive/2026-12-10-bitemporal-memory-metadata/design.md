# Design: Bi-Temporal Memory Metadata in OpenViking

## Data Model

`TemporalRecord` models a memory entry with half-open validity interval `[ValidFrom, ValidUntil)`:

- `URI string` (`json:"uri"`): unique identifier of the memory resource.
- `Title string` (`json:"title"`): human-readable title.
- `Summary string` (`json:"summary"`): concise memory summary.
- `ValidFrom time.Time` (`json:"valid_from"`): inclusive start of validity.
- `ValidUntil *time.Time` (`json:"valid_until,omitempty"`): exclusive end of validity (`nil` means open-ended / currently active).
- `SupersededBy string` (`json:"superseded_by,omitempty"`): URI of the newer record that replaced this one.

## Store Semantics

`TemporalStore` wraps a `map[string]TemporalRecord` guarded by `sync.RWMutex`:

- `NewTemporalStore() *TemporalStore`: allocates an initialized store.
- `Upsert(rec TemporalRecord)`: stores a defensive copy of `rec` (cloning `ValidUntil` if non-nil so callers cannot mutate internal state).
- `Supersede(oldURI, newURI string, at time.Time) error`:
  - Returns an error if `oldURI` is empty, `newURI` is empty, or `oldURI` does not exist in the store.
  - Copies `at` into a new `time.Time` pointer, sets `rec.ValidUntil = &ts` and `rec.SupersededBy = newURI`, and writes it back.
- `ActiveAt(at time.Time) []TemporalRecord`:
  - Acquires a read lock and collects all records where `!at.Before(rec.ValidFrom)` (`ValidFrom <= at`) and `(rec.ValidUntil == nil || at.Before(*rec.ValidUntil))` (`at < *ValidUntil`).
  - Clones `ValidUntil` on returned copies and sorts results by `URI` ascending for deterministic output.

## Concurrency

All exported methods acquire `mu.Lock()` (writers: `Upsert`, `Supersede`) or `mu.RLock()` (readers: `ActiveAt`), and clone pointer fields (`ValidUntil`) on both ingress and egress to prevent data races.
