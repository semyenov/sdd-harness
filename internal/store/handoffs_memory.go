package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

func cloneTaskHandoff(h TaskHandoff) TaskHandoff {
	cp := h
	if len(h.ContextRefs) > 0 {
		cp.ContextRefs = append([]string(nil), h.ContextRefs...)
	}
	if h.AcceptedAt != nil {
		t := *h.AcceptedAt
		cp.AcceptedAt = &t
	}
	if h.ResolvedAt != nil {
		t := *h.ResolvedAt
		cp.ResolvedAt = &t
	}
	return cp
}

func (m *MemoryStore) CreateTaskHandoff(_ context.Context, h TaskHandoff) (TaskHandoff, bool, error) {
	if err := h.Normalize(); err != nil {
		return TaskHandoff{}, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.tasks[h.TaskID]; !ok {
		return TaskHandoff{}, false, ErrNotFound
	}
	if len(m.actors) > 0 {
		if _, ok := m.actors[h.FromActorID]; !ok {
			return TaskHandoff{}, false, ErrNotFound
		}
		if _, ok := m.actors[h.ToActorID]; !ok {
			return TaskHandoff{}, false, ErrNotFound
		}
	}
	if m.taskHandoffs == nil {
		m.taskHandoffs = make(map[string]TaskHandoff)
	}
	if m.taskHandoffIdem == nil {
		m.taskHandoffIdem = make(map[string]string)
	}
	if h.IdempotencyKey != "" {
		key := h.TaskID + "\x00" + h.IdempotencyKey
		if existingID, ok := m.taskHandoffIdem[key]; ok {
			existing := m.taskHandoffs[existingID]
			if existing.ToActorID != h.ToActorID || existing.Summary != h.Summary {
				return TaskHandoff{}, false, ErrConflict
			}
			return cloneTaskHandoff(existing), false, nil
		}
	}
	if h.ID == "" {
		h.ID = uuid.NewString()
	} else if _, dup := m.taskHandoffs[h.ID]; dup {
		return TaskHandoff{}, false, ErrConflict
	}
	now := time.Now().UTC()
	if m.nowFn != nil {
		now = m.nowFn().UTC()
	}
	if h.CreatedAt.IsZero() {
		h.CreatedAt = now
	}
	if h.UpdatedAt.IsZero() {
		h.UpdatedAt = h.CreatedAt
	}
	stored := cloneTaskHandoff(h)
	m.taskHandoffs[stored.ID] = stored
	if stored.IdempotencyKey != "" {
		m.taskHandoffIdem[stored.TaskID+"\x00"+stored.IdempotencyKey] = stored.ID
	}
	return cloneTaskHandoff(stored), true, nil
}

func (m *MemoryStore) GetTaskHandoff(_ context.Context, id string) (TaskHandoff, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return TaskHandoff{}, ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	h, ok := m.taskHandoffs[parsed.String()]
	if !ok {
		return TaskHandoff{}, ErrNotFound
	}
	return cloneTaskHandoff(h), nil
}

func (m *MemoryStore) ListTaskHandoffs(_ context.Context, filter TaskHandoffFilter) ([]TaskHandoff, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	taskID := strings.TrimSpace(filter.TaskID)
	if taskID != "" {
		parsed, err := uuid.Parse(taskID)
		if err != nil {
			return []TaskHandoff{}, nil
		}
		taskID = parsed.String()
	}
	from := strings.TrimSpace(filter.FromActorID)
	to := strings.TrimSpace(filter.ToActorID)
	status := strings.TrimSpace(filter.Status)

	out := make([]TaskHandoff, 0, len(m.taskHandoffs))
	for _, h := range m.taskHandoffs {
		if taskID != "" && h.TaskID != taskID {
			continue
		}
		if from != "" && h.FromActorID != from {
			continue
		}
		if to != "" && h.ToActorID != to {
			continue
		}
		if status != "" && h.Status != status {
			continue
		}
		out = append(out, cloneTaskHandoff(h))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) AcceptTaskHandoff(_ context.Context, input AcceptTaskHandoffInput) (AcceptTaskHandoffResult, error) {
	parsedID, err := uuid.Parse(strings.TrimSpace(input.HandoffID))
	if err != nil {
		return AcceptTaskHandoffResult{}, ErrNotFound
	}
	actingActorID := strings.TrimSpace(input.ActingActorID)
	if actingActorID == "" {
		return AcceptTaskHandoffResult{}, ErrHandoffInput
	}
	note := strings.TrimSpace(input.Note)

	m.mu.Lock()
	defer m.mu.Unlock()

	h, ok := m.taskHandoffs[parsedID.String()]
	if !ok {
		return AcceptTaskHandoffResult{}, ErrNotFound
	}
	if h.Status != TaskHandoffStatusOpen {
		return AcceptTaskHandoffResult{}, ErrHandoffInvalidTransition
	}
	t, ok := m.tasks[h.TaskID]
	if !ok {
		return AcceptTaskHandoffResult{}, ErrNotFound
	}
	now := time.Now().UTC()
	if m.nowFn != nil {
		now = m.nowFn().UTC()
	}

	h.Status = TaskHandoffStatusAccepted
	h.AcceptedBy = actingActorID
	h.AcceptedAt = &now
	if note != "" {
		h.ResolutionNote = note
	}
	h.UpdatedAt = now
	m.taskHandoffs[h.ID] = cloneTaskHandoff(h)

	t.AssigneeActorID = h.ToActorID
	t.Revision++
	t.UpdatedAt = now
	m.tasks[t.ID] = t

	var res AcceptTaskHandoffResult
	if h.TransferLease && h.WorktreeKey != "" {
		if lease, exists := m.agentLeases[h.WorktreeKey]; exists {
			activeThirdParty := lease.IsActive(now) &&
				lease.ActorID != h.FromActorID &&
				lease.ActorID != h.ToActorID &&
				!input.CallerIsAdmin
			if activeThirdParty {
				res.LeaseTransferSkipped = true
			} else if strings.TrimSpace(input.SessionID) != "" {
				ttl := ClampAgentLeaseTTL(input.LeaseTTL)
				lease.ActorID = h.ToActorID
				lease.AgentKind = strings.TrimSpace(input.AgentKind)
				lease.SessionID = strings.TrimSpace(input.SessionID)
				lease.State = AgentLeaseStateWorking
				lease.HeartbeatAt = now
				lease.ExpiresAt = now.Add(ttl)
				lease.UpdatedAt = now
				m.agentLeases[h.WorktreeKey] = lease
				res.LeaseTransferred = true
			} else {
				lease.State = AgentLeaseStateReleased
				lease.ExpiresAt = now
				lease.UpdatedAt = now
				m.agentLeases[h.WorktreeKey] = lease
				res.LeaseReleased = true
			}
		}
	}

	res.Handoff = cloneTaskHandoff(h)
	res.Task = t
	return res, nil
}

func (m *MemoryStore) CompleteTaskHandoff(_ context.Context, id, actingActorID, note string) (TaskHandoff, error) {
	parsedID, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return TaskHandoff{}, ErrNotFound
	}
	actingActorID = strings.TrimSpace(actingActorID)
	if actingActorID == "" {
		return TaskHandoff{}, ErrHandoffInput
	}
	note = strings.TrimSpace(note)

	m.mu.Lock()
	defer m.mu.Unlock()
	h, ok := m.taskHandoffs[parsedID.String()]
	if !ok {
		return TaskHandoff{}, ErrNotFound
	}
	if h.Status != TaskHandoffStatusAccepted {
		return TaskHandoff{}, ErrHandoffInvalidTransition
	}
	now := time.Now().UTC()
	if m.nowFn != nil {
		now = m.nowFn().UTC()
	}
	h.Status = TaskHandoffStatusCompleted
	h.ResolvedBy = actingActorID
	h.ResolvedAt = &now
	if note != "" {
		h.ResolutionNote = note
	}
	h.UpdatedAt = now
	m.taskHandoffs[h.ID] = cloneTaskHandoff(h)
	return cloneTaskHandoff(h), nil
}

func (m *MemoryStore) DeclineTaskHandoff(_ context.Context, id, actingActorID, note string) (TaskHandoff, error) {
	parsedID, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return TaskHandoff{}, ErrNotFound
	}
	actingActorID = strings.TrimSpace(actingActorID)
	if actingActorID == "" {
		return TaskHandoff{}, ErrHandoffInput
	}
	note = strings.TrimSpace(note)

	m.mu.Lock()
	defer m.mu.Unlock()
	h, ok := m.taskHandoffs[parsedID.String()]
	if !ok {
		return TaskHandoff{}, ErrNotFound
	}
	if h.Status != TaskHandoffStatusOpen {
		return TaskHandoff{}, ErrHandoffInvalidTransition
	}
	now := time.Now().UTC()
	if m.nowFn != nil {
		now = m.nowFn().UTC()
	}
	h.Status = TaskHandoffStatusDeclined
	h.ResolvedBy = actingActorID
	h.ResolvedAt = &now
	if note != "" {
		h.ResolutionNote = note
	}
	h.UpdatedAt = now
	m.taskHandoffs[h.ID] = cloneTaskHandoff(h)
	return cloneTaskHandoff(h), nil
}
