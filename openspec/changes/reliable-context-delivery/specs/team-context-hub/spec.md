## ADDED Requirements

### Requirement: Durable Source Publication Intent
The control-plane SHALL atomically commit each validated, redacted source version, associated spec revision and logical update event, and publication intent. Retries MUST NOT duplicate logical versions or events. The control-plane SHALL retry incomplete publication independently of source change detection and periodically reconcile the current authoritative version. Without a verified remote conditional-write protocol, it MUST NOT promise that an older asynchronous write cannot temporarily overwrite a newer one. It SHALL expose sanitized pending, unknown or degraded publication status without leaking content or credentials.

#### Scenario: Unchanged version recovers after publication failure
- **GIVEN** a Git or Confluence version is stored with pending publication after OpenViking fails
- **WHEN** the worker retries after recovery and the source version has not changed
- **THEN** the sanitized stored version is published and its intent is marked complete without creating a duplicate version or logical event

#### Scenario: Delayed old write follows newer publication
- **GIVEN** version A has an unknown remote outcome and version B is authoritative and has been published
- **WHEN** the delayed remote write of A lands after B and then old writes cease and reconciliation continues against an available service
- **THEN** the projection eventually converges to B, any unknown outcome is reported as degraded, and no strong remote fencing is claimed without verified conditional-write support

#### Scenario: Transaction fails before commit
- **GIVEN** an accepted source update changes a spec and has an associated update event and publication intent
- **WHEN** the database transaction fails before commit and the update is retried
- **THEN** no partial revision, event or intent is visible from the failed attempt and the retry commits exactly one of each logical effect

#### Scenario: Secret scanning remains fail-closed during retry
- **GIVEN** a source payload contains a detected secret or cannot be scanned
- **WHEN** synchronization or publication is attempted
- **THEN** the raw payload is not persisted or published and sanitized failure status contains no secret

### Requirement: Canonical URI Ownership
The control-plane SHALL persist exactly one owner for each canonical resource URI, identified by source and external-document identity. Conflicting claims MUST be rejected and reported without changing the owner or projection. Ownership transfer MUST be explicit and administrative, atomically select the new authoritative version and enqueue reconciliation; disappearance alone MUST NOT transfer ownership.

#### Scenario: Two sources claim one URI
- **GIVEN** source A owns a canonical URI and source B resolves a different document to that URI
- **WHEN** source B synchronizes or a projection rebuild runs
- **THEN** B's conflicting claim is rejected and reported without replacing A's ownership or projection

#### Scenario: Explicit ownership transfer
- **GIVEN** an administrator explicitly transfers a URI from A to B
- **WHEN** the transfer transaction commits
- **THEN** B becomes the owner with its selected authoritative version and reconciliation is durably queued without allowing A to reclaim the URI implicitly

### Requirement: Reliable Source Sync Scheduling
Periodic fanout and source sync requests SHALL report enqueue or synchronous execution failures rather than silently succeeding. Fanout SHALL attempt every enabled source, return failure on any unsuccessful scheduling, and permit retry without duplicate concurrent source jobs. Source registration with `sync_now` SHALL report scheduling failure while making clear the registration may already be saved.

#### Scenario: Partial fanout failure is retried safely
- **GIVEN** three enabled sources and an enqueue failure for the second source
- **WHEN** periodic fanout or an all-source sync request runs
- **THEN** all three are attempted, the operation reports failure rather than full success, and retry schedules the failed source without duplicate concurrent jobs for accepted sources

#### Scenario: Registration succeeds but immediate sync fails
- **GIVEN** a valid source registration with `sync_now` enabled
- **WHEN** saving succeeds but enqueue fails
- **THEN** the API returns a non-success response indicating the source may already be saved and a named sync can be retried safely

