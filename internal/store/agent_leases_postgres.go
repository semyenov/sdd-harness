package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

const agentLeaseSelectColumns = `
	SELECT worktree_key, COALESCE(task_id::text, ''), repo_name, branch,
	       actor_id, agent_kind, session_id, phase, state,
	       COALESCE(waiting_page_id::text, ''), conflict_summary,
	       activity_summary, task_progress,
	       heartbeat_at, expires_at, updated_at
	FROM agent_leases`

func scanAgentLease(row actionPageScanner) (AgentLease, error) {
	var (
		l     AgentLease
		phase string
	)
	err := row.Scan(
		&l.WorktreeKey, &l.TaskID, &l.RepoName, &l.Branch,
		&l.ActorID, &l.AgentKind, &l.SessionID, &phase, &l.State,
		&l.WaitingPageID, &l.ConflictSummary,
		&l.ActivitySummary, &l.TaskProgress,
		&l.HeartbeatAt, &l.ExpiresAt, &l.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AgentLease{}, ErrNotFound
		}
		return AgentLease{}, err
	}
	l.Phase = contracts.SDDPhase(phase)
	return l, nil
}

func (s *PGStore) AcquireOrHeartbeatAgentLease(ctx context.Context, lease AgentLease, ttl time.Duration, forceTakeover bool, callerIsAdmin bool) (AgentLease, error) {
	if err := lease.Normalize(); err != nil {
		return AgentLease{}, err
	}
	ttl = ClampAgentLeaseTTL(ttl)
	now := time.Now().UTC()
	if s.nowFn != nil {
		now = s.nowFn().UTC()
	}
	lease.HeartbeatAt = now
	lease.ExpiresAt = now.Add(ttl)
	lease.UpdatedAt = now

	var taskID any
	if lease.TaskID != "" {
		taskID = lease.TaskID
	}
	var waitingPageID any
	if lease.WaitingPageID != "" {
		waitingPageID = lease.WaitingPageID
	}

	// Атомарный INSERT ... ON CONFLICT DO UPDATE с предикатом владения/RBAC исключает гонки phantom-insert и TOCTOU.
	row := s.pool.QueryRow(ctx, `
		INSERT INTO agent_leases (
			worktree_key, task_id, repo_name, branch,
			actor_id, agent_kind, session_id, phase, state,
			waiting_page_id, conflict_summary, activity_summary, task_progress,
			heartbeat_at, expires_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		ON CONFLICT (worktree_key) DO UPDATE SET
			task_id = COALESCE(EXCLUDED.task_id, CASE WHEN $17 THEN NULL ELSE agent_leases.task_id END),
			repo_name = CASE WHEN EXCLUDED.repo_name <> '' THEN EXCLUDED.repo_name ELSE agent_leases.repo_name END,
			branch = CASE WHEN EXCLUDED.branch <> '' THEN EXCLUDED.branch ELSE agent_leases.branch END,
			actor_id = EXCLUDED.actor_id,
			agent_kind = EXCLUDED.agent_kind,
			session_id = EXCLUDED.session_id,
			phase = EXCLUDED.phase,
			state = EXCLUDED.state,
			waiting_page_id = CASE
				WHEN EXCLUDED.waiting_page_id IS NOT NULL THEN EXCLUDED.waiting_page_id
				WHEN NOT $17 AND agent_leases.actor_id = EXCLUDED.actor_id AND agent_leases.session_id = EXCLUDED.session_id AND agent_leases.state <> 'released' THEN agent_leases.waiting_page_id
				ELSE NULL
			END,
			conflict_summary = CASE
				WHEN EXCLUDED.conflict_summary <> '' THEN EXCLUDED.conflict_summary
				WHEN NOT $17 AND agent_leases.actor_id = EXCLUDED.actor_id AND agent_leases.session_id = EXCLUDED.session_id AND agent_leases.state <> 'released' THEN agent_leases.conflict_summary
				ELSE ''
			END,
			activity_summary = CASE
				WHEN EXCLUDED.activity_summary <> '' THEN EXCLUDED.activity_summary
				WHEN NOT $17 AND agent_leases.actor_id = EXCLUDED.actor_id AND agent_leases.session_id = EXCLUDED.session_id AND agent_leases.state <> 'released' THEN agent_leases.activity_summary
				ELSE ''
			END,
			task_progress = CASE
				WHEN EXCLUDED.task_progress <> '' THEN EXCLUDED.task_progress
				WHEN NOT $17 AND agent_leases.actor_id = EXCLUDED.actor_id AND agent_leases.session_id = EXCLUDED.session_id AND agent_leases.state <> 'released' THEN agent_leases.task_progress
				ELSE ''
			END,
			heartbeat_at = EXCLUDED.heartbeat_at,
			expires_at = EXCLUDED.expires_at,
			updated_at = EXCLUDED.updated_at
		WHERE agent_leases.state = 'released'
		   OR agent_leases.expires_at <= $14
		   OR (agent_leases.actor_id = EXCLUDED.actor_id AND agent_leases.session_id = EXCLUDED.session_id)
		   OR ($17 AND ($18 OR agent_leases.actor_id = EXCLUDED.actor_id))
		RETURNING worktree_key, COALESCE(task_id::text, ''), repo_name, branch,
		          actor_id, agent_kind, session_id, phase, state,
		          COALESCE(waiting_page_id::text, ''), conflict_summary,
		          activity_summary, task_progress,
		          heartbeat_at, expires_at, updated_at`,
		lease.WorktreeKey, taskID, lease.RepoName, lease.Branch,
		lease.ActorID, lease.AgentKind, lease.SessionID, string(lease.Phase), lease.State,
		waitingPageID, lease.ConflictSummary, lease.ActivitySummary, lease.TaskProgress,
		lease.HeartbeatAt, lease.ExpiresAt, lease.UpdatedAt,
		forceTakeover, callerIsAdmin,
	)
	stored, err := scanAgentLease(row)
	if err == nil {
		return stored, nil
	}
	if errors.Is(err, ErrNotFound) {
		existing, gErr := s.GetAgentLease(ctx, lease.WorktreeKey)
		if gErr != nil {
			return AgentLease{}, gErr
		}
		if forceTakeover && !callerIsAdmin && existing.ActorID != lease.ActorID {
			return existing, ErrLeaseForbidden
		}
		return existing, ErrLeaseConflict
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return AgentLease{}, ErrNotFound
	}
	return AgentLease{}, err
}

