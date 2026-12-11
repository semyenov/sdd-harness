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
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func (s *PGStore) UpsertTaskSpecLink(ctx context.Context, link TaskSpecLink) (*TaskSpecLink, error) {
	taskUUID, err := uuid.Parse(strings.TrimSpace(link.TaskID))
	if err != nil {
		return nil, fmt.Errorf("invalid task_id: %w", ErrNotFound)
	}
	specID := strings.TrimSpace(link.SpecID)
	if specID == "" {
		return nil, fmt.Errorf("spec_id is required: %w", ErrNotFound)
	}
	role, ok := NormalizeTaskSpecLinkRole(link.LinkRole)
	if !ok {
		return nil, fmt.Errorf("invalid link_role %q", link.LinkRole)
	}
	linkID := uuid.New()
	if rawID := strings.TrimSpace(link.ID); rawID != "" {
		parsed, pErr := uuid.Parse(rawID)
		if pErr != nil {
			return nil, fmt.Errorf("invalid link id: %w", pErr)
		}
		linkID = parsed
	}
	reqRefs := NormalizeStringSet(link.RequirementRefs)
	scenIDs := NormalizeStringSet(link.ScenarioIDs)
	reqJSON, err := json.Marshal(reqRefs)
	if err != nil {
		return nil, err
	}
	scenJSON, err := json.Marshal(scenIDs)
	if err != nil {
		return nil, err
	}
	now := s.nowUTC()

	var out TaskSpecLink
	var reqRaw, scenRaw []byte
	err = s.pool.QueryRow(ctx, `
		INSERT INTO task_spec_links (
			id, task_id, spec_id, spec_revision, spec_sha256,
			requirement_refs, scenario_ids, link_role, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)
		ON CONFLICT (task_id, spec_id) DO UPDATE SET
			spec_revision    = EXCLUDED.spec_revision,
			spec_sha256      = EXCLUDED.spec_sha256,
			requirement_refs = EXCLUDED.requirement_refs,
			scenario_ids     = EXCLUDED.scenario_ids,
			link_role        = EXCLUDED.link_role,
			updated_at       = EXCLUDED.updated_at
		RETURNING id::text, task_id::text, spec_id, spec_revision, spec_sha256,
		          requirement_refs, scenario_ids, link_role, created_at, updated_at
	`, linkID, taskUUID, specID, link.SpecRevision, strings.TrimSpace(link.SpecSHA256),
		reqJSON, scenJSON, role, now,
	).Scan(
		&out.ID, &out.TaskID, &out.SpecID, &out.SpecRevision, &out.SpecSHA256,
		&reqRaw, &scenRaw, &out.LinkRole, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		if isForeignKeyViolation(err) {
			return nil, fmt.Errorf("referenced task or spec: %w", ErrNotFound)
		}
		return nil, err
	}
	if err := json.Unmarshal(reqRaw, &out.RequirementRefs); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(scenRaw, &out.ScenarioIDs); err != nil {
		return nil, err
	}
	if out.RequirementRefs == nil {
		out.RequirementRefs = []string{}
	}
	if out.ScenarioIDs == nil {
		out.ScenarioIDs = []string{}
	}
	return &out, nil
}

func (s *PGStore) DeleteTaskSpecLink(ctx context.Context, taskID, specID string) (bool, error) {
	taskUUID, ok := parseTaskUUIDLookup(taskID)
	if !ok {
		return false, nil
	}
	specID = strings.TrimSpace(specID)
	if specID == "" {
		return false, nil
	}
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM task_spec_links
		WHERE task_id = $1 AND spec_id = $2
	`, taskUUID, specID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *PGStore) ListTaskSpecLinks(ctx context.Context, taskID string) ([]TaskSpecLink, error) {
	taskUUID, ok := parseTaskUUIDLookup(taskID)
	if !ok {
		return []TaskSpecLink{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, task_id::text, spec_id, spec_revision, spec_sha256,
		       requirement_refs, scenario_ids, link_role, created_at, updated_at
		FROM task_spec_links
		WHERE task_id = $1
		ORDER BY created_at ASC, spec_id ASC
	`, taskUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTaskSpecLinks(rows)
}

