package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

const taskHandoffSelectColumns = `
	SELECT id::text, task_id::text, from_actor_id, from_executor_kind, from_agent_kind, from_session_id,
	       to_actor_id, capability, worktree_key, transfer_lease, status, summary, context_refs,
	       resolution_note, COALESCE(accepted_by, ''), accepted_at, COALESCE(resolved_by, ''), resolved_at,
	       COALESCE(message_id::text, ''), idempotency_key, created_at, updated_at
	FROM task_handoffs`

func scanTaskHandoff(row actionPageScanner) (TaskHandoff, error) {
	var h TaskHandoff
	var refsRaw []byte
	err := row.Scan(
		&h.ID, &h.TaskID, &h.FromActorID, &h.FromExecutorKind, &h.FromAgentKind, &h.FromSessionID,
		&h.ToActorID, &h.Capability, &h.WorktreeKey, &h.TransferLease, &h.Status, &h.Summary, &refsRaw,
		&h.ResolutionNote, &h.AcceptedBy, &h.AcceptedAt, &h.ResolvedBy, &h.ResolvedAt,
		&h.MessageID, &h.IdempotencyKey, &h.CreatedAt, &h.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TaskHandoff{}, ErrNotFound
		}
		return TaskHandoff{}, err
	}
	if len(refsRaw) > 0 {
		var refs []string
		if jsonErr := json.Unmarshal(refsRaw, &refs); jsonErr == nil && len(refs) > 0 {
			h.ContextRefs = refs
		}
	}
	return h, nil
}

func (s *PGStore) CreateTaskHandoff(ctx context.Context, h TaskHandoff) (TaskHandoff, bool, error) {
	if err := h.Normalize(); err != nil {
		return TaskHandoff{}, false, err
	}
	if h.ID == "" {
		h.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if h.CreatedAt.IsZero() {
		h.CreatedAt = now
	}
	if h.UpdatedAt.IsZero() {
		h.UpdatedAt = h.CreatedAt
	}
	refsBytes, err := json.Marshal(h.ContextRefs)
	if err != nil || len(h.ContextRefs) == 0 {
		refsBytes = []byte("[]")
	}

	if h.IdempotencyKey != "" {
		existing, err := s.getTaskHandoffByIdempotency(ctx, h.TaskID, h.FromActorID, h.IdempotencyKey)
		if err == nil {
			if !handoffIdempotencyMatches(existing, h) {
				return TaskHandoff{}, false, ErrConflict
			}
			return existing, false, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return TaskHandoff{}, false, err
		}
	}

	var msgID any
	if h.MessageID != "" {
		msgID = h.MessageID
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO task_handoffs (
			id, task_id, from_actor_id, from_executor_kind, from_agent_kind, from_session_id,
			to_actor_id, capability, worktree_key, transfer_lease, status, summary, context_refs,
			resolution_note, message_id, idempotency_key, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
		h.ID, h.TaskID, h.FromActorID, h.FromExecutorKind, h.FromAgentKind, h.FromSessionID,
		h.ToActorID, h.Capability, h.WorktreeKey, h.TransferLease, h.Status, h.Summary, refsBytes,
		h.ResolutionNote, msgID, h.IdempotencyKey, h.CreatedAt, h.UpdatedAt,
	)
	if err != nil {
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
			if pgErr.Code == "23505" && h.IdempotencyKey != "" {
				existing, lookupErr := s.getTaskHandoffByIdempotency(ctx, h.TaskID, h.FromActorID, h.IdempotencyKey)
				if lookupErr == nil {
					if !handoffIdempotencyMatches(existing, h) {
						return TaskHandoff{}, false, ErrConflict
					}
					return existing, false, nil
				}
				return TaskHandoff{}, false, ErrConflict
			}
			if pgErr.Code == "23505" {
				return TaskHandoff{}, false, ErrConflict
			}
			if pgErr.Code == "23503" {
				return TaskHandoff{}, false, ErrNotFound
			}
		}
		return TaskHandoff{}, false, err
	}
	stored, err := s.GetTaskHandoff(ctx, h.ID)
	if err != nil {
		return TaskHandoff{}, false, err
	}
	return stored, true, nil
}

func (s *PGStore) SetTaskHandoffMessageID(ctx context.Context, handoffID, messageID string) error {
	parsedH, err := uuid.Parse(strings.TrimSpace(handoffID))
	if err != nil {
		return ErrHandoffInput
	}
	parsedM, err := uuid.Parse(strings.TrimSpace(messageID))
	if err != nil {
		return ErrHandoffInput
	}
	tag, err := s.pool.Exec(ctx, `UPDATE task_handoffs SET message_id = $2 WHERE id = $1`, parsedH.String(), parsedM.String())
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return ErrNotFound
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PGStore) getTaskHandoffByIdempotency(ctx context.Context, taskID, fromActorID, key string) (TaskHandoff, error) {
	row := s.pool.QueryRow(ctx, taskHandoffSelectColumns+` WHERE task_id = $1 AND from_actor_id = $2 AND idempotency_key = $3`, taskID, fromActorID, key)
	return scanTaskHandoff(row)
}

func (s *PGStore) GetTaskHandoff(ctx context.Context, id string) (TaskHandoff, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return TaskHandoff{}, ErrNotFound
	}
	row := s.pool.QueryRow(ctx, taskHandoffSelectColumns+` WHERE id = $1`, parsed.String())
	return scanTaskHandoff(row)
}

