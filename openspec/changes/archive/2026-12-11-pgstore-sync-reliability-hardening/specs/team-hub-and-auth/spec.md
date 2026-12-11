# Delta Spec: team-hub-and-auth

## ADDED Requirements

### Requirement: Transactional L0/L1 Tier Persistence in `material_versions`
`PGStore.UpsertMaterial` (`writeMaterial`) and `PGStore.CommitSourceVersion` MUST persist deterministic or caller-provided `abstract_l0` and `overview_l1` tier values into `material_versions` inside the same database transaction `tx` that inserts the version row, MUST check and propagate any SQL error, and MUST NOT issue an out-of-transaction `s.pool.Exec` update on the uncommitted row.

#### Scenario: `UpsertMaterial` and `CommitSourceVersion` persist L0/L1 columns atomically inside `tx`
- **GIVEN** an isolated PostgreSQL 17 database and a `PGStore` configured with a `pgxpool`
- **WHEN** `UpsertMaterial` and `CommitSourceVersion` insert new material versions with markdown content
- **THEN** the committed `material_versions` rows contain non-empty `abstract_l0` and `overview_l1` values immediately after commit
- **AND** no out-of-transaction `s.pool.Exec` call is executed while `tx` is open

### Requirement: Restored Material Reactivation and `pending_delete` Intent Superseding
When `PGStore.CommitSourceVersion` ingests a material whose `blob_sha256` matches the previously stored version (`curSHA == sha`), it MUST reset `materials.exposure = 'active'` and update `materials.viking_uri` inside `tx` so files restored via `git revert` become active again. Supersede updates on `publication_intents` in `PGStore.CommitSourceVersion`, `PGStore.TransferURIOwnership`, `MemoryStore.CommitSourceVersion`, and `MemoryStore.TransferURIOwnership` MUST transition intents in statuses `('pending', 'degraded', 'pending_delete')` to `'superseded'`.

#### Scenario: Revoked material restored with identical SHA-256 reactivates and supersedes `pending_delete`
- **GIVEN** an active material was revoked via `RevokeMaterial`, leaving `materials.exposure = 'revoked'` and a `publication_intents` row with `status = 'pending_delete'`
- **WHEN** `CommitSourceVersion` is called for the same `(source_id, external_key, viking_uri)` with the exact same content SHA-256
- **THEN** `materials.exposure` returns to `'active'` and the material appears in `ListActiveMaterials`
- **AND** the prior `'pending_delete'` intent is marked `'superseded'` while only the new `'pending'` intent remains pending

### Requirement: Multirepo-Unique Spec URIs in Recovery Snapshots
`CreateRecoverySnapshot` in `PGStore` and `MemoryStore` SHALL select `repo_name` for every `specs` row and construct the snapshot item URI as `spec://<repo_name>/<slug>` whenever `strings.TrimSpace(repo_name) != ""`, falling back to `spec://<slug>` only when `repo_name` is empty, so multiple repositories sharing a capability slug never violate `UNIQUE (snapshot_id, kind, uri)` (`23505`).

#### Scenario: Recovery snapshot succeeds with duplicate spec slugs across repositories
- **GIVEN** PostgreSQL 17 contains specs `(repo-a, auth)` and `(repo-b, auth)` alongside a repo-less spec `("", legacy)`
- **WHEN** an active actor invokes `CreateRecoverySnapshot` with `scope = "all"`
- **THEN** snapshot creation succeeds without PostgreSQL error `23505`
- **AND** `GetRecoveryPage` returns distinct spec items with URIs `spec://repo-a/auth`, `spec://repo-b/auth`, and `spec://legacy`

### Requirement: Atomic Agent Session Upsert and Assignee ACL Subscription in `AcceptTaskHandoff`
When `PGStore.AcceptTaskHandoff` transfers a worktree lease to `h.ToActorID` with a non-empty sanitized `SessionID`, it MUST upsert the session into `agent_sessions` inside the same transaction `tx` prior to `UPDATE agent_leases` (returning `ErrConflict` if `SessionID` is already owned by a different actor) so foreign key `fk_agent_leases_session` (`23503`) is never violated. Regardless of whether a lease is transferred, `AcceptTaskHandoff` MUST atomically add `h.ToActorID` to `task_subscriptions` (`<to_actor_id>@human`, `source = 'auto'`) so the new assignee retains ACL access to restricted task messages and action pages.

