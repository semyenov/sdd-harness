# Proposal: MAST Typed Handoff Protocol & Evidence Refs

## Problem

Multi-agent handoffs without structured evidence or hop/cycle bounds are vulnerable to MAST (Multi-Agent System Failure Taxonomy) cascades:

1. **Unsubstantiated handoffs**: an agent hands off work claiming completion or review readiness without attaching verifiable artifacts (commits, test runs, file diffs, or spec SHA-256 digests).
2. **Ping-pong loops and cascade amplification**: agents repeatedly hand off the same task back and forth (`A -> B -> A`) or across an unbounded chain of hops, burning tokens and stalling delivery.

## Solution

Introduce a typed handoff contract in `internal/contracts/handoff_evidence.go`:

- `EvidenceRef` with bounded `Kind` (`commit`, `test_run`, `file_diff`, `spec_sha`), `Ref`, `SHA256`, and `Summary`.
- `TypedHandoffPayload` carrying `FromAddress`, `ToAddress`, `TaskID`, `Summary`, `Evidence`, `HopCount`, and `Chain`.
- `ValidateTypedHandoff(p TypedHandoffPayload, maxHops int) error` enforcing:
  - required addressing and task metadata,
  - at least one valid `EvidenceRef`,
  - cycle detection against `Chain` (and self-handoffs),
  - hop-limit enforcement with a default cap of `4` hops when `maxHops <= 0`.

## Scope

- `openspec/changes/mast-typed-handoff-evidence/`
- `internal/contracts/handoff_evidence.go`
- `internal/contracts/handoff_evidence_test.go`

## Out of Scope

- Persistence schema changes or HTTP endpoint wiring (handled by subsequent integration changes).
