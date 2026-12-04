## ADDED Requirements

### Requirement: Durable Redacted Audit Spool
The daemon SHALL persist each redacted audit event with stable producer and event IDs on a durable local state volume before reporting it successfully audited, and retain it until a complete matching `audit.v1` acknowledgement identifies the producer, batch, and every event ID and payload hash. It MUST retain the batch on generic success, incompatible, incomplete, malformed or mismatched acknowledgements, and retry unknown outcomes without silent loss. The spool SHALL be access-restricted and MUST NOT contain raw prompts, credentials, PII, or file bodies.

#### Scenario: Audit survives outage and restart
- **GIVEN** an audit event has been durably spooled and the control-plane is unavailable
- **WHEN** the daemon restarts and the control-plane becomes available
- **THEN** the daemon retries the same producer and event ID and removes the event only after a complete matching acknowledgement

#### Scenario: Unknown or incompatible audit acknowledgement
- **GIVEN** a batch was accepted but its acknowledgement was lost, or an older server returns generic HTTP success
- **WHEN** the daemon receives no matching `audit.v1` acknowledgement
- **THEN** it retains the entire batch and retries with the same IDs and payloads without silently downgrading

### Requirement: Audit Failure Hook Semantics
Before allowing an action requiring post-action audit, the harness MUST durably persist a uniquely correlated pending-action marker; if it cannot do so, it MUST deny the action. It SHALL atomically resolve the marker only after final audit evidence or explicit reconciliation is durable. At startup it MUST scan unresolved markers before accepting gated actions or admissions and fail closed for affected sessions, or all sessions if their scope cannot be determined. If a pre-action hook cannot durably enqueue required evidence, the harness MUST deny the pending action. If a post-action hook cannot enqueue evidence, the harness MUST report the audit failure without claiming to undo the completed action, block subsequent gated actions and successful admission, and require explicit recovery and reconciliation of the audit gap. If a gap marker cannot be persisted, restart MUST remain fail-closed until operator recovery.

#### Scenario: Pre-action spool failure
- **GIVEN** the spool is full or unwritable before a gated action
- **WHEN** its pre-action hook requires an audit event
- **THEN** the hook denies the pending action with an explicit sanitized audit error

#### Scenario: Post-action spool failure
- **GIVEN** an action has already completed and the spool is unwritable
- **WHEN** its post-action hook cannot record evidence
- **THEN** the harness reports that audit failed without asserting that the action was prevented, blocks later gated actions and successful admission, and requires explicit gap recovery

#### Scenario: Crash before post-action audit
- **GIVEN** the pre-action marker is durable and the action may have completed
- **WHEN** the daemon crashes before the post-action hook durably records evidence and restarts
- **THEN** the unresolved marker blocks the session's gated actions and admission until explicit operator reconciliation records the outcome or audit gap

#### Scenario: Marker storage unavailable at startup
- **GIVEN** marker storage cannot be read and affected sessions cannot be identified
- **WHEN** the daemon starts
- **THEN** it blocks all gated actions and admissions until the storage is restored and unresolved markers are reconciled

### Requirement: Durable SSE Processing Cursor
The daemon SHALL process SSE events in order and persist a control-plane-scoped stream epoch and cursor only after required context and drift effects, including pending work for unavailable sessions, are durable. Effects MUST be idempotent under replay. The daemon SHALL use the server's explicit retention-gap and stream-reset protocol, not assume numeric sequence continuity. Cursor persistence, parsing, ordering, incompatible protocol, and explicit replay-gap failures SHALL be surfaced and MUST NOT silently advance the cursor. Recovery SHALL use all pages of one authorized `recovery.v1` snapshot and its bounded lease, atomically install its complete state and snapshot-bound cursor, and hand off to replay while the lease remains valid. An expired or invalid lease, mixed snapshot or failed installation MUST leave the previous cursor unadvanced and require a fresh recovery attempt.

#### Scenario: Crash between effects and checkpoint
- **GIVEN** an event's effects are durable but its cursor checkpoint is not
- **WHEN** the daemon restarts and reconnects using the previous `Last-Event-ID` and stream epoch
- **THEN** the event is replayed safely without losing or duplicating logical effects and the cursor advances after successful processing

#### Scenario: Materialization or checkpoint failure
- **GIVEN** an event requires context refresh or drift marking
- **WHEN** a required effect or cursor write fails
- **THEN** the daemon reports the failure and does not advance past the event, which remains eligible for retry

#### Scenario: Explicit replay gap or reset
- **GIVEN** the server returns HTTP `409` with `replay_gap` or `stream_reset` for the saved cursor
- **WHEN** the daemon reconnects
- **THEN** it stops incremental processing, reports recovery required and resumes only after a full authoritative resynchronization and new snapshot-bound cursor

#### Scenario: Recovery expires during pagination
- **GIVEN** the daemon has fetched only some recovery snapshot pages
- **WHEN** the retention lease expires before replay handoff
- **THEN** the daemon discards the partial attempt, does not advance its old cursor, and requests a fresh snapshot

#### Scenario: Crash during snapshot installation
- **GIVEN** recovery has fetched every snapshot page but installation has not durably completed
- **WHEN** the daemon crashes and restarts
- **THEN** it does not expose a partial snapshot or advance the cursor and resumes only with a valid complete snapshot and lease or a fresh recovery

#### Scenario: Numeric sequence jump
- **GIVEN** valid increasing event IDs have a numeric gap but the server confirms the cursor is within retained history
- **WHEN** the daemon processes the replay
- **THEN** it processes the events in order without treating the numeric gap alone as lost history