#### Scenario: Accepting a handoff with a new session transfers the lease and grants task ACL
- **GIVEN** an open task handoff with `transfer_lease = true` from `dev-1` to `dev-2` on a task with restricted mail, and a brand-new `session_id` not yet present in `agent_sessions`
- **WHEN** `dev-2` invokes `AcceptTaskHandoff` with that new `session_id`
- **THEN** `agent_sessions` is upserted and `agent_leases` is transferred to `dev-2` without FK error `23503`
- **AND** `dev-2` is subscribed in `task_subscriptions` and can read restricted task messages for that task

#### Scenario: Accepting a handoff with a session owned by another actor fails with conflict
- **GIVEN** `agent_sessions` already contains `session_id = "sess-other"` owned by `dev-1`
- **WHEN** `dev-2` invokes `AcceptTaskHandoff` with `transfer_lease = true` and `session_id = "sess-other"`
- **THEN** `AcceptTaskHandoff` returns `ErrConflict` and rolls back the handoff acceptance and task reassignment

### Requirement: Actor Identity Enforcement in `PGStore.InsertAuditV1Batch`
`PGStore.InsertAuditV1Batch` MUST verify that every event item in the batch has `ev.ActorID == actorID` (matching the authenticated actor bound to `producerID`). If any event carries a different `ActorID`, `PGStore.InsertAuditV1Batch` MUST reject the entire batch with `ErrProducerForbidden` and roll back the transaction without persisting any event from that batch.

#### Scenario: Audit batch with spoofed `ev.ActorID` is rejected atomically
- **GIVEN** active producer `prod-1` bound to member actor `dev-1` in PostgreSQL 17
- **WHEN** `PGStore.InsertAuditV1Batch` is called for `(prod-1, dev-1)` with one valid event (`ActorID = "dev-1"`) and one spoofed event (`ActorID = "admin-1"`)
- **THEN** the call returns `ErrProducerForbidden`
- **AND** neither event is persisted in `audit_events`

### Requirement: Pool Self-Deadlock Avoidance in `PGStore` Transactions
`PGStore.CommitSourceVersion` (on `transition_key` deduplication), `PGStore.AcquireOrHeartbeatAgentLease` (on lease conflict/forbidden fallback), and `PGStore.ReleaseAgentLease` (on not-found/forbidden fallback) MUST close, commit, or roll back the open transaction `tx` before issuing follow-up queries against `s.pool` (or execute those reads through `tx`), so operations cannot self-deadlock on a saturated or single-connection pool (`MaxConns=1`).

#### Scenario: Conflict, release, and dedup paths complete without deadlock on `MaxConns=1`
- **GIVEN** a `PGStore` backed by a `pgxpool` configured with `MaxConns = 1`
- **WHEN** callers execute a deduplicated `CommitSourceVersion`, a conflicting `AcquireOrHeartbeatAgentLease`, and an unauthorized `ReleaseAgentLease` with a bounded context timeout
- **THEN** each call returns its expected result or domain error (`Deduplicated = true`, `ErrLeaseConflict`, `ErrLeaseForbidden`) without blocking or timing out

### Requirement: Concurrency-Safe Goose Migrations and Graceful `PGStore` Shutdown
`store.RunMigrations` MUST apply embedded SQL migrations without mutating unsynchronized package-global Goose state (using an instance-scoped `goose.NewProvider` with `WithAllowOutofOrder(true)` and `WithDisableGlobalRegistry(true)` or equivalent synchronization), remaining data-race-free when invoked concurrently across isolated schemas under `go test -race`. `cmd/ctx-serve` MUST register `defer pgStore.Close()` immediately after `store.NewPGStore(pool)` so the `LISTEN/NOTIFY` fan-out broker stops cleanly before `pool.Close()`.

#### Scenario: Concurrent `RunMigrations` runs race-free across isolated PostgreSQL schemas
- **GIVEN** two isolated PostgreSQL 17 schemas opened concurrently under `go test -race`
- **WHEN** both goroutines invoke `store.RunMigrations` in parallel
- **THEN** both migration runs succeed without errors and the Go race detector reports zero data races
