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
	"github.com/sdd-harness/sdd-harness/internal/store/dbgen"
)

const taskMessageSelectColumns = `
	SELECT id::text, task_id::text, COALESCE(parent_id::text, ''), idempotency_key,
	       author_actor_id, author_kind, author_agent, author_session,
	       from_address, to_address, recipient_kind,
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
		&m.FromAddress, &m.ToAddress, &m.RecipientKind,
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
	m.EnsureAddresses()
	return m, nil
}

func taskMessageFromDB(row dbgen.TaskMessage) TaskMessage {
	m := TaskMessage{
		ID:                   row.ID.String(),
		TaskID:               row.TaskID.String(),
		IdempotencyKey:       row.IdempotencyKey,
		AuthorActorID:        row.AuthorActorID,
		AuthorKind:           row.AuthorKind,
		AuthorAgent:          row.AuthorAgent,
		AuthorSession:        row.AuthorSession,
		FromAddress:          row.FromAddress,
		ToAddress:            row.ToAddress,
		RecipientKind:        row.RecipientKind,
		RecipientSessionID:   row.RecipientSessionID,
		RecipientWorktreeKey: row.RecipientWorktreeKey,
		Audience:             row.Audience,
		Kind:                 row.Kind,
		RequirementRef:       row.RequirementRef,
		VersionRef:           row.VersionRef,
		Capability:           row.Capability,
		HopCount:             int(row.HopCount),
		DecisionID:           row.DecisionID,
		BodyMarkdown:         row.BodyMarkdown,
		ContentSHA256:        row.ContentSha256,
		CreatedAt:            row.CreatedAt,
	}
	if row.ParentID != nil {
		m.ParentID = row.ParentID.String()
	}
	if row.RecipientActorID != nil {
		m.RecipientActorID = *row.RecipientActorID
	}
	if row.ActionPageID != nil {
		m.ActionPageID = row.ActionPageID.String()
	}
	if row.DelegationRootID != nil {
		m.DelegationRootID = row.DelegationRootID.String()
	}
	if m.Audience == "" {
		m.Audience = AudienceTeam
	}
	m.EnsureAddresses()
	return m
}

func taskMailQuotaLockKey(authorActorID, recipientActorID string) string {
	author := strings.ReplaceAll(authorActorID, "\x00", "")
	recipient := strings.ReplaceAll(recipientActorID, "\x00", "")
	return fmt.Sprintf("task_mail_quota:%d:%s:%d:%s", len(author), author, len(recipient), recipient)
}

func parseOptionalUUID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	parsed, err := uuid.Parse(raw)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func insertTaskMessageTx(ctx context.Context, qtx *dbgen.Queries, msg TaskMessage) error {
	msgUUID, err := uuid.Parse(msg.ID)
	if err != nil {
		return ErrTaskMessageInput
	}
	taskUUID, err := uuid.Parse(msg.TaskID)
	if err != nil {
		return ErrNotFound
	}
	parentUUID, err := parseOptionalUUID(msg.ParentID)
	if err != nil {
		return ErrNotFound
	}
	actionPageUUID, err := parseOptionalUUID(msg.ActionPageID)
	if err != nil {
		return ErrNotFound
	}
	delegationRootUUID, err := parseOptionalUUID(msg.DelegationRootID)
	if err != nil {
		return ErrNotFound
	}
	var recipientPtr *string
	if msg.RecipientActorID != "" {
		r := msg.RecipientActorID
		recipientPtr = &r
	}
	return qtx.InsertTaskMessage(ctx, dbgen.InsertTaskMessageParams{
		ID:                   msgUUID,
		TaskID:               taskUUID,
		ParentID:             parentUUID,
		IdempotencyKey:       msg.IdempotencyKey,
		AuthorActorID:        msg.AuthorActorID,
		AuthorKind:           msg.AuthorKind,
		AuthorAgent:          msg.AuthorAgent,
		AuthorSession:        msg.AuthorSession,
		FromAddress:          msg.FromAddress,
		ToAddress:            msg.ToAddress,
		RecipientKind:        msg.RecipientKind,
		RecipientActorID:     recipientPtr,
		RecipientSessionID:   msg.RecipientSessionID,
		RecipientWorktreeKey: msg.RecipientWorktreeKey,
		Audience:             msg.Audience,
		Kind:                 msg.Kind,
		RequirementRef:       msg.RequirementRef,
		VersionRef:           msg.VersionRef,
		Capability:           msg.Capability,
		ActionPageID:         actionPageUUID,
		HopCount:             int32(msg.HopCount),
		DelegationRootID:     delegationRootUUID,
		DecisionID:           msg.DecisionID,
		BodyMarkdown:         msg.BodyMarkdown,
		ContentSha256:        msg.ContentSHA256,
		CreatedAt:            msg.CreatedAt,
	})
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
	qtx := s.q.WithTx(tx)

	if msg.IdempotencyKey != "" {
		existingRow, lookupErr := qtx.GetTaskMessageByIdempotency(ctx, dbgen.GetTaskMessageByIdempotencyParams{
			AuthorActorID:  msg.AuthorActorID,
			IdempotencyKey: msg.IdempotencyKey,
		})
		if lookupErr == nil {
			existing := taskMessageFromDB(existingRow)
			if existing.ContentSHA256 != msg.ContentSHA256 {
				return TaskMessage{}, false, ErrConflict
			}
			return existing, false, nil
		}
		if !errors.Is(lookupErr, pgx.ErrNoRows) {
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
		parentUUID, err := uuid.Parse(msg.ParentID)
		if err != nil {
			return TaskMessage{}, false, ErrNotFound
		}
		parentInfo, err := qtx.GetTaskMessageParentInfo(ctx, parentUUID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return TaskMessage{}, false, ErrNotFound
			}
			return TaskMessage{}, false, err
		}
		if parentInfo.TaskID.String() != msg.TaskID {
			return TaskMessage{}, false, ErrNotFound
		}
		if msg.AuthorKind == TaskMessageAuthorAgent && isPeerTurnKind(msg.Kind) {
			turnRows, tErr := qtx.ListTaskMessageTurnAncestors(ctx, parentUUID)
			if tErr != nil {
				return TaskMessage{}, false, tErr
			}
			consecutiveAgentTurns := 0
			for _, anc := range turnRows {
				if anc.AuthorKind == TaskMessageAuthorHuman || anc.AuthorKind == TaskMessageAuthorSystem {
					break
				}
				if anc.AuthorKind == TaskMessageAuthorAgent && isPeerTurnKind(anc.Kind) {
					consecutiveAgentTurns++
				}
			}
			if consecutiveAgentTurns >= MaxPeerConsultTurns {
				return TaskMessage{}, false, ErrPeerConsultTurnLimit
			}
		}
		if msg.Kind == TaskMessageKindConsult {
			// Обходим всю цепочку предков по parent_id (даже через промежуточные reply/question/status_note),
			// чтобы исключить обход max_hops=2 и циклов через не-consult промежуточное сообщение.
			ancRows, qErr := qtx.ListTaskMessageConsultAncestors(ctx, parentUUID)
			if qErr != nil {
				return TaskMessage{}, false, qErr
			}
			consultAncestors := 0
			topConsultID := ""
			topConsultRoot := ""
			cycleDetected := false
			for _, anc := range ancRows {
				if anc.Kind == TaskMessageKindConsult {
					consultAncestors++
					topConsultID = anc.ID.String()
					if anc.DelegationRootID != nil {
						topConsultRoot = anc.DelegationRootID.String()
					}
					if msg.RecipientSessionID != "" {
						if anc.AuthorSession == msg.RecipientSessionID || anc.RecipientSessionID == msg.RecipientSessionID {
							cycleDetected = true
						} else if msg.RecipientActorID != "" && msg.RecipientActorID != msg.AuthorActorID &&
							((anc.AuthorSession == "" && anc.AuthorActorID == msg.RecipientActorID) ||
								(anc.RecipientSessionID == "" && anc.RecipientActorID == msg.RecipientActorID)) {
							cycleDetected = true
						}
					} else if anc.AuthorActorID == msg.RecipientActorID || anc.RecipientActorID == msg.RecipientActorID {
						cycleDetected = true
					}
				}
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
				rootUUID, err := uuid.Parse(rootID)
				if err != nil {
					return TaskMessage{}, false, err
				}
				var chainCycle bool
				if msg.RecipientSessionID != "" {
					chainCycle, err = qtx.HasConsultChainCycleBySession(ctx, dbgen.HasConsultChainCycleBySessionParams{
						ID:            rootUUID,
						AuthorSession: msg.RecipientSessionID,
						Column3:       msg.RecipientActorID,
						Column4:       msg.AuthorActorID,
					})
					if err != nil {
						return TaskMessage{}, false, err
					}
				} else {
					chainCycle, err = qtx.HasConsultChainCycleByActor(ctx, dbgen.HasConsultChainCycleByActorParams{
						ID:            rootUUID,
						AuthorActorID: msg.RecipientActorID,
					})
					if err != nil {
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
		lockKey := taskMailQuotaLockKey(msg.AuthorActorID, msg.RecipientActorID)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
			return TaskMessage{}, false, err
		}
		// Повторяем проверку IdempotencyKey уже под lock, чтобы исключить TOCTOU на границе 19/20.
		if msg.IdempotencyKey != "" {
			existingRow, lookupErr := qtx.GetTaskMessageByIdempotency(ctx, dbgen.GetTaskMessageByIdempotencyParams{
				AuthorActorID:  msg.AuthorActorID,
				IdempotencyKey: msg.IdempotencyKey,
			})
			if lookupErr == nil {
				existing := taskMessageFromDB(existingRow)
				if existing.ContentSHA256 != msg.ContentSHA256 {
					return TaskMessage{}, false, ErrConflict
				}
				return existing, false, nil
			}
			if !errors.Is(lookupErr, pgx.ErrNoRows) {
				return TaskMessage{}, false, lookupErr
			}
		}
		var recipientPtr *string
		if msg.RecipientActorID != "" {
			r := msg.RecipientActorID
			recipientPtr = &r
		}
		if msg.Kind == TaskMessageKindConsult {
			cutoff := time.Now().UTC().Add(-1 * time.Hour)
			consultCount, err := qtx.CountRecentAgentConsultMessages(ctx, dbgen.CountRecentAgentConsultMessagesParams{
				AuthorActorID:    msg.AuthorActorID,
				RecipientActorID: recipientPtr,
				CreatedAt:        cutoff,
			})
			if err != nil {
				return TaskMessage{}, false, err
			}
			if int(consultCount) >= DefaultAgentConsultHourlyQuota {
				return TaskMessage{}, false, ErrConsultQuotaExceeded
			}
		}
		if msg.Kind != TaskMessageKindStatusNote {
			cutoff := time.Now().UTC().Add(-1 * time.Hour)
			recentCount, err := qtx.CountRecentAgentMailMessages(ctx, dbgen.CountRecentAgentMailMessagesParams{
				AuthorActorID:    msg.AuthorActorID,
				RecipientActorID: recipientPtr,
				CreatedAt:        cutoff,
			})
			if err != nil {
				return TaskMessage{}, false, err
			}
			if int(recentCount) >= DefaultAgentMailHourlyQuota {
				return TaskMessage{}, false, ErrRateLimited
			}
		}
	}

	if err := insertTaskMessageTx(ctx, qtx, msg); err != nil {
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
	row, err := s.q.GetTaskMessageByIdempotency(ctx, dbgen.GetTaskMessageByIdempotencyParams{
		AuthorActorID:  authorID,
		IdempotencyKey: key,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TaskMessage{}, ErrNotFound
		}
		return TaskMessage{}, err
	}
	return taskMessageFromDB(row), nil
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
	affected, err := s.q.SetTaskMessageActionPage(ctx, dbgen.SetTaskMessageActionPageParams{
		ID:           parsedMsg,
		ActionPageID: &parsedPage,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return ErrNotFound
		}
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PGStore) GetTaskMessage(ctx context.Context, id string) (TaskMessage, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return TaskMessage{}, ErrNotFound
	}
	row, err := s.q.GetTaskMessageByID(ctx, parsed)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TaskMessage{}, ErrNotFound
		}
		return TaskMessage{}, err
	}
	return taskMessageFromDB(row), nil
}

// ListTaskMessages осознанно остается на параметризованном pgx:
// запрос динамически собирает опциональные фильтры, STRPOS-поиск по task_messages/tasks
// и условный ACL-подзапрос по tasks/task_workflows/action_pages/jsonb_each.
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
	if len(filter.TaskIDs) > 0 {
		validIDs := make([]string, 0, len(filter.TaskIDs))
		for _, rawID := range filter.TaskIDs {
			if parsed, err := uuid.Parse(strings.TrimSpace(rawID)); err == nil {
				validIDs = append(validIDs, parsed.String())
			}
		}
		if len(validIDs) == 0 {
			return []TaskMessage{}, nil
		}
		args = append(args, validIDs)
		conds = append(conds, fmt.Sprintf("task_id = ANY($%d::uuid[])", len(args)))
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
	row, err := s.q.UpsertCapabilityMaintainer(ctx, dbgen.UpsertCapabilityMaintainerParams{
		Capability:      capability,
		ReviewerActorID: reviewerActorID,
		UpdatedAt:       time.Now().UTC(),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return CapabilityMaintainer{}, ErrNotFound
		}
		return CapabilityMaintainer{}, err
	}
	return CapabilityMaintainer{
		Capability:      row.Capability,
		ReviewerActorID: row.ReviewerActorID,
		UpdatedAt:       row.UpdatedAt,
	}, nil
}

func (s *PGStore) DeleteCapabilityMaintainer(ctx context.Context, capability string) (bool, error) {
	capability = strings.TrimSpace(capability)
	if !IsValidCapabilityName(capability) {
		return false, ErrTaskMessageInput
	}
	affected, err := s.q.DeleteCapabilityMaintainer(ctx, capability)
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (s *PGStore) GetCapabilityMaintainer(ctx context.Context, capability string) (CapabilityMaintainer, error) {
	capability = strings.TrimSpace(capability)
	if capability == "" {
		return CapabilityMaintainer{}, ErrNotFound
	}
	row, err := s.q.GetCapabilityMaintainer(ctx, capability)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CapabilityMaintainer{}, ErrNotFound
		}
		return CapabilityMaintainer{}, err
	}
	return CapabilityMaintainer{
		Capability:      row.Capability,
		ReviewerActorID: row.ReviewerActorID,
		UpdatedAt:       row.UpdatedAt,
	}, nil
}

func (s *PGStore) ListCapabilityMaintainers(ctx context.Context) ([]CapabilityMaintainer, error) {
	rows, err := s.q.ListCapabilityMaintainers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CapabilityMaintainer, 0, len(rows))
	for _, row := range rows {
		out = append(out, CapabilityMaintainer{
			Capability:      row.Capability,
			ReviewerActorID: row.ReviewerActorID,
			UpdatedAt:       row.UpdatedAt,
		})
	}
	return out, nil
}
