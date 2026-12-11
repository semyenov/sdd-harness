# Capability: action-pages

## ADDED Requirements

### Requirement: Atomic ActionPage Creation and Participant Subscription Parity
`PGStore.CreateActionPage` SHALL execute parent message lookup and audience inheritance, idempotency and open-page deduplication checks, `InsertActionPage`, and participant `task_subscriptions` upserts (`created_by` and `recipient_actor_id` when `task_id` is set) inside a single `pgx.Tx` using `s.q.WithTx(tx)` without introducing manual DML. If `InsertActionPage` encounters a PostgreSQL unique violation (`23505`), `PGStore.CreateActionPage` MUST roll back the aborted transaction before running fallback idempotency/dedup lookups on the pool. `MemoryStore.CreateActionPage` SHALL auto-subscribe human participants (`created_by` and `recipient_actor_id`) via `ensureHumanTaskSubscriptionLocked` whenever `TaskID` is non-empty, matching `PGStore`.

#### Scenario: CreateActionPage commits page and participant subscriptions atomically and handles concurrent dedup
- **GIVEN** a task `T1` created by `dev-1` and an active recipient `dev-2` in both `PGStore` and `MemoryStore`
- **WHEN** `CreateActionPage` creates a page on `T1` addressed to `dev-2` with an idempotency key, followed by a replay with the same idempotency key and identical content, and a conflicting creation with a nonexistent recipient actor
- **THEN** the committed page and `task_subscriptions` rows for `dev-1@human` and `dev-2@human` are persisted atomically on both backends, `dev-2` gains restricted task visibility via `task_subscriptions`, idempotent replay returns the existing page with `isNew = false`, and a failed insert rolls back without leaving orphan subscriptions

### Requirement: Bidirectional Parent Message and ActionPage Link Resolution Parity
`MemoryStore` and `PGStore` SHALL preserve parity when linking and resolving `action_pages.parent_message_id` and `TaskMessage.ActionPageID`:
- `MemoryStore.SetTaskMessageActionPage` SHALL set `actionPages[actionPageID].ParentMessageID = messageID` (and `MemoryStore.PostTaskMessage` with a non-empty `ActionPageID` SHALL set `actionPages[ActionPageID].ParentMessageID = msg.ID`).
- `MemoryStore.GetTaskMessage` and `MemoryStore.ListTaskMessages` SHALL resolve `ActionPageID` from `m.actionPages` matching `ap.ParentMessageID == msg.ID` (ordered by `CreatedAt DESC, ID ASC`), even when the link was established via `CreateActionPage` with `ParentMessageID`.
- `PGStore.PostTaskMessage` SHALL populate `existing.ActionPageID` via `loadMessageActionPageID` (using the active transaction queryer) on every idempotent replay path so replayed messages match `GetTaskMessage`.

#### Scenario: SetTaskMessageActionPage and idempotent PostTaskMessage resolve ActionPageID across backends
- **GIVEN** a task `T1` with a task message `M1` posted with `idempotency_key = "idem-msg-1"` and an action page `P1` linked to `M1` via `CreateActionPage(ParentMessageID: M1.ID)` or `SetTaskMessageActionPage(M1.ID, P1.ID)`
- **WHEN** `GetTaskMessage(M1.ID)`, `ListTaskMessages(TaskID: T1.ID)`, `GetActionPage(P1.ID)`, and an idempotent replay of `PostTaskMessage` with `idempotency_key = "idem-msg-1"` are executed on `MemoryStore` and `PGStore`
- **THEN** `GetActionPage(P1.ID).ParentMessageID` equals `M1.ID` and `GetTaskMessage`, `ListTaskMessages`, and the idempotent replay of `PostTaskMessage` all return `ActionPageID == P1.ID`
