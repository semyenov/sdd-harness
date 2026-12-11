package store

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
)

type ProjectAssignment struct {
	TaskID     string     `json:"task_id"`
	Ticket     string     `json:"ticket"`
	Assignment Assignment `json:"assignment"`
}

func (m *MemoryStore) MyProjectAssignments(ctx context.Context, project, actor string) ([]ProjectAssignment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []ProjectAssignment{}
	for id, task := range m.tasks {
		if !strings.EqualFold(task.ProjectKey, project) {
			continue
		}
		w, err := decodeWorkflow(m.workflows[id])
		if err != nil {
			return nil, err
		}
		for _, a := range w.Assignments {
			if a.Assignee == actor && a.Status != "withdrawn" && (a.Status != "accepted" || len(a.Coverage) == 0) {
				if len(a.Coverage) == 0 {
					a.markUnknownCoverage()
				}
				out = append(out, ProjectAssignment{id, task.TicketKey, a})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Ticket == out[j].Ticket {
			return out[i].Assignment.ID < out[j].Assignment.ID
		}
		return out[i].Ticket < out[j].Ticket
	})
	return out, nil
}
func (s *PGStore) MyProjectAssignments(ctx context.Context, project, actor string) ([]ProjectAssignment, error) {
	rows, err := s.pool.Query(ctx, `SELECT t.id::text, t.ticket_key, w.record->'assignments'->ta.requirement_ref
 FROM task_assignments ta
 JOIN tasks t ON t.id = ta.task_id
 JOIN task_workflows w ON w.task_id = ta.task_id
 WHERE t.project_key = lower($1)
   AND ta.assignee_actor_id = $2
   AND ta.status <> 'withdrawn'
   AND (ta.status <> 'accepted' OR ta.coverage_json = '{}'::jsonb)
 ORDER BY t.ticket_key, ta.requirement_ref`, project, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProjectAssignment{}
	for rows.Next() {
		var item ProjectAssignment
		var raw []byte
		if err := rows.Scan(&item.TaskID, &item.Ticket, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &item.Assignment); err != nil {
			return nil, err
		}
		if len(item.Assignment.Coverage) == 0 {
			item.Assignment.markUnknownCoverage()
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
