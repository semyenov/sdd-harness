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

const taskMessageSelectColumns = `
	SELECT id::text, task_id::text, COALESCE(parent_id::text, ''), idempotency_key,
	       author_actor_id, author_kind, author_agent, author_session,
	       COALESCE(recipient_actor_id, ''), recipient_session_id, recipient_worktree_key, audience, kind,
	       requirement_ref, version_ref, capability, COALESCE(action_page_id::text, ''),
	       hop_count, COALESCE(delegation_root_id::text, ''),
	       decision_id, body_markdown, content_sha256, created_at
	FROM task_messages`

func scanTaskMessage(row actionPageScanner) (TaskMessage, error) {
	var m TaskMessage
	err := row.Scan(
		&m.ID, &m.TaskID, &m.ParentID, &m.IdempotencyKey,
		&m.AuthorActorID, &m.AuthorKind, &m.AuthorAgent, &m.AuthorSession,
		&m.RecipientActorID, &m.RecipientSessionID, &m.RecipientWorktreeKey, &m.Audience, &m.Kind,
		&m.RequirementRef, &m.VersionRef, &m.Capability, &m.ActionPageID,
		&m.HopCount, &m.DelegationRootID,
		&m.DecisionID, &m.BodyMarkdown, &m.ContentSHA256, &m.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TaskMessage{}, ErrNotFound
		}
		return TaskMessage{}, err
	}
	if m.Audience == "" {
		m.Audience = AudienceTeam
	}
	return m, nil
}

