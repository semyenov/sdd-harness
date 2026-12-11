package store

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type ProjectTaskKey struct {
	Project string
	Ticket  string
}

func (k ProjectTaskKey) normalized() ProjectTaskKey {
	return ProjectTaskKey{strings.ToLower(strings.TrimSpace(k.Project)), strings.ToUpper(strings.TrimSpace(k.Ticket))}
}

func (m *MemoryStore) LookupProjectTask(_ context.Context, k ProjectTaskKey) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	kn := k.normalized()
	if id, ok := m.projectTasks[kn]; ok {
		return id, nil
	}
	for id, t := range m.tasks {
		if t.TicketKey != "" &&
			strings.EqualFold(t.ProjectKey, kn.Project) &&
			strings.EqualFold(t.TicketKey, kn.Ticket) {
			return id, nil
		}
	}
	return "", ErrNotFound
}

func (m *MemoryStore) ResolveProjectTask(_ context.Context, k ProjectTaskKey, title, actor, localID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k = k.normalized()
	if id, ok := m.projectTasks[k]; ok {
		if localID != "" && localID != id {
			return "", ErrConflict
		}
		return id, nil
	}
	if localID == "" {
		bound := make(map[string]bool, len(m.projectTasks))
		for _, id := range m.projectTasks {
			bound[id] = true
		}
		for id, existing := range m.tasks {
			if !bound[id] && strings.EqualFold(existing.TicketKey, k.Ticket) {
				return "", ErrConflict
			}
		}
		localID = uuid.NewString()
	}
	for _, id := range m.projectTasks {
		if id == localID {
			return "", ErrConflict
		}
	}
	if existing, ok := m.tasks[localID]; ok {
		if existing.ProjectKey != "" && !strings.EqualFold(existing.ProjectKey, k.Project) {
			return "", ErrConflict
		}
		if !strings.EqualFold(existing.TicketKey, k.Ticket) {
			return "", ErrConflict
		}
		existing.ProjectKey = k.Project
		existing.TicketKey = k.Ticket
		m.tasks[localID] = existing
		m.ensureHumanTaskSubscriptionLocked(localID, actor, m.nowUTC())
	} else {
		task, err := m.createTaskLocked(CreateTaskInput{ID: localID, ProjectKey: k.Project, Title: title, TicketKey: k.Ticket, CreatedBy: actor})
		if err != nil {
			return "", err
		}
		localID = task.ID
	}
	if m.projectTasks == nil {
		m.projectTasks = make(map[ProjectTaskKey]string)
	}
	m.projectTasks[k] = localID
	return localID, nil
}

func (s *PGStore) LookupProjectTask(ctx context.Context, k ProjectTaskKey) (string, error) {
	k = k.normalized()
	var id string
	err := s.pool.QueryRow(ctx, "SELECT id::text FROM tasks WHERE LOWER(project_key)=LOWER($1) AND LOWER(ticket_key)=LOWER($2)", k.Project, k.Ticket).Scan(&id)
	if err != nil {
		return "", missing(err)
	}
	return id, nil
}

func (s *PGStore) ResolveProjectTask(ctx context.Context, k ProjectTaskKey, title, actor, localID string) (string, error) {
	k = k.normalized()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	// Serialize creation of the namespace entry, including competing first opens.
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))", k.Project, k.Ticket); err != nil {
		return "", err
	}
	var id string
	err = tx.QueryRow(ctx, "SELECT id::text FROM tasks WHERE LOWER(project_key)=LOWER($1) AND LOWER(ticket_key)=LOWER($2)", k.Project, k.Ticket).Scan(&id)
	if err == nil {
		if localID != "" && localID != id {
			return "", ErrConflict
		}
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if localID == "" {
		var unbound bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks t
			WHERE upper(t.ticket_key)=$1 AND t.project_key='')`, k.Ticket).Scan(&unbound)
		if err != nil {
			return "", err
		}
		if unbound {
			return "", ErrConflict
		}
		localID = uuid.NewString()
	}
	_, err = tx.Exec(ctx, "INSERT INTO tasks(id,project_key,ticket_key,title,created_by) VALUES($1,$2,$3,$4,$5) ON CONFLICT(id) DO NOTHING", localID, k.Project, k.Ticket, title, actor)
	if err != nil {
		if isUniqueViolation(err) {
			return "", ErrConflict
		}
		return "", err
	}
	var curProject, ticket string
	if err = tx.QueryRow(ctx, "SELECT project_key, ticket_key FROM tasks WHERE id=$1 FOR UPDATE", localID).Scan(&curProject, &ticket); err != nil {
		return "", err
	}
	if curProject != "" && curProject != k.Project {
		return "", ErrConflict
	}
	if !strings.EqualFold(ticket, k.Ticket) {
		return "", ErrConflict
	}
	if curProject == "" || ticket != k.Ticket {
		if _, err = tx.Exec(ctx, "UPDATE tasks SET project_key=$1, ticket_key=$2 WHERE id=$3", k.Project, k.Ticket, localID); err != nil {
			if isUniqueViolation(err) {
				return "", ErrConflict
			}
			return "", err
		}
	}
	if taskUUID, parseErr := uuid.Parse(localID); parseErr == nil {
		if err := s.ensureHumanTaskSubscription(ctx, s.q.WithTx(tx), taskUUID, actor); err != nil {
			return "", err
		}
	}
	return localID, tx.Commit(ctx)
}
