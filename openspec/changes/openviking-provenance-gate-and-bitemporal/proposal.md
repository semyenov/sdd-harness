# Proposal: OpenViking Provenance Gate and ADR Bi-Temporal Lifecycle

## Context
- `internal/openviking/provenance_gate.go` already defines `ValidateWriteProvenance` and `TagTrustTier`, but `openviking.Client` does not yet expose a provenance-gated write method that enforces the no-write-up policy fail-closed before issuing HTTP requests to OpenViking.
- `contracts.ADR` and `adrs` storage track `created_at` and `updated_at` (transaction time), but lack bi-temporal validity fields (`valid_from`, `valid_until`, `superseded_by`) and a `SupersedeADR` operation to record when an architectural decision became effective or was superseded by a newer ADR.

## Goal
1. Wire `ValidateWriteProvenance` into `openviking.Client` via `WriteResourceWithProvenance(ctx, uri, content, meta WriteProvenance)` (plus optional client-level provenance enforcement), blocking `untrusted_external` writes without `Endorsed=true` and `ProposalID` fail-closed before any HTTP call.
2. Extend `contracts.ADR`, PostgreSQL schema (`20261210090000_adr_bitemporal.sql`), `MemoryStore`, and `PGStore` with `valid_from`, `valid_until`, `superseded_by`, and `SupersedeADR`.
3. Cover both capabilities with automated unit tests (`go test -race`).
