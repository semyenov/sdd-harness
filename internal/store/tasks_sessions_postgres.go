package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func (s *PGStore) nowUTC() time.Time {
	if s.nowFn != nil {
		return s.nowFn().UTC()
	}
	return time.Now().UTC()
}

func (s *PGStore) GetActorByID(ctx context.Context, id string) (*Actor, error) {
	var a Actor
	var role string
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, role, token_hash, active, created_at
		FROM actors
		WHERE id = $1
	`, id).Scan(&a.ID, &a.Name, &role, &a.TokenHash, &a.Active, &a.CreatedAt)
	if err != nil {
		return nil, missing(err)
	}
	a.Role = contracts.Role(role)
	return &a, nil
}

func (s *PGStore) ListActors(ctx context.Context) ([]Actor, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, role, token_hash, active, created_at
		FROM actors
		WHERE active = TRUE
		ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Actor, 0)
	for rows.Next() {
		var a Actor
		var role string
		if err := rows.Scan(&a.ID, &a.Name, &role, &a.TokenHash, &a.Active, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.Role = contracts.Role(role)
		out = append(out, a)
	}
	return out, rows.Err()
}

func nullableText(v string) *string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	return &v
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func escapeLikePattern(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func (s *PGStore) ensureActiveActorTx(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, actorID string) error {
	var active bool
	err := q.QueryRow(ctx, `SELECT active FROM actors WHERE id = $1`, actorID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
		return fmt.Errorf("assignee actor %q: %w", actorID, ErrNotFound)
	}
	return err
}

func (s *PGStore) CreateTask(ctx context.Context, in CreateTaskInput) (*contracts.Task, error) {
	idStr := strings.TrimSpace(in.ID)
	var taskUUID uuid.UUID
	var err error
	if idStr == "" {
		taskUUID = uuid.New()
	} else {
		taskUUID, err = uuid.Parse(idStr)
		if err != nil {
			return nil, fmt.Errorf("invalid task uuid: %w", err)
		}
	}
	assignee := strings.TrimSpace(in.AssigneeActorID)

	status := in.Status
	if status == "" {
		status = contracts.TaskStatusTodo
	}
	phase := in.Phase
	if phase == "" {
		phase = contracts.PhaseSpec
	}
	uris := in.PinnedURIs
	if uris == nil {
		uris = []string{}
	}
	now := s.nowUTC()
	projectKey := strings.ToLower(strings.TrimSpace(in.ProjectKey))
	if projectKey == "" {
		if primaryRepo := strings.ToLower(strings.TrimSpace(in.PrimaryRepoID)); primaryRepo != "" {
			repoRec, rErr := s.GetRepository(ctx, primaryRepo)
			if rErr != nil {
				return nil, fmt.Errorf("primary repo %q: %w", primaryRepo, rErr)
			}
			projectKey = strings.ToLower(strings.TrimSpace(repoRec.ProjectID))
		}
	}
	if projectKey != "" {
		if err := contracts.ValidateProjectSegment(projectKey); err != nil {
			return nil, err
		}
	}
	ticketKey := strings.TrimSpace(in.TicketKey)
	if ticketKey == "" {
		ticketKey = extractTicketKeyFromSlug(in.ChangeSlug)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	qtx := s.q.WithTx(tx)

	if assignee != "" {
		if err := s.ensureActiveActorTx(ctx, tx, assignee); err != nil {
			return nil, err
		}
	}
	if ticketKey == "" {
		ticketKey, err = s.nextAutoTicketKeyTx(ctx, tx, projectKey)
		if err != nil {
			return nil, err
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO tasks (
			id, project_key, ticket_key, change_slug, title, description, status, phase,
			assignee_actor_id, created_by, spec_id,
			revision, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 1, $12, $12)
	`,
		taskUUID,
		projectKey,
		ticketKey,
		strings.TrimSpace(in.ChangeSlug),
		strings.TrimSpace(in.Title),
		in.Description,
		string(status),
		string(phase),
		nullableText(in.AssigneeActorID),
		in.CreatedBy,
		nullableText(in.SpecID),
		now,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		if isForeignKeyViolation(err) {
			return nil, fmt.Errorf("referenced actor or spec: %w", ErrNotFound)
		}
		return nil, err
	}
	if sourceProposalID := strings.TrimSpace(in.SourceProposalID); sourceProposalID != "" {
		if err := s.linkProposalTaskTx(ctx, tx, qtx, sourceProposalID, taskUUID); err != nil {
			return nil, err
		}
	}
	if len(uris) > 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO task_material_pins (task_id, material_id, version_id)
			SELECT DISTINCT $1::uuid, m.id, m.current_version_id
			FROM materials m
			WHERE m.viking_uri = ANY($2::text[])
			  AND m.current_version_id IS NOT NULL
			ON CONFLICT (task_id, material_id) DO NOTHING
		`, taskUUID, uris); err != nil {
			return nil, err
		}
	}
	if err := s.ensureHumanTaskSubscription(ctx, qtx, taskUUID, in.CreatedBy); err != nil {
		return nil, err
	}
	if assignee != "" && assignee != strings.TrimSpace(in.CreatedBy) {
		if err := s.ensureHumanTaskSubscription(ctx, qtx, taskUUID, assignee); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetTask(ctx, taskUUID.String())
}

func (s *PGStore) nextAutoTicketKeyTx(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, projectKey string) (string, error) {
	for range 64 {
		var n int64
		if err := q.QueryRow(ctx, `SELECT nextval('task_ticket_seq')`).Scan(&n); err != nil {
			return "", err
		}
		cand := formatDefaultTicketKey(n)
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE LOWER(project_key) = LOWER($1) AND LOWER(ticket_key) = LOWER($2))`, projectKey, cand).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return cand, nil
		}
	}
	return "", fmt.Errorf("failed to allocate free ticket_key: %w", ErrConflict)
}

