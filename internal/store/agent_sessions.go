package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

const (
	AgentSessionStatusActive = "active"
	AgentSessionStatusIdle   = "idle"
	AgentSessionStatusEnded  = "ended"
)

var ErrAgentSessionInput = errors.New("invalid agent session input")

// AgentSession представляет первоклассную запись агентской сессии в control-plane.
type AgentSession struct {
	ID          string     `json:"id"`
	ActorID     string     `json:"actor_id"`
	AgentKind   string     `json:"agent_kind,omitempty"`
	RepoName    string     `json:"repo_name,omitempty"`
	WorktreeKey string     `json:"worktree_key,omitempty"`
	Status      string     `json:"status"`
	StartedAt   time.Time  `json:"started_at"`
	LastSeenAt  time.Time  `json:"last_seen_at"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
}

// AgentSessionFilter фильтрует список agent_sessions.
type AgentSessionFilter struct {
	ActorID    string
	Status     string
	ActiveOnly bool
	Limit      int
}

// AgentSessionRepository определяет CRUD/жизненный цикл agent_sessions для PGStore и MemoryStore.
type AgentSessionRepository interface {
	UpsertAgentSession(ctx context.Context, sess AgentSession) (AgentSession, error)
	GetAgentSession(ctx context.Context, sessionID string) (AgentSession, error)
	ListAgentSessions(ctx context.Context, filter AgentSessionFilter) ([]AgentSession, error)
	EndAgentSession(ctx context.Context, sessionID string) (AgentSession, error)
}

// Normalize проверяет и нормализует поля AgentSession.
func (s *AgentSession) Normalize() error {
	s.ID = contracts.SanitizeAgentSession(s.ID)
	if s.ID == "" {
		return ErrAgentSessionInput
	}
	s.ActorID = strings.TrimSpace(s.ActorID)
	if s.ActorID == "" {
		return ErrAgentSessionInput
	}
	s.AgentKind = contracts.SanitizeAgentKind(s.AgentKind)
	s.RepoName = strings.TrimSpace(s.RepoName)
	s.WorktreeKey = contracts.SanitizeWorktreeKey(s.WorktreeKey)
	s.Status = strings.ToLower(strings.TrimSpace(s.Status))
	if s.Status == "" {
		s.Status = AgentSessionStatusActive
	}
	switch s.Status {
	case AgentSessionStatusActive, AgentSessionStatusIdle, AgentSessionStatusEnded:
	default:
		return ErrAgentSessionInput
	}
	return nil
}
