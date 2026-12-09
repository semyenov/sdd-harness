package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func scanAgentSession(row pgx.Row) (AgentSession, error) {
	var s AgentSession
	err := row.Scan(
		&s.ID,
		&s.ActorID,
		&s.AgentKind,
		&s.RepoName,
		&s.WorktreeKey,
		&s.Status,
		&s.StartedAt,
		&s.LastSeenAt,
		&s.EndedAt,
	)
	return s, err
}

func (s *PGStore) UpsertAgentSession(ctx context.Context, sess AgentSession) (AgentSession, error) {
	if err := sess.Normalize(); err != nil {
		return AgentSession{}, err
	}
	now := time.Now().UTC()
	if s.nowFn != nil {
		now = s.nowFn().UTC()
	}
	var endedAt *time.Time
	if sess.Status == AgentSessionStatusEnded {
		t := now
		if sess.EndedAt != nil {
			t = sess.EndedAt.UTC()
		}
		endedAt = &t
	}
	out, err := scanAgentSession(s.pool.QueryRow(ctx, `
		INSERT INTO agent_sessions (id, actor_id, agent_kind, repo_name, worktree_key, status, started_at, last_seen_at, ended_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7, $8)
		ON CONFLICT (id) DO UPDATE SET
			agent_kind   = CASE WHEN EXCLUDED.agent_kind <> '' THEN EXCLUDED.agent_kind ELSE agent_sessions.agent_kind END,
			repo_name    = CASE WHEN EXCLUDED.repo_name <> '' THEN EXCLUDED.repo_name ELSE agent_sessions.repo_name END,
			worktree_key = CASE WHEN EXCLUDED.worktree_key <> '' THEN EXCLUDED.worktree_key ELSE agent_sessions.worktree_key END,
			status       = EXCLUDED.status,
			last_seen_at = EXCLUDED.last_seen_at,
			ended_at     = CASE WHEN EXCLUDED.status = 'ended' THEN COALESCE(agent_sessions.ended_at, EXCLUDED.ended_at, EXCLUDED.last_seen_at) ELSE NULL END
		WHERE agent_sessions.actor_id = EXCLUDED.actor_id
		RETURNING id, actor_id, agent_kind, repo_name, worktree_key, status, started_at, last_seen_at, ended_at
	`, sess.ID, sess.ActorID, sess.AgentKind, sess.RepoName, sess.WorktreeKey, sess.Status, now, endedAt))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AgentSession{}, ErrConflict
		}
		if isForeignKeyViolation(err) {
			return AgentSession{}, ErrNotFound
		}
		return AgentSession{}, err
	}
	return out, nil
}

func (s *PGStore) GetAgentSession(ctx context.Context, sessionID string) (AgentSession, error) {
	id := contracts.SanitizeAgentSession(sessionID)
	if id == "" {
		return AgentSession{}, ErrNotFound
	}
	out, err := scanAgentSession(s.pool.QueryRow(ctx, `
		SELECT id, actor_id, agent_kind, repo_name, worktree_key, status, started_at, last_seen_at, ended_at
		FROM agent_sessions
		WHERE id = $1
	`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentSession{}, ErrNotFound
	}
	return out, err
}

func (s *PGStore) ListAgentSessions(ctx context.Context, filter AgentSessionFilter) ([]AgentSession, error) {
	var conds []string
	var args []any
	add := func(v any) int {
		args = append(args, v)
		return len(args)
	}
	if actorID := strings.TrimSpace(filter.ActorID); actorID != "" {
		conds = append(conds, fmt.Sprintf("actor_id = $%d", add(actorID)))
	}
	if status := strings.ToLower(strings.TrimSpace(filter.Status)); status != "" {
		conds = append(conds, fmt.Sprintf("status = $%d", add(status)))
	}
	if filter.ActiveOnly {
		conds = append(conds, "status <> 'ended'")
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	q := `SELECT id, actor_id, agent_kind, repo_name, worktree_key, status, started_at, last_seen_at, ended_at FROM agent_sessions`
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	q += fmt.Sprintf(" ORDER BY last_seen_at DESC, id ASC LIMIT $%d", add(limit))

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AgentSession, 0)
	for rows.Next() {
		item, err := scanAgentSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *PGStore) EndAgentSession(ctx context.Context, sessionID string) (AgentSession, error) {
	id := contracts.SanitizeAgentSession(sessionID)
	if id == "" {
		return AgentSession{}, ErrNotFound
	}
	now := time.Now().UTC()
	if s.nowFn != nil {
		now = s.nowFn().UTC()
	}
	out, err := scanAgentSession(s.pool.QueryRow(ctx, `
		UPDATE agent_sessions
		SET status = 'ended',
		    last_seen_at = $2,
		    ended_at = COALESCE(ended_at, $2)
		WHERE id = $1
		RETURNING id, actor_id, agent_kind, repo_name, worktree_key, status, started_at, last_seen_at, ended_at
	`, id, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentSession{}, ErrNotFound
	}
	return out, err
}