func (s *PGStore) ListTaskHandoffs(ctx context.Context, filter TaskHandoffFilter) ([]TaskHandoff, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	var conds []string
	var args []any
	if tid := strings.TrimSpace(filter.TaskID); tid != "" {
		parsed, err := uuid.Parse(tid)
		if err != nil {
			return []TaskHandoff{}, nil
		}
		args = append(args, parsed.String())
		conds = append(conds, fmt.Sprintf("task_id = $%d", len(args)))
	}
	if from := strings.TrimSpace(filter.FromActorID); from != "" {
		args = append(args, from)
		conds = append(conds, fmt.Sprintf("from_actor_id = $%d", len(args)))
	}
	if to := strings.TrimSpace(filter.ToActorID); to != "" {
		args = append(args, to)
		conds = append(conds, fmt.Sprintf("to_actor_id = $%d", len(args)))
	}
	if st := strings.TrimSpace(filter.Status); st != "" {
		args = append(args, st)
		conds = append(conds, fmt.Sprintf("status = $%d", len(args)))
	}
	query := taskHandoffSelectColumns
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	args = append(args, limit)
	query += fmt.Sprintf(" ORDER BY created_at DESC, id DESC LIMIT $%d", len(args))
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TaskHandoff{}
	for rows.Next() {
		h, err := scanTaskHandoff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *PGStore) AcceptTaskHandoff(ctx context.Context, input AcceptTaskHandoffInput) (AcceptTaskHandoffResult, error) {
	parsedID, err := uuid.Parse(strings.TrimSpace(input.HandoffID))
	if err != nil {
		return AcceptTaskHandoffResult{}, ErrNotFound
	}
	actingActorID := strings.TrimSpace(input.ActingActorID)
	if actingActorID == "" {
		return AcceptTaskHandoffResult{}, ErrHandoffInput
	}
	note := strings.TrimSpace(input.Note)
	if utf8.RuneCountInString(note) > 2000 {
		return AcceptTaskHandoffResult{}, ErrHandoffInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AcceptTaskHandoffResult{}, err
	}
	defer tx.Rollback(ctx)

	h, err := scanTaskHandoff(tx.QueryRow(ctx, taskHandoffSelectColumns+` WHERE id = $1 FOR UPDATE`, parsedID.String()))
	if err != nil {
		return AcceptTaskHandoffResult{}, err
	}
	if h.Status != TaskHandoffStatusOpen {
		return AcceptTaskHandoffResult{}, ErrHandoffInvalidTransition
	}

	now := time.Now().UTC()
	if _, err := tx.Exec(ctx, `
		UPDATE task_handoffs
		SET status = 'accepted',
		    accepted_by = $2,
		    accepted_at = $3,
		    resolution_note = CASE WHEN $4 <> '' THEN $4 ELSE resolution_note END,
		    updated_at = $3
		WHERE id = $1`,
		h.ID, actingActorID, now, note,
	); err != nil {
		return AcceptTaskHandoffResult{}, err
	}

	var updatedTask contracts.Task
	var taskStatus, taskPhase string
	if err := tx.QueryRow(ctx, `
		UPDATE tasks
		SET assignee_actor_id = $2,
		    revision = revision + 1,
		    updated_at = $3
		WHERE id = $1
		RETURNING id::text, COALESCE(ticket_key, ''), COALESCE(change_slug, ''), title, description,
		          status, phase, COALESCE(assignee_actor_id, ''), created_by, revision, created_at, updated_at`,
		h.TaskID, h.ToActorID, now,
	).Scan(
		&updatedTask.ID, &updatedTask.TicketKey, &updatedTask.ChangeSlug, &updatedTask.Title, &updatedTask.Description,
		&taskStatus, &taskPhase, &updatedTask.AssigneeActorID, &updatedTask.CreatedBy, &updatedTask.Revision,
		&updatedTask.CreatedAt, &updatedTask.UpdatedAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AcceptTaskHandoffResult{}, ErrNotFound
		}
		return AcceptTaskHandoffResult{}, err
	}
	updatedTask.Status = contracts.TaskStatus(taskStatus)
	updatedTask.Phase = contracts.SDDPhase(taskPhase)

	if taskUUID, parseErr := uuid.Parse(h.TaskID); parseErr == nil {
		if err := s.ensureHumanTaskSubscription(ctx, s.q.WithTx(tx), taskUUID, h.ToActorID); err != nil {
			return AcceptTaskHandoffResult{}, err
		}
	}

	var res AcceptTaskHandoffResult
	if h.TransferLease && h.WorktreeKey != "" {
		var leaseActor, leaseState, leaseRepo string
		var leaseExpires time.Time
		leaseErr := tx.QueryRow(ctx, `
			SELECT actor_id, state, expires_at, repo_name
			FROM agent_leases
			WHERE worktree_key = $1
			FOR UPDATE`, h.WorktreeKey,
		).Scan(&leaseActor, &leaseState, &leaseExpires, &leaseRepo)
		if leaseErr != nil && !errors.Is(leaseErr, pgx.ErrNoRows) {
			return AcceptTaskHandoffResult{}, leaseErr
		}
		if leaseErr == nil {
			isActive := leaseState != AgentLeaseStateReleased && leaseExpires.After(now)
			activeThirdParty := isActive &&
				leaseActor != h.FromActorID &&
				leaseActor != h.ToActorID &&
				!input.CallerIsAdmin
			cleanSession := contracts.SanitizeAgentSession(input.SessionID)
			cleanAgent := contracts.SanitizeAgentKind(input.AgentKind)
			switch {
			case activeThirdParty:
				res.LeaseTransferSkipped = true
			case cleanSession != "" && actingActorID == h.ToActorID:
				var sessionOwnerOK string
				if sErr := tx.QueryRow(ctx, `
					INSERT INTO agent_sessions (id, actor_id, agent_kind, repo_name, worktree_key, status, started_at, last_seen_at, ended_at)
					VALUES ($1, $2, $3, $4, $5, $6, $7, $7, NULL)
					ON CONFLICT (id) DO UPDATE SET
						agent_kind   = CASE WHEN EXCLUDED.agent_kind <> '' THEN EXCLUDED.agent_kind ELSE agent_sessions.agent_kind END,
						repo_name    = CASE WHEN EXCLUDED.repo_name <> '' THEN EXCLUDED.repo_name ELSE agent_sessions.repo_name END,
						worktree_key = CASE WHEN EXCLUDED.worktree_key <> '' THEN EXCLUDED.worktree_key ELSE agent_sessions.worktree_key END,
						status       = EXCLUDED.status,
						last_seen_at = EXCLUDED.last_seen_at,
						ended_at     = NULL
					WHERE agent_sessions.actor_id = EXCLUDED.actor_id
					RETURNING id
				`, cleanSession, h.ToActorID, cleanAgent, leaseRepo, h.WorktreeKey, AgentSessionStatusActive, now).Scan(&sessionOwnerOK); sErr != nil {
					if errors.Is(sErr, pgx.ErrNoRows) {
						return AcceptTaskHandoffResult{}, ErrConflict
					}
					var pgErr *pgconn.PgError
					if errors.As(sErr, &pgErr) && pgErr.Code == "23503" {
						return AcceptTaskHandoffResult{}, ErrNotFound
					}
					return AcceptTaskHandoffResult{}, sErr
				}
				ttl := ClampAgentLeaseTTL(input.LeaseTTL)
				if _, err := tx.Exec(ctx, `
					UPDATE agent_leases
					SET actor_id = $2,
					    task_id = $3,
					    agent_kind = $4,
					    session_id = $5,
					    state = 'working',
					    waiting_page_id = NULL,
					    conflict_summary = '',
					    activity_summary = '',
					    task_progress = '',
					    heartbeat_at = $6,
					    expires_at = $7,
					    updated_at = $6
					WHERE worktree_key = $1`,
					h.WorktreeKey, h.ToActorID, h.TaskID, cleanAgent, cleanSession, now, now.Add(ttl),
				); err != nil {
					return AcceptTaskHandoffResult{}, err
				}
				res.LeaseTransferred = true
			case isActive && (leaseActor == h.FromActorID || (input.CallerIsAdmin && leaseActor != h.ToActorID)):
				if _, err := tx.Exec(ctx, `
					UPDATE agent_leases
					SET state = 'released',
					    waiting_page_id = NULL,
					    activity_summary = '',
					    task_progress = '',
					    expires_at = $2,
					    updated_at = $2
					WHERE worktree_key = $1`,
					h.WorktreeKey, now,
				); err != nil {
					return AcceptTaskHandoffResult{}, err
				}
				res.LeaseReleased = true
			}
		}
	}

	updatedHandoff, err := scanTaskHandoff(tx.QueryRow(ctx, taskHandoffSelectColumns+` WHERE id = $1`, h.ID))
	if err != nil {
		return AcceptTaskHandoffResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AcceptTaskHandoffResult{}, err
	}

	res.Handoff = updatedHandoff
	res.Task = updatedTask
	return res, nil
}

