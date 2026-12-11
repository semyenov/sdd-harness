package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store/dbgen"
)

func (s *PGStore) CreateActionPage(ctx context.Context, page ActionPage) (ActionPage, bool, error) {
	if err := page.Normalize(); err != nil {
		return ActionPage{}, false, err
	}
	if err := page.Validate(); err != nil {
		return ActionPage{}, false, err
	}

	var parsedParent uuid.UUID
	hasParent := false
	if page.ParentMessageID != "" {
		if page.TaskID == "" {
			return ActionPage{}, false, ErrNotFound
		}
		var err error
		parsedParent, err = uuid.Parse(page.ParentMessageID)
		if err != nil {
			return ActionPage{}, false, ErrNotFound
		}
		hasParent = true
	}
	if page.ID == "" {
		page.ID = uuid.NewString()
	}
	pageUUID, err := uuid.Parse(page.ID)
	if err != nil {
		return ActionPage{}, false, ErrActionPageInput
	}
	if page.CreatedAt.IsZero() {
		page.CreatedAt = s.nowUTC()
	}
	page.Status = ActionPageStatusOpen

	optionsJSON, err := json.Marshal(page.Options)
	if err != nil {
		return ActionPage{}, false, err
	}
	sources := page.Sources
	if sources == nil {
		sources = []SourceReference{}
	}
	sourcesJSON, err := json.Marshal(sources)
	if err != nil {
		return ActionPage{}, false, err
	}

	var taskUUID *uuid.UUID
	if page.TaskID != "" {
		parsedTask, err := uuid.Parse(page.TaskID)
		if err != nil {
			return ActionPage{}, false, ErrNotFound
		}
		taskUUID = &parsedTask
	}
	var recipientPtr *string
	if page.RecipientActorID != "" {
		r := page.RecipientActorID
		recipientPtr = &r
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ActionPage{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	qtx := s.q.WithTx(tx)

	// Check parent message and inherit restricted audience before SHA-256 and idempotency checks.
	var parentMsgUUID *uuid.UUID
	if hasParent {
		parentInfo, err := qtx.GetTaskMessageParentInfo(ctx, parsedParent)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ActionPage{}, false, ErrNotFound
			}
			return ActionPage{}, false, err
		}
		if parentInfo.TaskID.String() != page.TaskID {
			return ActionPage{}, false, ErrNotFound
		}
		if parentInfo.Audience == AudienceRestricted {
			page.Audience = AudienceRestricted
		}
		parentMsgUUID = &parsedParent
	}
	page.ContentSHA256 = page.ComputeContentSHA256()

	if page.IdempotencyKey != "" {
		row, err := qtx.GetActionPageByIdempotency(ctx, dbgen.GetActionPageByIdempotencyParams{
			CreatedBy:      strings.TrimSpace(page.CreatedBy),
			IdempotencyKey: strings.TrimSpace(page.IdempotencyKey),
		})
		if err == nil {
			existing, mapErr := actionPageFromDB(row)
			if mapErr != nil {
				return ActionPage{}, false, mapErr
			}
			if existing.ContentSHA256 != page.ContentSHA256 {
				return ActionPage{}, false, ErrConflict
			}
			return existing, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return ActionPage{}, false, err
		}
	}

	if page.TargetID != "" {
		row, err := qtx.FindOpenActionPageByTarget(ctx, dbgen.FindOpenActionPageByTargetParams{
			Kind:     page.Kind,
			TargetID: page.TargetID,
		})
		if err == nil {
			existing, mapErr := actionPageFromDB(row)
			if mapErr != nil {
				return ActionPage{}, false, mapErr
			}
			return existing, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return ActionPage{}, false, err
		}
	}

	if page.Kind != ActionPageKindSignoff && taskUUID != nil && recipientPtr != nil {
		row, err := qtx.FindOpenActionPageByDedup(ctx, dbgen.FindOpenActionPageByDedupParams{
			CreatedBy:        page.CreatedBy,
			TaskID:           taskUUID,
			RecipientActorID: recipientPtr,
			VersionRef:       page.VersionRef,
			RequirementRef:   page.RequirementRef,
			Mode:             page.Mode,
		})
		if err == nil {
			existing, mapErr := actionPageFromDB(row)
			if mapErr != nil {
				return ActionPage{}, false, mapErr
			}
			return existing, false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return ActionPage{}, false, err
		}
	}

	err = qtx.InsertActionPage(ctx, dbgen.InsertActionPageParams{
		ID:               pageUUID,
		RepoName:         page.RepoName,
		IdempotencyKey:   page.IdempotencyKey,
		Kind:             page.Kind,
		GateLevel:        page.GateLevel,
		TargetID:         page.TargetID,
		TargetSha256:     page.TargetSHA256,
		TargetRevision:   page.TargetRevision,
		TaskID:           taskUUID,
		CreatedBy:        page.CreatedBy,
		CreatedByKind:    page.CreatedByKind,
		CreatedByAgent:   page.CreatedByAgent,
		CreatedBySession: page.CreatedBySession,
		RecipientActorID: recipientPtr,
		Audience:         page.Audience,
		RequirementRef:   page.RequirementRef,
		VersionRef:       page.VersionRef,
		Capability:       page.Capability,
		ParentMessageID:  parentMsgUUID,
		Title:            page.Title,
		Subtitle:         page.Subtitle,
		BodyMarkdown:     page.BodyMarkdown,
		Mode:             page.Mode,
		OptionsJson:      json.RawMessage(optionsJSON),
		SourcesJson:      json.RawMessage(sourcesJSON),
		AllowComment:     page.AllowComment,
		ContentSha256:    page.ContentSHA256,
		Status:           page.Status,
		CreatedAt:        page.CreatedAt,
	})
	if err != nil {
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
			if pgErr.Code == "23505" {
				// Roll back aborted tx before pool fallback lookups to avoid MaxConns=1 deadlock.
				_ = tx.Rollback(ctx)
				if page.IdempotencyKey != "" {
					existing, lookupErr := s.GetActionPageByIdempotency(ctx, page.CreatedBy, page.IdempotencyKey)
					if lookupErr == nil {
						if existing.ContentSHA256 != page.ContentSHA256 {
							return ActionPage{}, false, ErrConflict
						}
						return existing, false, nil
					}
				}
				if page.TargetID != "" {
					existing, lookupErr := s.findOpenActionPageByTarget(ctx, page.Kind, page.TargetID)
					if lookupErr == nil {
						return existing, false, nil
					}
				}
				if page.Kind != ActionPageKindSignoff && page.TaskID != "" && page.RecipientActorID != "" {
					existing, lookupErr := s.findOpenActionPageByDedup(ctx, page.CreatedBy, page.TaskID, page.RecipientActorID, page.VersionRef, page.RequirementRef, page.Mode)
					if lookupErr == nil {
						return existing, false, nil
					}
				}
				return ActionPage{}, false, ErrConflict
			}
			if pgErr.Code == "23503" {
				return ActionPage{}, false, ErrNotFound
			}
		}
		return ActionPage{}, false, err
	}
	if taskUUID != nil {
		if err := s.ensureHumanTaskSubscription(ctx, qtx, *taskUUID, page.CreatedBy); err != nil {
			return ActionPage{}, false, err
		}
		if recipientPtr != nil && *recipientPtr != "" && *recipientPtr != page.CreatedBy {
			if err := s.ensureHumanTaskSubscription(ctx, qtx, *taskUUID, *recipientPtr); err != nil {
				return ActionPage{}, false, err
			}
		}
	}
	row, err := qtx.GetActionPageByID(ctx, pageUUID)
	if err != nil {
		return ActionPage{}, false, err
	}
	stored, err := actionPageFromDB(row)
	if err != nil {
		return ActionPage{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ActionPage{}, false, err
	}
	return stored, true, nil
}

