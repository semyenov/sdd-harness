# Proposal: Bi-Temporal Memory Metadata in OpenViking

## Problem

OpenViking memory records currently lack validity intervals and supersession links. When facts or architectural decisions change over time, older records are either overwritten (losing historical context for point-in-time queries) or remain active alongside newer records (polluting current context packs).

## Proposed Solution

1. Define `TemporalRecord` in `internal/openviking/bitemporal.go` with `URI`, `Title`, `Summary`, `ValidFrom time.Time`, `ValidUntil *time.Time`, and `SupersededBy string`.
2. Implement a thread-safe in-memory `TemporalStore` supporting:
   - `Upsert(rec TemporalRecord)` to insert or update a temporal memory record.
   - `Supersede(oldURI, newURI string, at time.Time) error` to close the validity window of `oldURI` (`ValidUntil = &at`) and record `SupersededBy = newURI`.
   - `ActiveAt(at time.Time) []TemporalRecord` to return only records active at point-in-time `at` (`ValidFrom <= at` and `ValidUntil == nil || at < *ValidUntil`), sorted deterministically by `URI`.
3. Add comprehensive unit tests in `internal/openviking/bitemporal_test.go` covering `Upsert`, `Supersede`, point-in-time (`--as-of`) queries, boundary semantics, and concurrent access under `-race`.

## Non-Goals

- Persistent PostgreSQL storage or wire-protocol changes to OpenViking HTTP API.
- Automatic conflict resolution or semantic merging of superseded summaries.
