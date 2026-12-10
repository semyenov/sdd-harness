package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func (m *MemoryStore) AcquireOrHeartbeatAgentLease(_ context.Context, lease AgentLease, ttl time.Duration, forceTakeover bool, callerIsAdmin bool) (AgentLease, error) {
	if err := lease.Normalize(); err != nil {
		return AgentLease{}, err
	}
	ttl = ClampAgentLeaseTTL(ttl)

	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.actors) > 0 {
		if _, ok := m.actors[lease.ActorID]; !ok {
			return AgentLease{}, ErrNotFound
		}
	}
	if lease.TaskID != "" {
		if _, ok := m.tasks[lease.TaskID]; !ok {
			return AgentLease{}, ErrNotFound
		}
	}
	if lease.WaitingPageID != "" {
		if _, ok := m.actionPages[lease.WaitingPageID]; !ok {
			return AgentLease{}, ErrNotFound
		}
	}
	if m.agentLeases == nil {
		m.agentLeases = make(map[string]AgentLease)
	}
	now := time.Now().UTC()
	if m.nowFn != nil {
		now = m.nowFn().UTC()
	}

	if existing, ok := m.agentLeases[lease.WorktreeKey]; ok {
		sameOwner := existing.ActorID == lease.ActorID && existing.SessionID == lease.SessionID
		if existing.IsActive(now) {
			if !forceTakeover && !sameOwner {
				return existing, ErrLeaseConflict
			}
			if forceTakeover && !callerIsAdmin && existing.ActorID != lease.ActorID {
				return existing, ErrLeaseForbidden
			}
		}
		if lease.RepoName == "" {
			lease.RepoName = existing.RepoName
		}
		if lease.Branch == "" {
			lease.Branch = existing.Branch
		}
		if !forceTakeover {
			if lease.TaskID == "" {
				lease.TaskID = existing.TaskID
			}
			if sameOwner && existing.State != AgentLeaseStateReleased {
				if lease.ParentWorktreeKey == "" {
					lease.ParentWorktreeKey = existing.ParentWorktreeKey
				}
				if lease.ParentSessionID == "" {
					lease.ParentSessionID = existing.ParentSessionID
				}
				if lease.Role == "" {
					lease.Role = existing.Role
				}
				if lease.WaitingPageID == "" {
					lease.WaitingPageID = existing.WaitingPageID
				}
				if lease.ConflictSummary == "" {
					lease.ConflictSummary = existing.ConflictSummary
				}
				if lease.ActivitySummary == "" {
					lease.ActivitySummary = existing.ActivitySummary
				}
				if lease.TaskProgress == "" {
					lease.TaskProgress = existing.TaskProgress
				}
			}
		}
	}

	if lease.ParentWorktreeKey != "" {
		cur := lease.ParentWorktreeKey
		for depth := 0; depth < 16 && cur != ""; depth++ {
			if cur == lease.WorktreeKey {
				return AgentLease{}, ErrLeaseInput
			}
			parent, ok := m.agentLeases[cur]
			if !ok || !parent.IsActive(now) {
				break
			}
			cur = parent.ParentWorktreeKey
		}
	}

	lease.HeartbeatAt = now
	lease.ExpiresAt = now.Add(ttl)
	lease.UpdatedAt = now
	sessStatus := AgentSessionStatusActive
	if lease.State == AgentLeaseStateIdle || lease.State == AgentLeaseStateReleased {
		sessStatus = AgentSessionStatusIdle
	}
	if _, err := m.upsertAgentSessionLocked(AgentSession{
		ID:          lease.SessionID,
		ActorID:     lease.ActorID,
		AgentKind:   lease.AgentKind,
		RepoName:    lease.RepoName,
		WorktreeKey: lease.WorktreeKey,
		Status:      sessStatus,
	}, now); err != nil {
		return AgentLease{}, err
	}
	m.agentLeases[lease.WorktreeKey] = lease
	return lease, nil
}

func (m *MemoryStore) ReleaseAgentLease(_ context.Context, worktreeKey string, callerActorID string, callerIsAdmin bool) (AgentLease, error) {
	key := contracts.SanitizeWorktreeKey(worktreeKey)
	if key == "" {
		return AgentLease{}, ErrLeaseInput
	}
	caller := strings.TrimSpace(callerActorID)
	if caller == "" && !callerIsAdmin {
		return AgentLease{}, ErrLeaseForbidden
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.agentLeases == nil {
		return AgentLease{}, ErrNotFound
	}
	existing, ok := m.agentLeases[key]
	if !ok {
		return AgentLease{}, ErrNotFound
	}
	if !callerIsAdmin && existing.ActorID != caller {
		return existing, ErrLeaseForbidden
	}
	now := time.Now().UTC()
	if m.nowFn != nil {
		now = m.nowFn().UTC()
	}
	existing.State = AgentLeaseStateReleased
	existing.WaitingPageID = ""
	existing.ActivitySummary = ""
	existing.TaskProgress = ""
	if existing.ExpiresAt.After(now) {
		existing.ExpiresAt = now
	}
	existing.UpdatedAt = now
	m.agentLeases[key] = existing
	if m.agentSessions != nil {
		hasOtherActive := false
		for otherKey, other := range m.agentLeases {
			if otherKey != key && other.SessionID == existing.SessionID && other.IsActive(now) {
				hasOtherActive = true
				break
			}
		}
		if !hasOtherActive {
			if sess, ok := m.agentSessions[existing.SessionID]; ok && sess.Status != AgentSessionStatusEnded {
				sess.Status = AgentSessionStatusIdle
				sess.LastSeenAt = now
				m.agentSessions[existing.SessionID] = sess
			}
		}
	}
	return existing, nil
}

func (m *MemoryStore) GetAgentLease(_ context.Context, worktreeKey string) (AgentLease, error) {
	key := contracts.SanitizeWorktreeKey(worktreeKey)
	if key == "" {
		return AgentLease{}, ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.agentLeases == nil {
		return AgentLease{}, ErrNotFound
	}
	existing, ok := m.agentLeases[key]
	if !ok {
		return AgentLease{}, ErrNotFound
	}
	return existing, nil
}

func (m *MemoryStore) ListAgentLeases(_ context.Context, filter AgentLeaseFilter) ([]AgentLease, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	now := time.Now().UTC()
	if m.nowFn != nil {
		now = m.nowFn().UTC()
	}
	taskID := strings.TrimSpace(filter.TaskID)
	if taskID != "" {
		parsed, err := uuid.Parse(taskID)
		if err != nil {
			return []AgentLease{}, nil
		}
		taskID = parsed.String()
	}
	actorID := strings.TrimSpace(filter.ActorID)
	parentKey := contracts.SanitizeWorktreeKey(filter.ParentWorktreeKey)
	if strings.TrimSpace(filter.ParentWorktreeKey) != "" && parentKey == "" {
		return []AgentLease{}, nil
	}

	out := make([]AgentLease, 0, len(m.agentLeases))
	for _, l := range m.agentLeases {
		if filter.ActiveOnly && !l.IsActive(now) {
			continue
		}
		if taskID != "" && l.TaskID != taskID {
			continue
		}
		if actorID != "" && l.ActorID != actorID {
			continue
		}
		if parentKey != "" && l.ParentWorktreeKey != parentKey {
			continue
		}
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].WorktreeKey < out[j].WorktreeKey
	})
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