func (s *PGStore) findOpenActionPageByTarget(ctx context.Context, kind, targetID string) (ActionPage, error) {
	row, err := s.q.FindOpenActionPageByTarget(ctx, dbgen.FindOpenActionPageByTargetParams{
		Kind:     kind,
		TargetID: targetID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActionPage{}, ErrNotFound
		}
		return ActionPage{}, err
	}
	return actionPageFromDB(row)
}

func (s *PGStore) findOpenActionPageByDedup(ctx context.Context, createdBy, taskID, recipient, versionRef, reqRef, mode string) (ActionPage, error) {
	parsedTask, err := uuid.Parse(strings.TrimSpace(taskID))
	if err != nil {
		return ActionPage{}, ErrNotFound
	}
	row, err := s.q.FindOpenActionPageByDedup(ctx, dbgen.FindOpenActionPageByDedupParams{
		CreatedBy:        createdBy,
		TaskID:           &parsedTask,
		RecipientActorID: &recipient,
		VersionRef:       versionRef,
		RequirementRef:   reqRef,
		Mode:             mode,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActionPage{}, ErrNotFound
		}
		return ActionPage{}, err
	}
	return actionPageFromDB(row)
}

func (s *PGStore) GetActionPageByIdempotency(ctx context.Context, createdBy, key string) (ActionPage, error) {
	createdBy = strings.TrimSpace(createdBy)
	key = strings.TrimSpace(key)
	if createdBy == "" || key == "" {
		return ActionPage{}, ErrNotFound
	}
	row, err := s.q.GetActionPageByIdempotency(ctx, dbgen.GetActionPageByIdempotencyParams{
		CreatedBy:      createdBy,
		IdempotencyKey: key,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActionPage{}, ErrNotFound
		}
		return ActionPage{}, err
	}
	return actionPageFromDB(row)
}

