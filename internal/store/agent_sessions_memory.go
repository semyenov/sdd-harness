package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func cloneAgentSession(s AgentSession) AgentSession {
	if s.EndedAt != nil {
		t := *s.EndedAt
		s.EndedAt = &t
	}
	return s
}

func (m *MemoryStore) upsertAgentSessionLocked(sess AgentSession, now time.Time) (AgentSession, error) {
	if m.agentSessions == nil {
		m.agentSessions = make(map[string]AgentSession)
	}
	existing, exists := m.agentSessions[sess.ID]
	if exists {
		if existing.ActorID != sess.ActorID {
			return AgentSession{}, ErrConflict
		}
		if sess.AgentKind == "" {
			sess.AgentKind = existing.AgentKind
		}
		if sess.RepoName == "" {
			sess.RepoName = existing.RepoName
		}
		if sess.WorktreeKey == "" {
			sess.WorktreeKey = existing.WorktreeKey
		}
		sess.StartedAt = existing.StartedAt
	} else if sess.StartedAt.IsZero() {
		sess.StartedAt = now
	}
	sess.LastSeenAt = now
	if sess.Status == AgentSessionStatusEnded {
		if exists && existing.EndedAt != nil {
			t := *existing.EndedAt
			sess.EndedAt = &t
		} else if sess.EndedAt != nil {
			t := sess.EndedAt.UTC()
			sess.EndedAt = &t
		} else {
			t := now
			sess.EndedAt = &t
		}
	} else {
		sess.EndedAt = nil
	}
	stored := cloneAgentSession(sess)
	m.agentSessions[sess.ID] = stored
	return cloneAgentSession(stored), nil
}

func (m *MemoryStore) UpsertAgentSession(_ context.Context, sess AgentSession) (AgentSession, error) {
	if err := sess.Normalize(); err != nil {
		return AgentSession{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.actors) > 0 {
		if _, ok := m.actors[sess.ActorID]; !ok {
			return AgentSession{}, ErrNotFound
		}
	}
	now := time.Now().UTC()
	if m.nowFn != nil {
		now = m.nowFn().UTC()
	}
	return m.upsertAgentSessionLocked(sess, now)
}

func (m *MemoryStore) GetAgentSession(_ context.Context, sessionID string) (AgentSession, error) {
	id := contracts.SanitizeAgentSession(sessionID)
	if id == "" {
		return AgentSession{}, ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.agentSessions == nil {
		return AgentSession{}, ErrNotFound
	}
	sess, ok := m.agentSessions[id]
	if !ok {
		return AgentSession{}, ErrNotFound
	}
	return cloneAgentSession(sess), nil
}

func (m *MemoryStore) ListAgentSessions(_ context.Context, filter AgentSessionFilter) ([]AgentSession, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	actorID := strings.TrimSpace(filter.ActorID)
	status := strings.ToLower(strings.TrimSpace(filter.Status))
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	out := make([]AgentSession, 0, len(m.agentSessions))
	for _, s := range m.agentSessions {
		if actorID != "" && s.ActorID != actorID {
			continue
		}
		if status != "" && s.Status != status {
			continue
		}
		if filter.ActiveOnly && s.Status == AgentSessionStatusEnded {
			continue
		}
		out = append(out, cloneAgentSession(s))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastSeenAt.Equal(out[j].LastSeenAt) {
			return out[i].LastSeenAt.After(out[j].LastSeenAt)
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) EndAgentSession(_ context.Context, sessionID string) (AgentSession, error) {
	id := contracts.SanitizeAgentSession(sessionID)
	if id == "" {
		return AgentSession{}, ErrNotFound
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.agentSessions == nil {
		return AgentSession{}, ErrNotFound
	}
	existing, ok := m.agentSessions[id]
	if !ok {
		return AgentSession{}, ErrNotFound
	}
	now := time.Now().UTC()
	if m.nowFn != nil {
		now = m.nowFn().UTC()
	}
	existing.Status = AgentSessionStatusEnded
	existing.LastSeenAt = now
	if existing.EndedAt == nil {
		t := now
		existing.EndedAt = &t
	}
	stored := cloneAgentSession(existing)
	m.agentSessions[id] = stored
	return cloneAgentSession(stored), nil
}