func (s *PGStore) ListSpecTaskLinks(ctx context.Context, specID string) ([]TaskSpecLink, error) {
	specID = strings.TrimSpace(specID)
	if specID == "" {
		return []TaskSpecLink{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, task_id::text, spec_id, spec_revision, spec_sha256,
		       requirement_refs, scenario_ids, link_role, created_at, updated_at
		FROM task_spec_links
		WHERE spec_id = $1
		ORDER BY created_at ASC, task_id ASC
	`, specID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTaskSpecLinks(rows)
}

func scanTaskSpecLinks(rows pgx.Rows) ([]TaskSpecLink, error) {
	out := make([]TaskSpecLink, 0)
	for rows.Next() {
		var item TaskSpecLink
		var reqRaw, scenRaw []byte
		if err := rows.Scan(
			&item.ID, &item.TaskID, &item.SpecID, &item.SpecRevision, &item.SpecSHA256,
			&reqRaw, &scenRaw, &item.LinkRole, &item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(reqRaw, &item.RequirementRefs); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(scenRaw, &item.ScenarioIDs); err != nil {
			return nil, err
		}
		if item.RequirementRefs == nil {
			item.RequirementRefs = []string{}
		}
		if item.ScenarioIDs == nil {
			item.ScenarioIDs = []string{}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *PGStore) ListTaskAdmissions(ctx context.Context, taskID string, limit int) ([]contracts.Admission, error) {
	taskUUID, ok := parseTaskUUIDLookup(taskID)
	if !ok {
		return []contracts.Admission{}, nil
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, COALESCE(task_id::text, ''), session_id, actor_id, repo_name, branch_name, commit_sha,
		       COALESCE(spec_id, ''), spec_sha256, checks_passed, checks_summary_json, created_at
		FROM admissions
		WHERE task_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2
	`, taskUUID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]contracts.Admission, 0)
	for rows.Next() {
		var adm contracts.Admission
		var checksRaw []byte
		if err := rows.Scan(
			&adm.ID, &adm.TaskID, &adm.SessionID, &adm.ActorID, &adm.RepoName,
			&adm.BranchName, &adm.CommitSHA, &adm.SpecID, &adm.SpecSHA256,
			&adm.ChecksPassed, &checksRaw, &adm.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(checksRaw, &adm.Checks)
		out = append(out, adm)
	}
	return out, rows.Err()
}

func (s *PGStore) RecordTaskScenarioEvidence(ctx context.Context, taskID string, entry ScenarioEvidenceEntry) (*ScenarioEvidenceRecord, error) {
	taskUUID, err := uuid.Parse(strings.TrimSpace(taskID))
	if err != nil {
		return nil, fmt.Errorf("invalid task_id: %w", ErrNotFound)
	}
	specID := strings.TrimSpace(entry.SpecID)
	scenarioID := strings.TrimSpace(entry.ScenarioID)
	if specID == "" || scenarioID == "" {
		return nil, errors.New("spec_id and scenario_id are required")
	}
	status, ok := NormalizeScenarioEvidenceStatus(entry.Status)
	if !ok {
		return nil, fmt.Errorf("invalid scenario evidence status %q", entry.Status)
	}
	entry.SpecID = specID
	entry.ScenarioID = scenarioID
	entry.Status = status

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var existingTask string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM tasks WHERE id = $1 FOR UPDATE`, taskUUID).Scan(&existingTask); err != nil {
		return nil, missing(err)
	}
	var existingSpec string
	if err := tx.QueryRow(ctx, `SELECT id FROM specs WHERE id = $1`, specID).Scan(&existingSpec); err != nil {
		return nil, missing(err)
	}

	assignKey := scenarioEvidenceAssignmentKey(specID, scenarioID)
	var existingRaw []byte
	var existingUpdatedAt time.Time
	var existingRec *ScenarioEvidenceRecord
	err = tx.QueryRow(ctx, `
		SELECT coverage_json, updated_at
		FROM task_assignments
		WHERE task_id = $1 AND requirement_ref = $2
	`, taskUUID, assignKey).Scan(&existingRaw, &existingUpdatedAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err == nil {
		decoded, matched, decErr := decodeScenarioEvidencePayload(taskUUID.String(), existingRaw, existingUpdatedAt)
		if decErr != nil {
			return nil, decErr
		}
		if matched {
			existingRec = &decoded
		}
	}

	now := s.nowUTC()
	rec, payloadBytes, err := mergeScenarioEvidenceRecord(taskUUID.String(), existingRec, entry, now)
	if err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO task_assignments (
			task_id, requirement_ref, assignee_actor_id, reviewer_actor_id, status, coverage_json, updated_at
		) VALUES ($1, $2, $3, '', $4, $5, $6)
		ON CONFLICT (task_id, requirement_ref) DO UPDATE SET
			assignee_actor_id = EXCLUDED.assignee_actor_id,
			status            = EXCLUDED.status,
			coverage_json     = EXCLUDED.coverage_json,
			updated_at        = EXCLUDED.updated_at
	`, taskUUID, assignKey, strings.TrimSpace(entry.ActorID), rec.LatestStatus, payloadBytes, now); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	cp := cloneScenarioEvidenceRecord(rec)
	return &cp, nil
}

func (s *PGStore) ListTaskScenarioEvidence(ctx context.Context, taskID string) ([]ScenarioEvidenceRecord, error) {
	taskUUID, ok := parseTaskUUIDLookup(taskID)
	if !ok {
		return []ScenarioEvidenceRecord{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT task_id::text, coverage_json, updated_at
		FROM task_assignments
		WHERE task_id = $1
		  AND requirement_ref LIKE $2 ESCAPE '\'
		ORDER BY requirement_ref ASC
	`, taskUUID, escapeLikePattern(scenarioEvidenceKeyPrefix)+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanScenarioEvidenceRows(rows)
}

func (s *PGStore) ListSpecScenarioEvidence(ctx context.Context, specID string) ([]ScenarioEvidenceRecord, error) {
	specID = strings.TrimSpace(specID)
	if specID == "" {
		return []ScenarioEvidenceRecord{}, nil
	}
	prefix := scenarioEvidenceKeyPrefix + specID + ":"
	rows, err := s.pool.Query(ctx, `
		SELECT task_id::text, coverage_json, updated_at
		FROM task_assignments
		WHERE requirement_ref LIKE $1 ESCAPE '\'
		ORDER BY task_id ASC, requirement_ref ASC
	`, escapeLikePattern(prefix)+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanScenarioEvidenceRows(rows)
}

func scanScenarioEvidenceRows(rows pgx.Rows) ([]ScenarioEvidenceRecord, error) {
	out := make([]ScenarioEvidenceRecord, 0)
	for rows.Next() {
		var tid string
		var raw []byte
		var updatedAt time.Time
		if err := rows.Scan(&tid, &raw, &updatedAt); err != nil {
			return nil, err
		}
		rec, ok, err := decodeScenarioEvidencePayload(tid, raw, updatedAt)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, rec)
		}
	}
	return out, rows.Err()
}
