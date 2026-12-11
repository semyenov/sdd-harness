package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrWorkflowAuthority = errors.New("action requires the assigned actor or verified operator decision")
var ErrWorkflowInput = errors.New("invalid workflow operation")

func updateWorkflow(raw []byte, actor string, c WorkflowCommand, human bool) ([]byte, WorkflowReceipt, error) {
	var record workflowRecord
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &record); err != nil {
			return nil, WorkflowReceipt{}, err
		}
	}
	if strings.TrimSpace(c.Key) == "" {
		return nil, WorkflowReceipt{}, ErrWorkflowInput
	}
	if len(c.Annotations) > 0 {
		norm, err := NormalizeReviewAnnotations(c.Annotations)
		if err != nil {
			return nil, WorkflowReceipt{}, ErrWorkflowInput
		}
		c.Annotations = norm
	}
	key := digest([]string{actor, c.Key})
	sha := digest(c)
	if receipt, ok := record.Receipts[key]; ok {
		if receipt.Digest != sha {
			return nil, WorkflowReceipt{}, ErrConflict
		}
		return raw, receipt, nil
	}
	if c.Expected != record.Revision {
		return nil, WorkflowReceipt{}, ErrConflict
	}
	record.readLegacyCoverage()
	if err := record.apply(actor, c, human); err != nil {
		return nil, WorkflowReceipt{}, err
	}
	receipt := WorkflowReceipt{Revision: record.Revision, Digest: sha}
	if record.Receipts == nil {
		record.Receipts = map[string]WorkflowReceipt{}
	}
	record.Receipts[key] = receipt
	out, err := json.Marshal(record)
	return out, receipt, err
}
func decodeWorkflow(raw []byte) (Workflow, error) {
	var w Workflow
	if len(raw) == 0 {
		return w, nil
	}
	err := json.Unmarshal(raw, &w)
	if err == nil {
		w.readLegacyCoverage()
	}
	return w, err
}
func (m *MemoryStore) ReadWorkflow(ctx context.Context, id string) (Workflow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if _, ok := m.tasks[id]; !ok {
		return Workflow{}, ErrNotFound
	}
	return decodeWorkflow(m.workflows[id])
}
func (m *MemoryStore) ListWorkflows(_ context.Context, taskIDs []string) (map[string]Workflow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]Workflow, len(taskIDs))
	for _, rawID := range taskIDs {
		parsed, err := uuid.Parse(strings.TrimSpace(rawID))
		if err != nil {
			continue
		}
		id := parsed.String()
		if _, ok := m.tasks[id]; !ok {
			continue
		}
		w, err := decodeWorkflow(m.workflows[id])
		if err != nil {
			return nil, err
		}
		out[id] = w
	}
	return out, nil
}
func (m *MemoryStore) WriteWorkflow(ctx context.Context, id, actor string, c WorkflowCommand, human bool) (WorkflowReceipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tasks[id]; !ok {
		return WorkflowReceipt{}, ErrNotFound
	}
	raw, receipt, err := updateWorkflow(m.workflows[id], actor, c, human)
	if err != nil {
		return WorkflowReceipt{}, err
	}
	if m.workflows == nil {
		m.workflows = make(map[string][]byte)
	}
	m.workflows[id] = raw
	if w, dErr := decodeWorkflow(raw); dErr == nil {
		now := m.nowUTC()
		if w.Pending != nil && strings.TrimSpace(w.Pending.Reviewer) != "" {
			m.ensureHumanTaskSubscriptionLocked(id, w.Pending.Reviewer, now)
		}
		for _, a := range w.Assignments {
			if strings.TrimSpace(a.Assignee) != "" {
				m.ensureHumanTaskSubscriptionLocked(id, a.Assignee, now)
			}
		}
	}
	return receipt, nil
}
func (s *PGStore) ReadWorkflow(ctx context.Context, id string) (Workflow, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, "SELECT w.record FROM tasks t LEFT JOIN task_workflows w ON w.task_id=t.id WHERE t.id=$1", id).Scan(&raw)
	if err != nil {
		return Workflow{}, missing(err)
	}
	return decodeWorkflow(raw)
}
func (s *PGStore) ListWorkflows(ctx context.Context, taskIDs []string) (map[string]Workflow, error) {
	out := make(map[string]Workflow, len(taskIDs))
	validIDs := make([]string, 0, len(taskIDs))
	seen := make(map[string]struct{}, len(taskIDs))
	for _, rawID := range taskIDs {
		parsed, err := uuid.Parse(strings.TrimSpace(rawID))
		if err != nil {
			continue
		}
		id := parsed.String()
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		validIDs = append(validIDs, id)
	}
	if len(validIDs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, "SELECT t.id::text, w.record FROM tasks t LEFT JOIN task_workflows w ON w.task_id=t.id WHERE t.id = ANY($1::uuid[])", validIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tid string
		var raw []byte
		if err := rows.Scan(&tid, &raw); err != nil {
			return nil, err
		}
		w, err := decodeWorkflow(raw)
		if err != nil {
			return nil, err
		}
		out[tid] = w
	}
	return out, rows.Err()
}
func (s *PGStore) WriteWorkflow(ctx context.Context, id, actor string, c WorkflowCommand, human bool) (WorkflowReceipt, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return WorkflowReceipt{}, err
	}
	defer tx.Rollback(ctx)
	var task string
	if err = tx.QueryRow(ctx, "SELECT id::text FROM tasks WHERE id=$1 FOR UPDATE", id).Scan(&task); err != nil {
		return WorkflowReceipt{}, missing(err)
	}
	var raw []byte
	err = tx.QueryRow(ctx, "SELECT record FROM task_workflows WHERE task_id=$1", id).Scan(&raw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return WorkflowReceipt{}, err
	}
	next, receipt, err := updateWorkflow(raw, actor, c, human)
	if err != nil {
		return WorkflowReceipt{}, err
	}
	_, err = tx.Exec(ctx, "INSERT INTO task_workflows(task_id,record) VALUES ($1,$2) ON CONFLICT(task_id) DO UPDATE SET record=EXCLUDED.record", id, next)
	if err != nil {
		return WorkflowReceipt{}, err
	}
	if err = syncTaskAssignmentsTx(ctx, tx, id, next); err != nil {
		return WorkflowReceipt{}, err
	}
	return receipt, tx.Commit(ctx)
}