### Requirement: Versioned Idempotent Audit Batch Ingestion
The authenticated `audit.v1` batch protocol SHALL bind stable producer IDs to authorized principals and deduplicate by producer and event ID, checking a canonical payload hash. The control-plane SHALL atomically commit the whole batch and return a versioned acknowledgement matching producer, batch, and every event ID and payload hash only after commit. Reusing an ID with different payload MUST reject the entire batch. Audit records MUST NOT contain raw prompts, credentials, PII, or file bodies.

#### Scenario: Client retries after lost acknowledgement
- **GIVEN** an audit batch commits but its HTTP response is lost
- **WHEN** the same producer retries the same event IDs and payloads
- **THEN** the server returns a matching `audit.v1` acknowledgement and exactly one record exists per producer and event ID

#### Scenario: Conflicting audit payload
- **GIVEN** a producer has committed an event ID and a batch reuses it with different content
- **WHEN** the batch is submitted
- **THEN** the server returns a conflict and commits and acknowledges none of the batch

#### Scenario: Different producers use the same event ID
- **GIVEN** two authenticated and authorized producers independently use the same event ID with different payloads
- **WHEN** each submits its own valid batch
- **THEN** both records are stored under their respective producer identities without collision

#### Scenario: Batch storage fails
- **GIVEN** the database cannot commit an audit batch
- **WHEN** the batch endpoint is called
- **THEN** it returns a non-success response and no partial batch is acknowledged

### Requirement: Replay Retention Gap Signaling
All stream event producers and snapshot-represented state writers SHALL serialize event cursor assignment and commit visibility using a transaction-scoped ordering lock held through commit or rollback, or an equivalently verified safe watermark. BIGSERIAL allocation order alone MUST NOT be used as commit order. The SSE endpoint SHALL identify its stream epoch and validate a client's epoch and `Last-Event-ID` against the durable retention boundary before replay. A stale cursor or different epoch MUST produce a machine-readable HTTP `409` gap or reset response before streaming. Replay and live handoff SHALL prevent retention or notification races from silently omitting retained events; numerical sequence gaps alone MUST NOT be treated as evidence of lost events.

#### Scenario: Concurrent transactions commit in reverse allocation order
- **GIVEN** transaction A begins an event-producing update and pauses before commit while transaction B attempts another update
- **WHEN** B commits before A would otherwise become visible
- **THEN** the ordering mechanism prevents a client from advancing beyond an unseen committed event, and both committed updates are eventually replayed in safe cursor order

#### Scenario: Cursor precedes retained history
- **GIVEN** a saved cursor older than the stream retention boundary
- **WHEN** the client reconnects with that cursor and epoch
- **THEN** the server returns HTTP `409` with `replay_gap`, the current epoch and boundary instead of starting an incomplete stream

### Requirement: Consistent Recovery Snapshot and Retention Lease
The control-plane SHALL provide the authenticated versioned `recovery.v1` snapshot and paginated wire contract described in the design, containing complete authorized context and spec state, deletions, stream epoch and a cursor for the same commit-visible prefix. It SHALL retain events after that cursor under a bounded renewable lease through validated SSE replay handoff. Expired or invalid leases, resets and invalid pagination MUST fail explicitly without serving a mixed snapshot or incomplete replay.

#### Scenario: Mutation during snapshot recovery
- **GIVEN** a recovery snapshot is captured at cursor C and a source update commits after C while the client fetches its pages
- **WHEN** the client finishes the snapshot and starts replay under its valid lease
- **THEN** all pages represent the same prefix at C and the later update is replayed after C without loss

#### Scenario: Recovery lease expires
- **GIVEN** a recovery snapshot lease expires before the client starts replay
- **WHEN** the client requests another page, renewal or replay handoff
- **THEN** the server returns an explicit recovery-expired error rather than serving mixed state or incomplete replay

#### Scenario: Noncontiguous sequences remain valid
- **GIVEN** replay contains increasing event IDs with gaps caused by rolled-back transactions
- **WHEN** the client reconnects from a retained cursor
- **THEN** the server replays all retained matching events in order without reporting a gap solely due to the numeric jump