func (s *PGStore) ReleaseAgentLease(ctx context.Context, worktreeKey string, callerActorID string, callerIsAdmin bool) (AgentLease, error) {
	key := contracts.SanitizeWorktreeKey(worktreeKey)
	if key == "" {
		return AgentLease{}, ErrLeaseInput
	}
	caller := strings.TrimSpace(callerActorID)
	if caller == "" && !callerIsAdmin {
		return AgentLease{}, ErrLeaseForbidden
	}
	now := time.Now().UTC()
	if s.nowFn != nil {
		now = s.nowFn().UTC()
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE agent_leases
		SET state = $2, waiting_page_id = NULL, activity_summary = '', task_progress = '', expires_at = LEAST(expires_at, $3), updated_at = $3
		WHERE worktree_key = $1 AND ($5 OR actor_id = $4)
		RETURNING worktree_key, COALESCE(task_id::text, ''), repo_name, branch,
		          actor_id, agent_kind, session_id, phase, state,
		          COALESCE(waiting_page_id::text, ''), conflict_summary,
		          activity_summary, task_progress,
		          heartbeat_at, expires_at, updated_at`,
		key, AgentLeaseStateReleased, now, caller, callerIsAdmin,
	)
	released, err := scanAgentLease(row)
	if err == nil {
		return released, nil
	}
	if errors.Is(err, ErrNotFound) {
		existing, gErr := s.GetAgentLease(ctx, key)
		if gErr != nil {
			return AgentLease{}, gErr
		}
		return existing, ErrLeaseForbidden
	}
	return AgentLease{}, err
}

func (s *PGStore) GetAgentLease(ctx context.Context, worktreeKey string) (AgentLease, error) {
	key := contracts.SanitizeWorktreeKey(worktreeKey)
	if key == "" {
		return AgentLease{}, ErrNotFound
	}
	row := s.pool.QueryRow(ctx, agentLeaseSelectColumns+` WHERE worktree_key = $1`, key)
	return scanAgentLease(row)
}

func (s *PGStore) ListAgentLeases(ctx context.Context, filter AgentLeaseFilter) ([]AgentLease, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	now := time.Now().UTC()
	if s.nowFn != nil {
		now = s.nowFn().UTC()
	}
	var conds []string
	var args []any
	if filter.ActiveOnly {
		args = append(args, AgentLeaseStateReleased)
		rIdx := len(args)
		args = append(args, now)
		nIdx := len(args)
		conds = append(conds, fmt.Sprintf("state <> $%d AND expires_at > $%d", rIdx, nIdx))
	}
	if taskID := strings.TrimSpace(filter.TaskID); taskID != "" {
		parsed, err := uuid.Parse(taskID)
		if err != nil {
			return []AgentLease{}, nil
		}
		args = append(args, parsed.String())
		conds = append(conds, fmt.Sprintf("task_id = $%d", len(args)))
	}
	if actorID := strings.TrimSpace(filter.ActorID); actorID != "" {
		args = append(args, actorID)
		conds = append(conds, fmt.Sprintf("actor_id = $%d", len(args)))
	}
	query := agentLeaseSelectColumns
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	args = append(args, limit)
	query += fmt.Sprintf(" ORDER BY updated_at DESC, worktree_key ASC LIMIT $%d", len(args))

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []AgentLease{}
	for rows.Next() {
		l, err := scanAgentLease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
