package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (s *PGStore) CreateActionPage(ctx context.Context, page ActionPage) (ActionPage, bool, error) {
	if err := page.Normalize(); err != nil {
		return ActionPage{}, false, err
	}
	if err := page.Validate(); err != nil {
		return ActionPage{}, false, err
	}
	// Всегда пересчитываем канонический SHA-256 снимка.
	page.ContentSHA256 = page.ComputeContentSHA256()
	if page.ID == "" {
		page.ID = uuid.NewString()
	}
	if page.CreatedAt.IsZero() {
		page.CreatedAt = time.Now().UTC()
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

	var taskID any
	if page.TaskID != "" {
		taskID = page.TaskID
	}

	if page.IdempotencyKey != "" {
		existing, err := s.GetActionPageByIdempotency(ctx, page.CreatedBy, page.IdempotencyKey)
		if err == nil {
			if existing.ContentSHA256 != page.ContentSHA256 {
				return ActionPage{}, false, ErrConflict
			}
			return existing, false, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return ActionPage{}, false, err
		}
	}

	_, err = s.pool.Exec(ctx, `
		INSERT INTO action_pages (
			id, idempotency_key, task_id, created_by, title, subtitle, body_markdown,
			mode, options_json, sources_json, allow_comment, content_sha256, status, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		page.ID, page.IdempotencyKey, taskID, page.CreatedBy, page.Title, page.Subtitle, page.BodyMarkdown,
		page.Mode, optionsJSON, sourcesJSON, page.AllowComment, page.ContentSHA256, page.Status, page.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			if pgErr.Code == "23505" {
				if page.IdempotencyKey != "" {
					existing, lookupErr := s.GetActionPageByIdempotency(ctx, page.CreatedBy, page.IdempotencyKey)
					if lookupErr == nil {
						if existing.ContentSHA256 != page.ContentSHA256 {
							return ActionPage{}, false, ErrConflict
						}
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
	stored, err := s.GetActionPage(ctx, page.ID)
	if err != nil {
		return ActionPage{}, false, err
	}
	return stored, true, nil
}

func (s *PGStore) GetActionPageByIdempotency(ctx context.Context, createdBy, key string) (ActionPage, error) {
	createdBy = strings.TrimSpace(createdBy)
	key = strings.TrimSpace(key)
	if createdBy == "" || key == "" {
		return ActionPage{}, ErrNotFound
	}
	row := s.pool.QueryRow(ctx, actionPageSelectColumns+` WHERE created_by = $1 AND idempotency_key = $2`, createdBy, key)
	return scanActionPage(row)
}

func (s *PGStore) GetActionPage(ctx context.Context, id string) (ActionPage, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return ActionPage{}, ErrNotFound
	}
	row := s.pool.QueryRow(ctx, actionPageSelectColumns+` WHERE id = $1`, parsed.String())
	return scanActionPage(row)
}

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
	if taskID := strings.TrimSpace(filter.TaskID); taskID != "" {
		parsed, err := uuid.Parse(taskID)
		if err != nil {
			return []ActionPage{}, nil
		}
		args = append(args, parsed.String())
		conds = append(conds, fmt.Sprintf("task_id = $%d", len(args)))
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		args = append(args, status)
		conds = append(conds, fmt.Sprintf("status = $%d", len(args)))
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
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return ActionPage{}, ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ActionPage{}, err
	}
	defer tx.Rollback(ctx)

	row := tx.QueryRow(ctx, actionPageSelectColumns+` WHERE id = $1 FOR UPDATE`, parsed.String())
	p, err := scanActionPage(row)
	if err != nil {
		return ActionPage{}, err
	}
	if p.Status != ActionPageStatusOpen || p.ContentSHA256 != strings.TrimSpace(expectedSHA) {
		return ActionPage{}, ErrConflict
	}
	if strings.TrimSpace(resp.ActorID) == "" {
		return ActionPage{}, ErrActionPageInput
	}
	resp.Comment = strings.TrimSpace(resp.Comment)
	if resp.Comment != "" && !p.AllowComment {
		return ActionPage{}, ErrActionPageInput
	}
	clean, err := p.ValidateSelection(resp.SelectedIDs)
	if err != nil {
		return ActionPage{}, err
	}
	if resp.RespondedAt.IsZero() {
		resp.RespondedAt = time.Now().UTC()
	}
	resp.ActorID = strings.TrimSpace(resp.ActorID)
	resp.SelectedIDs = clean
	resp.PageSHA256 = p.ContentSHA256

	respJSON, err := json.Marshal(resp)
	if err != nil {
		return ActionPage{}, err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE action_pages
		SET status = $3, response_json = $4, responded_at = $5
		WHERE id = $1 AND status = 'open' AND content_sha256 = $2`,
		parsed.String(), p.ContentSHA256, ActionPageStatusAnswered, respJSON, resp.RespondedAt,
	)
	if err != nil {
		return ActionPage{}, err
	}
	if tag.RowsAffected() == 0 {
		return ActionPage{}, ErrConflict
	}
	if err := tx.Commit(ctx); err != nil {
		return ActionPage{}, err
	}
	return s.GetActionPage(ctx, parsed.String())
}

const actionPageSelectColumns = `
	SELECT id::text, idempotency_key, COALESCE(task_id::text, ''), created_by,
	       title, subtitle, body_markdown, mode, options_json, sources_json,
	       allow_comment, content_sha256, status, response_json, created_at, responded_at
	FROM action_pages`

type actionPageScanner interface {
	Scan(dest ...any) error
}

func scanActionPage(row actionPageScanner) (ActionPage, error) {
	var (
		p           ActionPage
		optionsRaw  []byte
		sourcesRaw  []byte
		responseRaw []byte
	)
	err := row.Scan(
		&p.ID, &p.IdempotencyKey, &p.TaskID, &p.CreatedBy,
		&p.Title, &p.Subtitle, &p.BodyMarkdown, &p.Mode, &optionsRaw, &sourcesRaw,
		&p.AllowComment, &p.ContentSHA256, &p.Status, &responseRaw, &p.CreatedAt, &p.RespondedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActionPage{}, ErrNotFound
		}
		return ActionPage{}, err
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
		p.Response = &resp
	}
	return p, nil
}