const taskSelectBase = `
	SELECT
		t.id::text,
		t.project_key,
		t.ticket_key,
		t.change_slug,
		t.title,
		t.description,
		t.status,
		t.phase,
		COALESCE(t.assignee_actor_id, ''),
		t.created_by,
		COALESCE(t.spec_id, ''),
		COALESCE(sp.slug, ''),
		COALESCE((
			SELECT p.id
			FROM proposals p
			WHERE p.task_uuid = t.id
			ORDER BY p.created_at DESC, p.id ASC
			LIMIT 1
		), ''),
		COALESCE((
			SELECT jsonb_agg(m.viking_uri ORDER BY m.viking_uri ASC)
			FROM task_material_pins tp
			JOIN materials m ON m.id = tp.material_id
			WHERE tp.task_id = t.id
			  AND m.viking_uri <> ''
		), '[]'::jsonb),
		(
			SELECT COUNT(*)
			FROM task_material_pins tp
			JOIN materials m ON m.id = tp.material_id
			WHERE tp.task_id = t.id
			  AND m.exposure = 'active'
			  AND m.zone IN ('confirmed', 'team')
		) AS pins_count,
		(
			SELECT COUNT(*)
			FROM proposals p
			WHERE p.task_uuid = t.id
		) AS proposals_count,
		t.revision,
		t.created_at,
		t.updated_at
	FROM tasks t
	LEFT JOIN specs sp ON sp.id = t.spec_id
`

func scanTaskRow(scan func(dest ...any) error) (contracts.Task, error) {
	var t contracts.Task
	var status, phase string
	var urisRaw []byte
	err := scan(
		&t.ID,
		&t.ProjectKey,
		&t.TicketKey,
		&t.ChangeSlug,
		&t.Title,
		&t.Description,
		&status,
		&phase,
		&t.AssigneeActorID,
		&t.CreatedBy,
		&t.SpecID,
		&t.SpecSlug,
		&t.SourceProposalID,
		&urisRaw,
		&t.PinsCount,
		&t.ProposalsCount,
		&t.Revision,
		&t.CreatedAt,
		&t.UpdatedAt,
	)
	if err != nil {
		return contracts.Task{}, err
	}
	t.Status = contracts.TaskStatus(status)
	t.Phase = contracts.SDDPhase(phase)
	if len(urisRaw) > 0 {
		if err := json.Unmarshal(urisRaw, &t.PinnedURIs); err != nil {
			return contracts.Task{}, err
		}
	}
	if t.PinnedURIs == nil {
		t.PinnedURIs = []string{}
	}
	return t, nil
}