func insertTaskMessageTx(ctx context.Context, tx pgx.Tx, msg TaskMessage) error {
	var parentID any
	if msg.ParentID != "" {
		parentID = msg.ParentID
	}
	var actionPageID any
	if msg.ActionPageID != "" {
		actionPageID = msg.ActionPageID
	}
	var delegationRootID any
	if msg.DelegationRootID != "" {
		delegationRootID = msg.DelegationRootID
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO task_messages (
			id, task_id, parent_id, idempotency_key,
			author_actor_id, author_kind, author_agent, author_session,
			recipient_actor_id, recipient_session_id, recipient_worktree_key, audience, kind,
			requirement_ref, version_ref, capability, action_page_id,
			hop_count, delegation_root_id,
			decision_id, body_markdown, content_sha256, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)`,
		msg.ID, msg.TaskID, parentID, msg.IdempotencyKey,
		msg.AuthorActorID, msg.AuthorKind, msg.AuthorAgent, msg.AuthorSession,
		msg.RecipientActorID, msg.RecipientSessionID, msg.RecipientWorktreeKey, msg.Audience, msg.Kind,
		msg.RequirementRef, msg.VersionRef, msg.Capability, actionPageID,
		msg.HopCount, delegationRootID,
		msg.DecisionID, msg.BodyMarkdown, msg.ContentSHA256, msg.CreatedAt,
	)
	return err
}

func (s *PGStore) PostTaskMessage(ctx context.Context, msg TaskMessage, ev *contracts.Event) (TaskMessage, bool, error) {
	if err := msg.Normalize(); err != nil {
		return TaskMessage{}, false, err
	}
	if err := msg.Validate(); err != nil {
		return TaskMessage{}, false, err
	}
	msg.ContentSHA256 = msg.ComputeContentSHA256()
	if msg.ID == "" {
		msg.ID = uuid.NewString()
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now().UTC()
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TaskMessage{}, false, err
	}
	defer tx.Rollback(ctx)

	if msg.IdempotencyKey != "" {
		row := tx.QueryRow(ctx, taskMessageSelectColumns+` WHERE author_actor_id = $1 AND idempotency_key = $2`, msg.AuthorActorID, msg.IdempotencyKey)
		existing, lookupErr := scanTaskMessage(row)
		if lookupErr == nil {
			if existing.ContentSHA256 != msg.ContentSHA256 {
				return TaskMessage{}, false, ErrConflict
			}
			return existing, false, nil
		}
		if !errors.Is(lookupErr, ErrNotFound) {
			return TaskMessage{}, false, lookupErr
		}
	}

	if msg.Kind == TaskMessageKindConsult {
		if !isConsultTargetDistinct(msg) {
			return TaskMessage{}, false, ErrConsultSelf
		}
		msg.HopCount = 1
		msg.DelegationRootID = ""
	}

	if msg.ParentID != "" {
		if msg.AuthorKind == TaskMessageAuthorAgent && isPeerTurnKind(msg.Kind) {
			turnLockKey := "task_mail_turns:" + msg.TaskID
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, turnLockKey); err != nil {
				return TaskMessage{}, false, err
			}
		}
		var parentTaskID string
		if err := tx.QueryRow(ctx, `SELECT task_id::text FROM task_messages WHERE id = $1`, msg.ParentID).Scan(&parentTaskID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return TaskMessage{}, false, ErrNotFound
			}
			return TaskMessage{}, false, err
		}
		if parentTaskID != msg.TaskID {
			return TaskMessage{}, false, ErrNotFound
		}
		if msg.AuthorKind == TaskMessageAuthorAgent && isPeerTurnKind(msg.Kind) {
			turnRows, tErr := tx.Query(ctx, `
				WITH RECURSIVE anc AS (
					SELECT id, parent_id, author_kind, kind, 1 AS depth
					FROM task_messages
					WHERE id = $1
					UNION ALL
					SELECT m.id, m.parent_id, m.author_kind, m.kind, anc.depth + 1
					FROM task_messages m
					JOIN anc ON m.id = anc.parent_id
					WHERE anc.depth < 64
				)
				SELECT author_kind, kind FROM anc ORDER BY depth ASC`, msg.ParentID)
			if tErr != nil {
				return TaskMessage{}, false, tErr
			}
			consecutiveAgentTurns := 0
			for turnRows.Next() {
				var aAuthorKind, aKind string
				if scanErr := turnRows.Scan(&aAuthorKind, &aKind); scanErr != nil {
					turnRows.Close()
					return TaskMessage{}, false, scanErr
				}
				if aAuthorKind == TaskMessageAuthorHuman || aAuthorKind == TaskMessageAuthorSystem {
					break
				}
				if aAuthorKind == TaskMessageAuthorAgent && isPeerTurnKind(aKind) {
					consecutiveAgentTurns++
				}
			}
			turnRows.Close()
			if err := turnRows.Err(); err != nil {
				return TaskMessage{}, false, err
			}
			if consecutiveAgentTurns >= MaxPeerConsultTurns {
				return TaskMessage{}, false, ErrPeerConsultTurnLimit
			}
		}
		if msg.Kind == TaskMessageKindConsult {
			// Обходим всю цепочку предков по parent_id (даже через промежуточные reply/question/status_note),
			// чтобы исключить обход max_hops=2 и циклов через не-consult промежуточное сообщение.
			rows, qErr := tx.Query(ctx, `
				WITH RECURSIVE anc AS (
					SELECT id, parent_id, kind, hop_count, COALESCE(delegation_root_id::text, '') AS root_id,
					       author_actor_id, COALESCE(recipient_actor_id, '') AS recipient_actor_id, author_session, recipient_session_id, 1 AS depth
					FROM task_messages
					WHERE id = $1
					UNION ALL
					SELECT m.id, m.parent_id, m.kind, m.hop_count, COALESCE(m.delegation_root_id::text, '') AS root_id,
					       m.author_actor_id, COALESCE(m.recipient_actor_id, '') AS recipient_actor_id, m.author_session, m.recipient_session_id, anc.depth + 1
					FROM task_messages m
					JOIN anc ON m.id = anc.parent_id
					WHERE anc.depth < 64
				)
				SELECT id::text, kind, hop_count, root_id, author_actor_id, recipient_actor_id, author_session, recipient_session_id
				FROM anc`, msg.ParentID)
			if qErr != nil {
				return TaskMessage{}, false, qErr
			}
			consultAncestors := 0
			topConsultID := ""
			topConsultRoot := ""
			cycleDetected := false
			for rows.Next() {
				var aID, aKind, aRoot, aAuthor, aRecipient, aAuthorSess, aRecipSess string
				var aHop int
				if scanErr := rows.Scan(&aID, &aKind, &aHop, &aRoot, &aAuthor, &aRecipient, &aAuthorSess, &aRecipSess); scanErr != nil {
					rows.Close()
					return TaskMessage{}, false, scanErr
				}
				if aKind == TaskMessageKindConsult {
					consultAncestors++
					topConsultID = aID
					if aRoot != "" {
						topConsultRoot = aRoot
					}
					if msg.RecipientSessionID != "" {
						if aAuthorSess == msg.RecipientSessionID || aRecipSess == msg.RecipientSessionID {
							cycleDetected = true
						} else if msg.RecipientActorID != "" && msg.RecipientActorID != msg.AuthorActorID &&
							((aAuthorSess == "" && aAuthor == msg.RecipientActorID) ||
								(aRecipSess == "" && aRecipient == msg.RecipientActorID)) {
							cycleDetected = true
						}
					} else if aAuthor == msg.RecipientActorID || aRecipient == msg.RecipientActorID {
						cycleDetected = true
					}
				}
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return TaskMessage{}, false, err
			}
			if consultAncestors > 0 {
				msg.HopCount = consultAncestors + 1
				if msg.HopCount > MaxConsultHops {
					return TaskMessage{}, false, ErrConsultHopLimit
				}
				rootID := topConsultRoot
				if rootID == "" {
					rootID = topConsultID
				}
				msg.DelegationRootID = rootID
				if cycleDetected {
					return TaskMessage{}, false, ErrConsultCycle
				}
				var chainCycle bool
				if msg.RecipientSessionID != "" {
					if err := tx.QueryRow(ctx, `
						SELECT EXISTS (
							SELECT 1 FROM task_messages
							WHERE kind = 'consult'
							  AND (id = $1 OR delegation_root_id = $1)
							  AND (
								author_session = $2 OR recipient_session_id = $2
								OR ($3 <> '' AND $3 <> $4 AND (
									(author_session = '' AND author_actor_id = $3)
									OR (recipient_session_id = '' AND recipient_actor_id = $3)
								))
							  )
						)`, rootID, msg.RecipientSessionID, msg.RecipientActorID, msg.AuthorActorID,
					).Scan(&chainCycle); err != nil {
						return TaskMessage{}, false, err
					}
				} else {
					if err := tx.QueryRow(ctx, `
						SELECT EXISTS (
							SELECT 1 FROM task_messages
							WHERE kind = 'consult'
							  AND (id = $1 OR delegation_root_id = $1)
							  AND (author_actor_id = $2 OR recipient_actor_id = $2)
						)`, rootID, msg.RecipientActorID,
					).Scan(&chainCycle); err != nil {
						return TaskMessage{}, false, err
					}
				}
				if chainCycle {
					return TaskMessage{}, false, ErrConsultCycle
				}
			}
		}
	}

	if msg.AuthorKind == TaskMessageAuthorAgent {
		// Сериализуем проверку идемпотентности и квоты по (author, recipient) на транзакционном advisory lock (64-bit).
		lockKey := "task_mail_quota:" + msg.AuthorActorID + "\x00" + msg.RecipientActorID
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
			return TaskMessage{}, false, err
		}
		// Повторяем проверку IdempotencyKey уже под lock, чтобы исключить TOCTOU на границе 19/20.
		if msg.IdempotencyKey != "" {
			row := tx.QueryRow(ctx, taskMessageSelectColumns+` WHERE author_actor_id = $1 AND idempotency_key = $2`, msg.AuthorActorID, msg.IdempotencyKey)
			existing, lookupErr := scanTaskMessage(row)
			if lookupErr == nil {
				if existing.ContentSHA256 != msg.ContentSHA256 {
					return TaskMessage{}, false, ErrConflict
				}
				return existing, false, nil
			}
			if !errors.Is(lookupErr, ErrNotFound) {
				return TaskMessage{}, false, lookupErr
			}
		}
		if msg.Kind == TaskMessageKindConsult {
			var consultCount int
			cutoff := time.Now().UTC().Add(-1 * time.Hour)
			if err := tx.QueryRow(ctx, `
				SELECT COUNT(*) FROM task_messages
				WHERE author_kind = 'agent'
				  AND kind = 'consult'
				  AND author_actor_id = $1
				  AND recipient_actor_id IS NOT DISTINCT FROM NULLIF($2, '')
				  AND created_at >= $3`,
				msg.AuthorActorID, msg.RecipientActorID, cutoff,
			).Scan(&consultCount); err != nil {
				return TaskMessage{}, false, err
			}
			if consultCount >= DefaultAgentConsultHourlyQuota {
				return TaskMessage{}, false, ErrConsultQuotaExceeded
			}
		}
		if msg.Kind != TaskMessageKindStatusNote {
			var recentCount int
			cutoff := time.Now().UTC().Add(-1 * time.Hour)
			if err := tx.QueryRow(ctx, `
				SELECT COUNT(*) FROM task_messages
				WHERE author_kind = 'agent'
				  AND kind <> 'status_note'
				  AND author_actor_id = $1
				  AND recipient_actor_id IS NOT DISTINCT FROM NULLIF($2, '')
				  AND created_at >= $3`,
				msg.AuthorActorID, msg.RecipientActorID, cutoff,
			).Scan(&recentCount); err != nil {
				return TaskMessage{}, false, err
			}
			if recentCount >= DefaultAgentMailHourlyQuota {
				return TaskMessage{}, false, ErrRateLimited
			}
		}
	}

	if err := insertTaskMessageTx(ctx, tx, msg); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			if pgErr.Code == "23505" {
				// Закрываем aborted-транзакцию до чтения из пула, чтобы избежать deadlock при MaxConns=1.
				_ = tx.Rollback(ctx)
				if msg.IdempotencyKey != "" {
					existing, lookupErr := s.getTaskMessageByIdempotency(ctx, msg.AuthorActorID, msg.IdempotencyKey)
					if lookupErr == nil {
						if existing.ContentSHA256 != msg.ContentSHA256 {
							return TaskMessage{}, false, ErrConflict
						}
						return existing, false, nil
					}
				}
				return TaskMessage{}, false, ErrConflict
			}
			if pgErr.Code == "23503" {
				return TaskMessage{}, false, ErrNotFound
			}
		}
		return TaskMessage{}, false, err
	}

	if ev != nil {
		evCopy := *ev
		if evCopy.EntityID == "" {
			evCopy.EntityID = msg.ID
		}
		if evCopy.Payload == nil {
			evCopy.Payload = map[string]any{}
		}
		evCopy.Payload["message_id"] = msg.ID
		if msg.HopCount > 0 {
			evCopy.Payload["hop_count"] = msg.HopCount
		}
		if msg.DelegationRootID != "" {
			evCopy.Payload["delegation_root_id"] = msg.DelegationRootID
		}
		if _, err := s.appendEventTx(ctx, tx, evCopy, ""); err != nil {
			return TaskMessage{}, false, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return TaskMessage{}, false, err
	}
	stored, err := s.GetTaskMessage(ctx, msg.ID)
	if err != nil {
		return TaskMessage{}, false, err
	}
	return stored, true, nil
}

func (s *PGStore) getTaskMessageByIdempotency(ctx context.Context, authorID, key string) (TaskMessage, error) {
	row := s.pool.QueryRow(ctx, taskMessageSelectColumns+` WHERE author_actor_id = $1 AND idempotency_key = $2`, authorID, key)
	return scanTaskMessage(row)
}

func (s *PGStore) SetTaskMessageActionPage(ctx context.Context, messageID, actionPageID string) error {
	parsedMsg, err := uuid.Parse(strings.TrimSpace(messageID))
	if err != nil {
		return ErrTaskMessageInput
	}
	parsedPage, err := uuid.Parse(strings.TrimSpace(actionPageID))
	if err != nil {
		return ErrTaskMessageInput
	}
	tag, err := s.pool.Exec(ctx, `UPDATE task_messages SET action_page_id = $2 WHERE id = $1`, parsedMsg.String(), parsedPage.String())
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

func (s *PGStore) GetTaskMessage(ctx context.Context, id string) (TaskMessage, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return TaskMessage{}, ErrNotFound
	}
	row := s.pool.QueryRow(ctx, taskMessageSelectColumns+` WHERE id = $1`, parsed.String())
	return scanTaskMessage(row)
}

func (s *PGStore) ListTaskMessages(ctx context.Context, filter TaskMessageFilter) ([]TaskMessage, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	var conds []string
	var args []any
	hasTask := false
	if taskID := strings.TrimSpace(filter.TaskID); taskID != "" {
		parsed, err := uuid.Parse(taskID)
		if err != nil {
			return []TaskMessage{}, nil
		}
		hasTask = true
		args = append(args, parsed.String())
		conds = append(conds, fmt.Sprintf("task_id = $%d", len(args)))
	}
	if recipient := strings.TrimSpace(filter.RecipientActorID); recipient != "" {
		args = append(args, recipient)
		conds = append(conds, fmt.Sprintf("recipient_actor_id = $%d", len(args)))
	}
	if author := strings.TrimSpace(filter.AuthorActorID); author != "" {
		args = append(args, author)
		conds = append(conds, fmt.Sprintf("author_actor_id = $%d", len(args)))
	}
	if kind := strings.TrimSpace(filter.Kind); kind != "" {
		args = append(args, kind)
		conds = append(conds, fmt.Sprintf("kind = $%d", len(args)))
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		args = append(args, strings.ToLower(q))
		qi := len(args)
		conds = append(conds, fmt.Sprintf(`(
			STRPOS(LOWER(body_markdown), $%d) > 0
			OR STRPOS(LOWER(requirement_ref), $%d) > 0
			OR EXISTS (
				SELECT 1 FROM tasks t WHERE t.id = task_messages.task_id
				  AND (STRPOS(LOWER(t.ticket_key), $%d) > 0 OR STRPOS(LOWER(t.title), $%d) > 0)
			)
		)`, qi, qi, qi, qi))
	}
	viewerID := strings.TrimSpace(filter.ViewerActorID)
	if filter.EnforceACL && viewerID == "" && !filter.ViewerIsAdmin {
		return []TaskMessage{}, nil
	}
	if viewerID != "" && !filter.ViewerIsAdmin {
		args = append(args, viewerID)
		v := len(args)
		conds = append(conds, fmt.Sprintf(`(
			audience = 'team'
			OR author_actor_id = $%d
			OR recipient_actor_id = $%d
			OR EXISTS (
				SELECT 1 FROM tasks t WHERE t.id = task_messages.task_id AND (t.created_by = $%d OR t.assignee_actor_id = $%d)
			)
			OR EXISTS (
				SELECT 1 FROM task_workflows w WHERE w.task_id = task_messages.task_id AND (
					w.record->'pending'->>'reviewer' = $%d
					OR EXISTS (
						SELECT 1 FROM jsonb_each(COALESCE(NULLIF(w.record->'assignments', 'null'::jsonb), '{}'::jsonb)) a
						WHERE a.value->>'assignee' = $%d
					)
				)
			)
			OR (action_page_id IS NOT NULL AND EXISTS (
				SELECT 1 FROM action_pages ap WHERE ap.id = task_messages.action_page_id AND (ap.created_by = $%d OR ap.recipient_actor_id = $%d)
			))
		)`, v, v, v, v, v, v, v, v))
	}
	query := taskMessageSelectColumns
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

	out := []TaskMessage{}
	for rows.Next() {
		m, err := scanTaskMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Для чтения конкретного треда возвращаем последние limit сообщений в хронологическом порядке (ASC).
	if hasTask {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, nil
}

func (s *PGStore) UpsertCapabilityMaintainer(ctx context.Context, capability, reviewerActorID string) (CapabilityMaintainer, error) {
	capability = strings.TrimSpace(capability)
	reviewerActorID = strings.TrimSpace(reviewerActorID)
	if !IsValidCapabilityName(capability) || reviewerActorID == "" {
		return CapabilityMaintainer{}, ErrTaskMessageInput
	}
	now := time.Now().UTC()
	var rec CapabilityMaintainer
	err := s.pool.QueryRow(ctx, `
		INSERT INTO capability_maintainers (repo_name, capability, reviewer_actor_id, updated_at)
		VALUES ('', $1, $2, $3)
		ON CONFLICT (repo_name, capability) DO UPDATE
		SET reviewer_actor_id = EXCLUDED.reviewer_actor_id, updated_at = EXCLUDED.updated_at
		RETURNING capability, reviewer_actor_id, updated_at`,
		capability, reviewerActorID, now,
	).Scan(&rec.Capability, &rec.ReviewerActorID, &rec.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return CapabilityMaintainer{}, ErrNotFound
		}
		return CapabilityMaintainer{}, err
	}
	return rec, nil
}

func (s *PGStore) DeleteCapabilityMaintainer(ctx context.Context, capability string) (bool, error) {
	capability = strings.TrimSpace(capability)
	if !IsValidCapabilityName(capability) {
		return false, ErrTaskMessageInput
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM capability_maintainers WHERE repo_name = '' AND capability = $1`, capability)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *PGStore) GetCapabilityMaintainer(ctx context.Context, capability string) (CapabilityMaintainer, error) {
	capability = strings.TrimSpace(capability)
	if capability == "" {
		return CapabilityMaintainer{}, ErrNotFound
	}
	var rec CapabilityMaintainer
	err := s.pool.QueryRow(ctx, `
		SELECT capability, reviewer_actor_id, updated_at
		FROM capability_maintainers
		WHERE repo_name = '' AND capability = $1`, capability,
	).Scan(&rec.Capability, &rec.ReviewerActorID, &rec.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CapabilityMaintainer{}, ErrNotFound
		}
		return CapabilityMaintainer{}, err
	}
	return rec, nil
}

func (s *PGStore) ListCapabilityMaintainers(ctx context.Context) ([]CapabilityMaintainer, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT capability, reviewer_actor_id, updated_at
		FROM capability_maintainers
		WHERE repo_name = ''
		ORDER BY capability ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CapabilityMaintainer{}
	for rows.Next() {
		var rec CapabilityMaintainer
		if err := rows.Scan(&rec.Capability, &rec.ReviewerActorID, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