func syncTaskAssignmentsTx(ctx context.Context, tx pgx.Tx, taskID string, raw []byte) error {
	var w Workflow
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &w); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "DELETE FROM task_assignments WHERE task_id = $1", taskID); err != nil {
		return err
	}
	subscribers := make(map[string]struct{})
	pendingReviewer := ""
	pendingAssignment := ""
	if w.Pending != nil {
		pendingReviewer = strings.TrimSpace(w.Pending.Reviewer)
		pendingAssignment = strings.TrimSpace(w.Pending.Assignment)
		if pendingReviewer != "" {
			subscribers[pendingReviewer] = struct{}{}
		}
	}
	for reqRef, a := range w.Assignments {
		assignee := strings.TrimSpace(a.Assignee)
		if assignee != "" {
			subscribers[assignee] = struct{}{}
		}
		reviewer := ""
		if pendingReviewer != "" && (pendingAssignment == "" || pendingAssignment == reqRef) {
			reviewer = pendingReviewer
		}
		status := strings.TrimSpace(a.Status)
		if status == "" {
			status = "pending"
		}
		coverageJSON := []byte("{}")
		if len(a.Coverage) > 0 {
			b, err := json.Marshal(a.Coverage)
			if err != nil {
				return err
			}
			coverageJSON = b
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO task_assignments (
				task_id, requirement_ref, assignee_actor_id, reviewer_actor_id, status, coverage_json, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, now())
			ON CONFLICT (task_id, requirement_ref) DO UPDATE SET
				assignee_actor_id = EXCLUDED.assignee_actor_id,
				reviewer_actor_id = EXCLUDED.reviewer_actor_id,
				status = EXCLUDED.status,
				coverage_json = EXCLUDED.coverage_json,
				updated_at = now()
		`, taskID, reqRef, assignee, reviewer, status, coverageJSON); err != nil {
			return err
		}
	}
	for actorID := range subscribers {
		if _, err := tx.Exec(ctx, `
			INSERT INTO task_subscriptions (task_id, subscriber_address, subscriber_kind, actor_id, source)
			SELECT $1, a.id || '@human', 'human', a.id, 'auto'
			FROM actors a
			WHERE a.id = $2
			ON CONFLICT (task_id, subscriber_address) DO NOTHING
		`, taskID, actorID); err != nil {
			return err
		}
	}
	return nil
}
