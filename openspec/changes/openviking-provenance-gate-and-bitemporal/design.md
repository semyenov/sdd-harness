# Design: OpenViking Provenance Gate and ADR Bi-Temporal Lifecycle

## 1. OpenViking Write Provenance Gate
- Alias `type WriteProvenance = ProvenanceMeta` in `internal/openviking/provenance_gate.go` so callers can use either name without breaking existing code.
- Add `EnforceProvenance bool` to `ClientConfig` (stored on `Client`) for optional strict enforcement on `PutResource` when provenance metadata is supplied or required.
- Add `Client.WriteResourceWithProvenance(ctx context.Context, uri, content string, meta WriteProvenance) error`:
  - Calls `ValidateWriteProvenance(uri, meta)` before any URI/network work.
  - If validation fails (e.g., `untrusted_external` targeting `viking://resources/` without `Endorsed=true` and non-empty `ProposalID`), returns `ErrUntrustedWriteBlocked` / `ErrInvalidProvenance` immediately with zero HTTP requests sent.
  - On success, attaches safe trust-tier metadata (`trust_tier`, `source`, `proposal_id`) and delegates to `PutResource`.

## 2. Bi-Temporal ADR Model and Storage
- Add `ValidFrom *time.Time`, `ValidUntil *time.Time`, and `SupersededBy string` to `contracts.ADR` and `contracts.ADRUpsertInput`.
- Add idempotent Goose migration `internal/store/migrations/20261210090000_adr_bitemporal.sql` adding `valid_from TIMESTAMPTZ`, `valid_until TIMESTAMPTZ`, and `superseded_by UUID REFERENCES adrs(id) ON DELETE SET NULL` to `adrs`, along with supporting indexes.
- Update `MemoryStore` (`adrs_memory.go`) and `PGStore` (`adrs_postgres.go`):
  - Persist and scan `valid_from`, `valid_until`, `superseded_by`.
  - Default `valid_from` to `NOW()` on initial insert if omitted.
  - Add `SupersedeADR(ctx context.Context, oldID, newID string, supersededAt time.Time) (*contracts.ADR, error)` to atomically mark an ADR as `superseded`, set `valid_until` and `superseded_by`, and reject self-superseding.
