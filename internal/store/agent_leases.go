package store

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

const (
	AgentLeaseStateWorking      = "working"
	AgentLeaseStateWaitingHuman = "waiting_human"
	AgentLeaseStateIdle         = "idle"
	AgentLeaseStateReleased     = "released"

	DefaultAgentLeaseTTL = 120 * time.Second
	MinAgentLeaseTTL     = 15 * time.Second
	MaxAgentLeaseTTL     = 600 * time.Second
)

var (
	ErrLeaseConflict  = errors.New("worktree lease held by another active session")
	ErrLeaseForbidden = errors.New("only lease owner or admin can modify this lease")
	ErrLeaseInput     = errors.New("invalid agent lease input")
)

// AgentLease отражает владение и живой статус сессии агента на логическом worktree_key.
type AgentLease struct {
	WorktreeKey     string             `json:"worktree_key"`
	TaskID          string             `json:"task_id,omitempty"`
	RepoName        string             `json:"repo_name,omitempty"`
	Branch          string             `json:"branch,omitempty"`
	ActorID         string             `json:"actor_id"`
	AgentKind       string             `json:"agent_kind,omitempty"`
	SessionID       string             `json:"session_id"`
	Phase           contracts.SDDPhase `json:"phase"`
	State           string             `json:"state"`
	WaitingPageID   string             `json:"waiting_page_id,omitempty"`
	ConflictSummary string             `json:"conflict_summary,omitempty"`
	HeartbeatAt     time.Time          `json:"heartbeat_at"`
	ExpiresAt       time.Time          `json:"expires_at"`
	UpdatedAt       time.Time          `json:"updated_at"`
}

// AgentLeaseFilter фильтрует список agent_leases.
type AgentLeaseFilter struct {
	ActiveOnly bool
	TaskID     string
	ActorID    string
	Limit      int
}

// AgentLeaseRepository определяет операции владения worktree для PGStore и MemoryStore.
type AgentLeaseRepository interface {
	AcquireOrHeartbeatAgentLease(ctx context.Context, lease AgentLease, ttl time.Duration, forceTakeover bool, callerIsAdmin bool) (AgentLease, error)
	ReleaseAgentLease(ctx context.Context, worktreeKey string, callerActorID string, callerIsAdmin bool) (AgentLease, error)
	GetAgentLease(ctx context.Context, worktreeKey string) (AgentLease, error)
	ListAgentLeases(ctx context.Context, filter AgentLeaseFilter) ([]AgentLease, error)
}

// ClampAgentLeaseTTL приводит TTL lease к безопасному диапазону [15s..600s].
func ClampAgentLeaseTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return DefaultAgentLeaseTTL
	}
	if ttl < MinAgentLeaseTTL {
		return MinAgentLeaseTTL
	}
	if ttl > MaxAgentLeaseTTL {
		return MaxAgentLeaseTTL
	}
	return ttl
}

// IsActive сообщает, активен ли lease в момент времени now.
func (l AgentLease) IsActive(now time.Time) bool {
	if l.State == AgentLeaseStateReleased {
		return false
	}
	return l.ExpiresAt.After(now)
}

// Normalize проверяет и нормализует поля AgentLease.
func (l *AgentLease) Normalize() error {
	l.WorktreeKey = contracts.SanitizeWorktreeKey(l.WorktreeKey)
	if l.WorktreeKey == "" {
		return ErrLeaseInput
	}
	l.ActorID = strings.TrimSpace(l.ActorID)
	if l.ActorID == "" {
		return ErrLeaseInput
	}
	l.SessionID = contracts.SanitizeAgentSession(l.SessionID)
	if l.SessionID == "" {
		return ErrLeaseInput
	}
	l.AgentKind = contracts.SanitizeAgentKind(l.AgentKind)
	l.RepoName = strings.TrimSpace(l.RepoName)
	if l.RepoName != "" && contracts.SanitizeWorktreeKey(l.RepoName) == "" {
		return ErrLeaseInput
	}
	l.Branch = strings.TrimSpace(l.Branch)
	if l.Branch != "" && contracts.SanitizeWorktreeKey(l.Branch) == "" {
		return ErrLeaseInput
	}
	if l.TaskID = strings.TrimSpace(l.TaskID); l.TaskID != "" {
		parsed, err := uuid.Parse(l.TaskID)
		if err != nil {
			return ErrLeaseInput
		}
		l.TaskID = parsed.String()
	}
	if l.WaitingPageID = strings.TrimSpace(l.WaitingPageID); l.WaitingPageID != "" {
		parsed, err := uuid.Parse(l.WaitingPageID)
		if err != nil {
			return ErrLeaseInput
		}
		l.WaitingPageID = parsed.String()
	}
	if l.Phase == "" {
		l.Phase = contracts.PhaseSpec
	}
	if !contracts.IsValidSDDPhase(l.Phase) {
		return ErrLeaseInput
	}
	l.State = strings.ToLower(strings.TrimSpace(l.State))
	if l.State == "" {
		l.State = AgentLeaseStateWorking
	}
	switch l.State {
	case AgentLeaseStateWorking, AgentLeaseStateWaitingHuman, AgentLeaseStateIdle, AgentLeaseStateReleased:
	default:
		return ErrLeaseInput
	}
	l.ConflictSummary = strings.TrimSpace(l.ConflictSummary)
	if utf8.RuneCountInString(l.ConflictSummary) > 300 {
		runes := []rune(l.ConflictSummary)
		l.ConflictSummary = string(runes[:300])
	}
	return nil
}