func (s *PGStore) GetActionPage(ctx context.Context, id string) (ActionPage, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return ActionPage{}, ErrNotFound
	}
	row, err := s.q.GetActionPageByID(ctx, parsed)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActionPage{}, ErrNotFound
		}
		return ActionPage{}, err
	}
	return actionPageFromDB(row)
}

// ListActionPages осознанно остается на параметризованном pgx:
// запрос динамически собирает опциональные фильтры, FTS/STRPOS-поиск по action_pages/tasks
// и условный ACL-подзапрос по task_subscriptions/task_assignments.
func (s *PGStore) ListActionPages(ctx context.Context, filter ActionPageFilter) ([]ActionPage, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	var conds []string
	var args []any
	if repo := strings.TrimSpace(filter.RepoName); repo != "" {
		args = append(args, repo)
		conds = append(conds, fmt.Sprintf("repo_name = $%d", len(args)))
	}
	if taskID := strings.TrimSpace(filter.TaskID); taskID != "" {
		parsed, err := uuid.Parse(taskID)
		if err != nil {
			return []ActionPage{}, nil
		}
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
			return []ActionPage{}, nil
		}
		args = append(args, validIDs)
		conds = append(conds, fmt.Sprintf("task_id = ANY($%d::uuid[])", len(args)))
	}
	if recipient := strings.TrimSpace(filter.RecipientActorID); recipient != "" {
		args = append(args, recipient)
		conds = append(conds, fmt.Sprintf("recipient_actor_id = $%d", len(args)))
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		args = append(args, status)
		conds = append(conds, fmt.Sprintf("status = $%d", len(args)))
	}
	if kind := strings.TrimSpace(filter.Kind); kind != "" {
		args = append(args, kind)
		conds = append(conds, fmt.Sprintf("kind = $%d", len(args)))
	}
	if gate := strings.ToUpper(strings.TrimSpace(filter.GateLevel)); gate != "" {
		args = append(args, gate)
		conds = append(conds, fmt.Sprintf("gate_level = $%d", len(args)))
	}
	if targetID := strings.TrimSpace(filter.TargetID); targetID != "" {
		args = append(args, targetID)
		conds = append(conds, fmt.Sprintf("target_id = $%d", len(args)))
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		args = append(args, q, strings.ToLower(q))
		qRaw := len(args) - 1
		qi := len(args)
		conds = append(conds, fmt.Sprintf(`(
			(plainto_tsquery('simple', $%d) <> ''::tsquery AND search_vec @@ plainto_tsquery('simple', $%d))
			OR STRPOS(LOWER(title), $%d) > 0
			OR STRPOS(LOWER(subtitle), $%d) > 0
			OR STRPOS(LOWER(body_markdown), $%d) > 0
			OR STRPOS(LOWER(requirement_ref), $%d) > 0
			OR STRPOS(LOWER(COALESCE(response_json->>'comment', '')), $%d) > 0
			OR (task_id IS NOT NULL AND EXISTS (
				SELECT 1 FROM tasks t WHERE t.id = action_pages.task_id
				  AND (STRPOS(LOWER(t.ticket_key), $%d) > 0 OR STRPOS(LOWER(t.title), $%d) > 0)
			))
		)`, qRaw, qRaw, qi, qi, qi, qi, qi, qi, qi))
	}
	viewerID := strings.TrimSpace(filter.ViewerActorID)
	if filter.EnforceACL && viewerID == "" && !filter.ViewerIsAdmin {
		return []ActionPage{}, nil
	}
	if viewerID != "" && !filter.ViewerIsAdmin {
		args = append(args, viewerID)
		v := len(args)
		conds = append(conds, fmt.Sprintf(`(
			audience = 'team'
			OR created_by = $%d
			OR recipient_actor_id = $%d
			OR (task_id IS NOT NULL AND EXISTS (
				SELECT 1 FROM task_subscriptions ts WHERE ts.task_id = action_pages.task_id AND ts.actor_id = $%d
			))
			OR (task_id IS NOT NULL AND EXISTS (
				SELECT 1 FROM task_assignments ta
				WHERE ta.task_id = action_pages.task_id
				  AND (ta.assignee_actor_id = $%d OR ta.reviewer_actor_id = $%d)
			))
		)`, v, v, v, v, v))
	}
	query := actionPageSelectColumns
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

	out := []ActionPage{}
	for rows.Next() {
		p, err := scanActionPage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *PGStore) RecordActionPageResponse(ctx context.Context, id string, expectedSHA string, resp ActionPageResponse) (ActionPage, error) {
	updated, _, err := s.RecordActionPageResponseTx(ctx, id, expectedSHA, resp, nil)
	return updated, err
}