func (s *PGStore) GetTask(ctx context.Context, id string) (*contracts.Task, error) {
	taskUUID, err := uuid.Parse(id)
	if err != nil {
		return nil, ErrNotFound
	}
	row := s.pool.QueryRow(ctx, taskSelectBase+` WHERE t.id = $1`, taskUUID)
	t, err := scanTaskRow(row.Scan)
	if err != nil {
		return nil, missing(err)
	}
	return &t, nil
}

func (s *PGStore) GetTaskByProjectTicket(ctx context.Context, projectKey, ticketKey string) (*contracts.Task, error) {
	proj := strings.ToLower(strings.TrimSpace(projectKey))
	ticket := strings.TrimSpace(ticketKey)
	if ticket == "" {
		return nil, ErrNotFound
	}
	row := s.pool.QueryRow(ctx, taskSelectBase+` WHERE LOWER(t.project_key) = LOWER($1) AND LOWER(t.ticket_key) = LOWER($2)`, proj, ticket)
	t, err := scanTaskRow(row.Scan)
	if err != nil {
		return nil, missing(err)
	}
	return &t, nil
}

func (s *PGStore) ListTasks(ctx context.Context, filter TaskFilter) ([]contracts.Task, error) {
	var where []string
	var args []any
	argIdx := 1

	if filter.Status != "" {
		where = append(where, fmt.Sprintf("t.status = $%d", argIdx))
		args = append(args, string(filter.Status))
		argIdx++
	}
	if len(filter.Statuses) > 0 {
		statuses := make([]string, 0, len(filter.Statuses))
		for _, st := range filter.Statuses {
			if st != "" {
				statuses = append(statuses, string(st))
			}
		}
		if len(statuses) > 0 {
			where = append(where, fmt.Sprintf("t.status = ANY($%d)", argIdx))
			args = append(args, statuses)
			argIdx++
		}
	}
	if filter.Phase != "" {
		where = append(where, fmt.Sprintf("t.phase = $%d", argIdx))
		args = append(args, string(filter.Phase))
		argIdx++
	}
	if filter.AssigneeActorID != "" {
		where = append(where, fmt.Sprintf("t.assignee_actor_id = $%d", argIdx))
		args = append(args, filter.AssigneeActorID)
		argIdx++
	}
	if filter.SpecID != "" {
		where = append(where, fmt.Sprintf("t.spec_id = $%d", argIdx))
		args = append(args, filter.SpecID)
		argIdx++
	}
	if pk := strings.ToLower(strings.TrimSpace(filter.ProjectKey)); pk != "" {
		where = append(where, fmt.Sprintf("LOWER(t.project_key) = $%d", argIdx))
		args = append(args, pk)
		argIdx++
	}
	if repoID := strings.TrimSpace(filter.RepoID); repoID != "" {
		where = append(where, fmt.Sprintf("EXISTS (SELECT 1 FROM task_repositories tr WHERE tr.task_id = t.id AND tr.repo_id = $%d)", argIdx))
		args = append(args, repoID)
		argIdx++
	}
	if cs := strings.TrimSpace(filter.ChangeSlug); cs != "" {
		where = append(where, fmt.Sprintf("t.change_slug = $%d", argIdx))
		args = append(args, cs)
		argIdx++
	}

	query := taskSelectBase
	if q := strings.TrimSpace(filter.Query); q != "" {
		query += ` LEFT JOIN actors ca ON ca.id = t.created_by LEFT JOIN actors aa ON aa.id = t.assignee_actor_id`
		pattern := "%" + escapeLikePattern(strings.ToLower(q)) + "%"
		where = append(where, fmt.Sprintf(
			"(lower(t.id::text) LIKE $%d ESCAPE '\\' OR lower(t.ticket_key) LIKE $%d ESCAPE '\\' OR lower(t.change_slug) LIKE $%d ESCAPE '\\' OR lower(COALESCE(sp.slug, '')) LIKE $%d ESCAPE '\\' OR lower(t.title) LIKE $%d ESCAPE '\\' OR lower(t.description) LIKE $%d ESCAPE '\\' OR lower(t.created_by) LIKE $%d ESCAPE '\\' OR lower(COALESCE(ca.name, '')) LIKE $%d ESCAPE '\\' OR lower(COALESCE(t.assignee_actor_id, '')) LIKE $%d ESCAPE '\\' OR lower(COALESCE(aa.name, '')) LIKE $%d ESCAPE '\\')",
			argIdx, argIdx, argIdx, argIdx, argIdx, argIdx, argIdx, argIdx, argIdx, argIdx,
		))
		args = append(args, pattern)
		argIdx++
	}

	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY t.updated_at DESC, t.id ASC"
	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT $%d", argIdx)
		args = append(args, filter.Limit)
		argIdx++
	}
	if filter.Offset > 0 {
		query += fmt.Sprintf(" OFFSET $%d", argIdx)
		args = append(args, filter.Offset)
	}

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]contracts.Task, 0)
	for rows.Next() {
		t, err := scanTaskRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *PGStore) UpdateTask(ctx context.Context, id string, in UpdateTaskInput) (*contracts.Task, error) {
	taskUUID, err := uuid.Parse(id)
	if err != nil {
		return nil, ErrNotFound
	}
	if in.ExpectedRevision <= 0 {
		return nil, ErrConflict
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curRevision int64
	var curProjectKey, curTicket, curChangeSlug, curTitle, curDesc, curStatus, curPhase string
	var curAssignee, curSpec sql.NullString
	err = tx.QueryRow(ctx, `
		SELECT project_key, ticket_key, change_slug, title, description, status, phase, assignee_actor_id, spec_id, revision
		FROM tasks
		WHERE id = $1
		FOR UPDATE
	`, taskUUID).Scan(&curProjectKey, &curTicket, &curChangeSlug, &curTitle, &curDesc, &curStatus, &curPhase, &curAssignee, &curSpec, &curRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if curRevision != in.ExpectedRevision {
		return nil, ErrConflict
	}

	if in.TicketKey != nil {
		nextTicket := strings.TrimSpace(*in.TicketKey)
		if curProjectKey != "" && !strings.EqualFold(curTicket, nextTicket) {
			return nil, ErrConflict
		}
		curTicket = nextTicket
	}
	if in.ChangeSlug != nil {
		curChangeSlug = strings.TrimSpace(*in.ChangeSlug)
	}
	if in.Title != nil {
		curTitle = strings.TrimSpace(*in.Title)
	}
	if in.Description != nil {
		curDesc = *in.Description
	}
	if in.Status != nil {
		curStatus = string(*in.Status)
	}
	if in.Phase != nil {
		curPhase = string(*in.Phase)
	}
	var assigneePtr *string
	if in.AssigneeActorID != nil {
		assigneePtr = nullableText(*in.AssigneeActorID)
		if assigneePtr != nil {
			if err := s.ensureActiveActorTx(ctx, tx, *assigneePtr); err != nil {
				return nil, err
			}
		}
	} else if curAssignee.Valid {
		v := curAssignee.String
		assigneePtr = &v
	}
	var specPtr *string
	if in.SpecID != nil {
		specPtr = nullableText(*in.SpecID)
	} else if curSpec.Valid {
		v := curSpec.String
		specPtr = &v
	}
	now := s.nowUTC()
	_, err = tx.Exec(ctx, `
		UPDATE tasks
		SET ticket_key = $2,
		    change_slug = $3,
		    title = $4,
		    description = $5,
		    status = $6,
		    phase = $7,
		    assignee_actor_id = $8,
		    spec_id = $9,
		    revision = revision + 1,
		    updated_at = $10
		WHERE id = $1
	`, taskUUID, curTicket, curChangeSlug, curTitle, curDesc, curStatus, curPhase, assigneePtr, specPtr, now)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		if isForeignKeyViolation(err) {
			return nil, fmt.Errorf("referenced actor or spec: %w", ErrNotFound)
		}
		return nil, err
	}
	if in.PinnedURIs != nil {
		uris := *in.PinnedURIs
		if _, err := tx.Exec(ctx, `DELETE FROM task_material_pins WHERE task_id = $1`, taskUUID); err != nil {
			return nil, err
		}
		if len(uris) > 0 {
			if _, err := tx.Exec(ctx, `
				INSERT INTO task_material_pins (task_id, material_id, version_id)
				SELECT DISTINCT $1::uuid, m.id, m.current_version_id
				FROM materials m
				WHERE m.viking_uri = ANY($2::text[])
				  AND m.current_version_id IS NOT NULL
				ON CONFLICT (task_id, material_id) DO NOTHING
			`, taskUUID, uris); err != nil {
				return nil, err
			}
		}
	}
	if assigneePtr != nil && *assigneePtr != "" {
		if err := s.ensureHumanTaskSubscription(ctx, s.q.WithTx(tx), taskUUID, *assigneePtr); err != nil {
			return nil, err
		}
	}
	if curStatus == string(contracts.TaskStatusDone) || curStatus == string(contracts.TaskStatusArchived) {
		rows, rErr := tx.Query(ctx, `
			UPDATE agent_leases
			SET state = $2,
			    waiting_page_id = NULL,
			    activity_summary = '',
			    task_progress = '',
			    expires_at = LEAST(expires_at, $3),
			    updated_at = $3
			WHERE task_id = $1 AND state <> $2
			RETURNING session_id
		`, taskUUID, AgentLeaseStateReleased, now)
		if rErr != nil {
			return nil, rErr
		}
		var releasedSessions []string
		for rows.Next() {
			var sid string
			if sErr := rows.Scan(&sid); sErr != nil {
				rows.Close()
				return nil, sErr
			}
			if sid != "" {
				releasedSessions = append(releasedSessions, sid)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		for _, sid := range releasedSessions {
			if _, sErr := tx.Exec(ctx, `
				UPDATE agent_sessions
				SET status = 'idle', last_seen_at = $2
				WHERE id = $1
				  AND status <> 'ended'
				  AND NOT EXISTS (
					  SELECT 1 FROM agent_leases al
					  WHERE al.session_id = $1
					    AND al.state <> 'released'
					    AND al.expires_at > $2
				  )
			`, sid, now); sErr != nil {
				return nil, sErr
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetTask(ctx, taskUUID.String())
}

func (s *PGStore) CreateWebSession(ctx context.Context, session contracts.WebSession, sessionTokenHash string) error {
	if session.ID == "" {
		session.ID = uuid.NewString()
	}
	now := s.nowUTC()
	if session.CreatedAt.IsZero() {
		session.CreatedAt = now
	}
	if session.LastSeenAt.IsZero() {
		session.LastSeenAt = now
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO web_sessions (id, session_token_hash, csrf_token, actor_id, expires_at, created_at, last_seen_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, session.ID, sessionTokenHash, session.CSRFToken, session.ActorID, session.ExpiresAt, session.CreatedAt, session.LastSeenAt)
	if err != nil && isForeignKeyViolation(err) {
		return fmt.Errorf("actor %q: %w", session.ActorID, ErrNotFound)
	}
	return err
}

func (s *PGStore) GetWebSessionByTokenHash(ctx context.Context, sessionTokenHash string) (*contracts.WebSession, *Actor, error) {
	now := s.nowUTC()
	var sess contracts.WebSession
	var a Actor
	var role string
	err := s.pool.QueryRow(ctx, `
		SELECT
			ws.id, ws.actor_id, ws.csrf_token, ws.expires_at, ws.created_at, ws.last_seen_at,
			a.id, a.name, a.role, a.token_hash, a.active, a.created_at
		FROM web_sessions ws
		JOIN actors a ON a.id = ws.actor_id
		WHERE ws.session_token_hash = $1
		  AND ws.expires_at > $2
		  AND a.active = TRUE
	`, sessionTokenHash, now).Scan(
		&sess.ID, &sess.ActorID, &sess.CSRFToken, &sess.ExpiresAt, &sess.CreatedAt, &sess.LastSeenAt,
		&a.ID, &a.Name, &role, &a.TokenHash, &a.Active, &a.CreatedAt,
	)
	if err != nil {
		return nil, nil, missing(err)
	}
	a.Role = contracts.Role(role)
	return &sess, &a, nil
}

func (s *PGStore) TouchWebSession(ctx context.Context, id string, seenAt time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE web_sessions SET last_seen_at = $2 WHERE id = $1
	`, id, seenAt.UTC())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PGStore) DeleteWebSession(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM web_sessions WHERE id = $1`, id)
	return err
}

func (s *PGStore) DeleteExpiredWebSessions(ctx context.Context, before time.Time) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM web_sessions WHERE expires_at <= $1`, before.UTC())
	return err
}
