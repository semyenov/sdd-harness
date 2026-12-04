# Proposal: Reliable Context Delivery

Status: approved. Implementation authorized across all four slices (publication recovery, durable audit.v1, durable SSE/recovery.v1, scheduling reliability).

## Why

A source can be stored before its OpenViking publication succeeds, audit uploads can be discarded after failures, and the harness can checkpoint an SSE event before applying it. Periodic fanout and source registration also ignore enqueue errors. These windows can silently lose shared context, audit evidence, or drift notifications.

## What Changes

- Atomically record source versions, spec revisions, events and publication intents; assign explicit per-URI ownership and reconcile remote projections after uncertain publication outcomes.
- Persist redacted harness audit events locally until the control-plane durably accepts them, with stable IDs for deduplication.
- Checkpoint the harness SSE cursor only after required event effects are durable, and recover safely after restart or an unknown outcome.
- Surface and retry source scheduling failures, including partial fanout, without duplicating successful work.
- Add fault-injection and restart tests for every scenario, including PostgreSQL-backed integration coverage.

## Capabilities

### Modified Capabilities
- `team-context-hub`: source publication, scheduling, and audit ingestion reliability.
- `remote-sdd-harness`: durable audit delivery and event cursor processing.

## Non-Goals

No UI monolith, personal mail or chat feeds, extra trackers, new source types, changes to approval governance, or modifications to upstream OpenViking. This change does not promise exactly-once external delivery or recovery from permanent loss of the local state volume.