func (s *PGStore) RecordActionPageResponseTx(ctx context.Context, id string, expectedSHA string, resp ActionPageResponse, ev *contracts.Event) (ActionPage, *TaskMessage, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return ActionPage{}, nil, ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ActionPage{}, nil, err
	}
	defer tx.Rollback(ctx)
	qtx := s.q.WithTx(tx)

	row, err := qtx.GetActionPageByIDForUpdate(ctx, parsed)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActionPage{}, nil, ErrNotFound
		}
		return ActionPage{}, nil, err
	}
	p, err := actionPageFromDB(row)
	if err != nil {
		return ActionPage{}, nil, err
	}
	if p.Status != ActionPageStatusOpen || p.ContentSHA256 != strings.TrimSpace(expectedSHA) {
		return ActionPage{}, nil, ErrConflict
	}
	if strings.TrimSpace(resp.ActorID) == "" {
		return ActionPage{}, nil, ErrActionPageInput
	}
	resp.Comment = strings.TrimSpace(resp.Comment)
	if (resp.Comment != "" || len(resp.Annotations) > 0) && !p.AllowComment {
		return ActionPage{}, nil, ErrActionPageInput
	}
	clean, err := p.ValidateSelection(resp.SelectedIDs)
	if err != nil {
		return ActionPage{}, nil, err
	}
	normAnnotations, err := NormalizeReviewAnnotations(resp.Annotations)
	if err != nil {
		return ActionPage{}, nil, err
	}
	if resp.RespondedAt.IsZero() {
		resp.RespondedAt = time.Now().UTC()
	}
	resp.ActorID = strings.TrimSpace(resp.ActorID)
	resp.SelectedIDs = clean
	resp.Annotations = normAnnotations
	resp.PageSHA256 = p.ContentSHA256

	respJSON, err := json.Marshal(resp)
	if err != nil {
		return ActionPage{}, nil, err
	}
	annSlice := normAnnotations
	if annSlice == nil {
		annSlice = []ReviewAnnotation{}
	}
	annJSON, err := json.Marshal(annSlice)
	if err != nil {
		return ActionPage{}, nil, err
	}
	respondedAt := resp.RespondedAt
	affected, err := qtx.AnswerActionPage(ctx, dbgen.AnswerActionPageParams{
		ID:              parsed,
		ContentSha256:   p.ContentSHA256,
		Status:          ActionPageStatusAnswered,
		ResponseJson:    respJSON,
		AnnotationsJson: json.RawMessage(annJSON),
		RespondedAt:     &respondedAt,
	})
	if err != nil {
		return ActionPage{}, nil, err
	}
	if affected == 0 {
		return ActionPage{}, nil, ErrConflict
	}

	if ev != nil {
		evCopy := *ev
		if evCopy.Payload == nil {
			evCopy.Payload = map[string]any{}
		} else {
			evCopy.Payload = maps.Clone(evCopy.Payload)
		}
		if p.CreatedByKind != "" {
			evCopy.Payload["created_by_kind"] = p.CreatedByKind
		}
		if p.CreatedByKind == contracts.ExecutorAgent {
			if p.CreatedByAgent != "" {
				evCopy.Payload["created_by_agent"] = p.CreatedByAgent
			}
			if p.CreatedBySession != "" {
				evCopy.Payload["created_by_session"] = p.CreatedBySession
			}
		}
		if _, err := s.appendEventTx(ctx, tx, evCopy, ""); err != nil {
			return ActionPage{}, nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return ActionPage{}, nil, err
	}
	updated, err := s.GetActionPage(ctx, parsed.String())
	if err != nil {
		return ActionPage{}, nil, err
	}
	return updated, nil, nil
}

