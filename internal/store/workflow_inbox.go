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
	for key, id := range m.projectTasks {
		if !strings.EqualFold(key.Project, project) {
			continue
		}
		w, err := decodeWorkflow(m.workflows[id])
		if err != nil {
			return nil, err
		}
		for _, a := range w.Assignments {
			if a.Assignee == actor && a.Status != "accepted" && a.Status != "withdrawn" {
				out = append(out, ProjectAssignment{id, key.Ticket, a})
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
	rows, err := s.pool.Query(ctx, `SELECT p.task_id::text,p.ticket_key,a.value FROM project_task_keys p
 JOIN task_workflows w ON w.task_id=p.task_id
 CROSS JOIN LATERAL jsonb_each(NULLIF(w.record->'assignments','null'::jsonb)) a
 WHERE p.project_key=lower($1) AND a.value->>'assignee'=$2
 AND a.value->>'status'<>'withdrawn' AND (a.value->>'status'<>'accepted' OR NOT (a.value ? 'coverage'))
 ORDER BY p.ticket_key,a.key`, project, actor)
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
