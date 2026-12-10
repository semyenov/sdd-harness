## MODIFIED Requirements

### Requirement: Modular Unified Inbox Service

Unified inbox aggregation SHALL live in `internal/service` behind a narrow `InboxStore` interface, and `internal/api` MUST delegate inbox assembly to `internal/service` without changing HTTP response semantics.

#### Scenario: Inactive or nil actor returns empty inbox without error
- **GIVEN** a nil or inactive `store.Actor`
- **WHEN** `InboxService.BuildUnifiedInbox` is called
- **THEN** it returns an empty slice and nil error without querying tasks or proposals.

#### Scenario: Gate priority filter restricts unified inbox items
- **GIVEN** inbox items across gate levels L0, L1, L2, and L3
- **WHEN** `InboxService.BuildUnifiedInbox` is called with `gateFilter="L2"`
- **THEN** only items with gate priority rank >= L2 are returned, preserving deterministic ordering and limit clamping (`1..200`).