func (s *PGStore) CloseActionPage(ctx context.Context, id, actorID, reason string) (ActionPage, bool, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return ActionPage{}, false, ErrNotFound
	}
	actorID = strings.TrimSpace(actorID)
	reason = strings.TrimSpace(reason)
	if actorID == "" {
		return ActionPage{}, false, ErrActionPageInput
	}
	now := time.Now().UTC()
	var closedBy *string
	if actorID != "system" {
		closedBy = &actorID
	}
	row, err := s.q.CloseActionPage(ctx, dbgen.CloseActionPageParams{
		ID:          parsed,
		Status:      ActionPageStatusClosed,
		ClosedBy:    closedBy,
		CloseReason: reason,
		ClosedAt:    &now,
	})
	if err == nil {
		updated, mapErr := actionPageFromDB(row)
		if mapErr != nil {
			return ActionPage{}, false, mapErr
		}
		return updated, true, nil
	}
	if isForeignKeyViolation(err) {
		return ActionPage{}, false, ErrNotFound
	}
	if !errors.Is(err, ErrNotFound) && !errors.Is(err, pgx.ErrNoRows) {
		return ActionPage{}, false, err
	}
	page, err := s.GetActionPage(ctx, parsed.String())
	if err != nil {
		return ActionPage{}, false, err
	}
	if page.Status == ActionPageStatusClosed {
		return page, false, nil
	}
	return ActionPage{}, false, ErrConflict
}

func actionPageFromDB(row dbgen.ActionPage) (ActionPage, error) {
	p := ActionPage{
		ID:               row.ID.String(),
		RepoName:         row.RepoName,
		IdempotencyKey:   row.IdempotencyKey,
		Kind:             row.Kind,
		GateLevel:        row.GateLevel,
		TargetID:         row.TargetID,
		TargetSHA256:     row.TargetSha256,
		TargetRevision:   row.TargetRevision,
		CreatedBy:        row.CreatedBy,
		CreatedByKind:    contracts.NormalizeExecutorKind(row.CreatedByKind),
		CreatedByAgent:   row.CreatedByAgent,
		CreatedBySession: row.CreatedBySession,
		Audience:         row.Audience,
		RequirementRef:   row.RequirementRef,
		VersionRef:       row.VersionRef,
		Capability:       row.Capability,
		Title:            row.Title,
		Subtitle:         row.Subtitle,
		BodyMarkdown:     row.BodyMarkdown,
		Mode:             row.Mode,
		AllowComment:     row.AllowComment,
		ContentSHA256:    row.ContentSha256,
		Status:           row.Status,
		CloseReason:      row.CloseReason,
		CreatedAt:        row.CreatedAt,
		RespondedAt:      row.RespondedAt,
		ClosedAt:         row.ClosedAt,
	}
	if row.TaskID != nil {
		p.TaskID = row.TaskID.String()
	}
	if row.RecipientActorID != nil {
		p.RecipientActorID = *row.RecipientActorID
	}
	if row.ParentMessageID != nil {
		p.ParentMessageID = row.ParentMessageID.String()
	}
	if row.ClosedBy != nil {
		p.ClosedBy = *row.ClosedBy
	}
	return finalizeActionPageJSON(p, row.OptionsJson, row.SourcesJson, row.ResponseJson, row.AnnotationsJson)
}