func (s *PGStore) CompleteTaskHandoff(ctx context.Context, id, actingActorID, note string) (TaskHandoff, error) {
	parsedID, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return TaskHandoff{}, ErrNotFound
	}
	actingActorID = strings.TrimSpace(actingActorID)
	if actingActorID == "" {
		return TaskHandoff{}, ErrHandoffInput
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 2000 {
		return TaskHandoff{}, ErrHandoffInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TaskHandoff{}, err
	}
	defer tx.Rollback(ctx)

	h, err := scanTaskHandoff(tx.QueryRow(ctx, taskHandoffSelectColumns+` WHERE id = $1 FOR UPDATE`, parsedID.String()))
	if err != nil {
		return TaskHandoff{}, err
	}
	if h.Status != TaskHandoffStatusAccepted {
		return TaskHandoff{}, ErrHandoffInvalidTransition
	}
	now := time.Now().UTC()
	if _, err := tx.Exec(ctx, `
		UPDATE task_handoffs
		SET status = 'completed',
		    resolved_by = $2,
		    resolved_at = $3,
		    resolution_note = CASE WHEN $4 <> '' THEN $4 ELSE resolution_note END,
		    updated_at = $3
		WHERE id = $1`,
		h.ID, actingActorID, now, note,
	); err != nil {
		return TaskHandoff{}, err
	}
	updated, err := scanTaskHandoff(tx.QueryRow(ctx, taskHandoffSelectColumns+` WHERE id = $1`, h.ID))
	if err != nil {
		return TaskHandoff{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return TaskHandoff{}, err
	}
	return updated, nil
}

func (s *PGStore) DeclineTaskHandoff(ctx context.Context, id, actingActorID, note string) (TaskHandoff, error) {
	parsedID, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return TaskHandoff{}, ErrNotFound
	}
	actingActorID = strings.TrimSpace(actingActorID)
	if actingActorID == "" {
		return TaskHandoff{}, ErrHandoffInput
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 2000 {
		return TaskHandoff{}, ErrHandoffInput
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TaskHandoff{}, err
	}
	defer tx.Rollback(ctx)

	h, err := scanTaskHandoff(tx.QueryRow(ctx, taskHandoffSelectColumns+` WHERE id = $1 FOR UPDATE`, parsedID.String()))
	if err != nil {
		return TaskHandoff{}, err
	}
	if h.Status != TaskHandoffStatusOpen {
		return TaskHandoff{}, ErrHandoffInvalidTransition
	}
	now := time.Now().UTC()
	if _, err := tx.Exec(ctx, `
		UPDATE task_handoffs
		SET status = 'declined',
		    resolved_by = $2,
		    resolved_at = $3,
		    resolution_note = CASE WHEN $4 <> '' THEN $4 ELSE resolution_note END,
		    updated_at = $3
		WHERE id = $1`,
		h.ID, actingActorID, now, note,
	); err != nil {
		return TaskHandoff{}, err
	}
	updated, err := scanTaskHandoff(tx.QueryRow(ctx, taskHandoffSelectColumns+` WHERE id = $1`, h.ID))
	if err != nil {
		return TaskHandoff{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return TaskHandoff{}, err
	}
	return updated, nil
}