func finalizeActionPageJSON(p ActionPage, optionsRaw, sourcesRaw, responseRaw, annotationsRaw []byte) (ActionPage, error) {
	p.CreatedByKind = contracts.NormalizeExecutorKind(p.CreatedByKind)
	if p.Kind == "" {
		p.Kind = ActionPageKindQuestion
	}
	if p.GateLevel == "" {
		p.GateLevel = GateLevelL2
	}
	if p.Audience == "" {
		p.Audience = AudienceTeam
	}
	if len(optionsRaw) > 0 {
		if err := json.Unmarshal(optionsRaw, &p.Options); err != nil {
			return ActionPage{}, err
		}
	}
	if len(sourcesRaw) > 0 {
		if err := json.Unmarshal(sourcesRaw, &p.Sources); err != nil {
			return ActionPage{}, err
		}
	}
	if len(responseRaw) > 0 {
		var resp ActionPageResponse
		if err := json.Unmarshal(responseRaw, &resp); err != nil {
			return ActionPage{}, err
		}
		if len(resp.Annotations) == 0 && len(annotationsRaw) > 0 {
			var anns []ReviewAnnotation
			if err := json.Unmarshal(annotationsRaw, &anns); err == nil && len(anns) > 0 {
				resp.Annotations = anns
			}
		}
		p.Response = &resp
	}
	return p, nil
}

const actionPageSelectColumns = `
	SELECT id::text, repo_name, idempotency_key, kind, gate_level, target_id, target_sha256, target_revision, COALESCE(task_id::text, ''), created_by,
	       created_by_kind, created_by_agent, created_by_session,
	       COALESCE(recipient_actor_id, ''), audience, requirement_ref, version_ref, capability, COALESCE(parent_message_id::text, ''),
	       title, subtitle, body_markdown, mode, options_json, sources_json,
	       allow_comment, content_sha256, status, response_json, annotations_json, COALESCE(closed_by, ''), close_reason, created_at, responded_at, closed_at
	FROM action_pages`

type actionPageScanner interface {
	Scan(dest ...any) error
}

func scanActionPage(row actionPageScanner) (ActionPage, error) {
	var (
		p              ActionPage
		optionsRaw     []byte
		sourcesRaw     []byte
		responseRaw    []byte
		annotationsRaw []byte
	)
	err := row.Scan(
		&p.ID, &p.RepoName, &p.IdempotencyKey, &p.Kind, &p.GateLevel, &p.TargetID, &p.TargetSHA256, &p.TargetRevision, &p.TaskID, &p.CreatedBy,
		&p.CreatedByKind, &p.CreatedByAgent, &p.CreatedBySession,
		&p.RecipientActorID, &p.Audience, &p.RequirementRef, &p.VersionRef, &p.Capability, &p.ParentMessageID,
		&p.Title, &p.Subtitle, &p.BodyMarkdown, &p.Mode, &optionsRaw, &sourcesRaw,
		&p.AllowComment, &p.ContentSHA256, &p.Status, &responseRaw, &annotationsRaw, &p.ClosedBy, &p.CloseReason, &p.CreatedAt, &p.RespondedAt, &p.ClosedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActionPage{}, ErrNotFound
		}
		return ActionPage{}, err
	}
	return finalizeActionPageJSON(p, optionsRaw, sourcesRaw, responseRaw, annotationsRaw)
}
