package store

import (
	"context"
	"errors"
	"strconv"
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
	WorktreeKey       string             `json:"worktree_key"`
	ParentWorktreeKey string             `json:"parent_worktree_key,omitempty"`
	ParentSessionID   string             `json:"parent_session_id,omitempty"`
	Role              string             `json:"role,omitempty"`
	TaskID            string             `json:"task_id,omitempty"`
	RepoName          string             `json:"repo_name,omitempty"`
	Branch            string             `json:"branch,omitempty"`
	ActorID           string             `json:"actor_id"`
	AgentKind         string             `json:"agent_kind,omitempty"`
	SessionID         string             `json:"session_id"`
	Phase             contracts.SDDPhase `json:"phase"`
	State             string             `json:"state"`
	WaitingPageID     string             `json:"waiting_page_id,omitempty"`
	ConflictSummary   string             `json:"conflict_summary,omitempty"`
	ActivitySummary   string             `json:"activity_summary,omitempty"`
	TaskProgress      string             `json:"task_progress,omitempty"`
	HeartbeatAt       time.Time          `json:"heartbeat_at"`
	ExpiresAt         time.Time          `json:"expires_at"`
	UpdatedAt         time.Time          `json:"updated_at"`
}

// AgentLeaseFilter фильтрует список agent_leases.
type AgentLeaseFilter struct {
	ActiveOnly        bool
	TaskID            string
	ActorID           string
	ParentWorktreeKey string
	Limit             int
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
	if strings.TrimSpace(l.ParentWorktreeKey) != "" {
		l.ParentWorktreeKey = contracts.SanitizeWorktreeKey(l.ParentWorktreeKey)
		if l.ParentWorktreeKey == "" || l.ParentWorktreeKey == l.WorktreeKey {
			return ErrLeaseInput
		}
	} else {
		l.ParentWorktreeKey = ""
	}
	if strings.TrimSpace(l.ParentSessionID) != "" {
		l.ParentSessionID = contracts.SanitizeAgentSession(l.ParentSessionID)
		if l.ParentSessionID == "" {
			return ErrLeaseInput
		}
	} else {
		l.ParentSessionID = ""
	}
	l.Role = strings.ToLower(strings.TrimSpace(l.Role))
	if l.Role != "" && !isValidLeaseRole(l.Role) {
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
	l.ActivitySummary = NormalizeLeaseActivitySummary(l.ActivitySummary)
	l.TaskProgress = strings.TrimSpace(l.TaskProgress)
	if l.TaskProgress != "" {
		if utf8.RuneCountInString(l.TaskProgress) > 32 || !isValidLeaseTaskProgress(l.TaskProgress) {
			return ErrLeaseInput
		}
	}
	return nil
}

// NormalizeLeaseActivitySummary удаляет управляющие символы, схлопывает пробелы и усекает строку до 160 рун.
func NormalizeLeaseActivitySummary(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f:
			continue
		default:
			b.WriteRune(r)
		}
	}
	cleaned := strings.Join(strings.Fields(b.String()), " ")
	if utf8.RuneCountInString(cleaned) > 160 {
		runes := []rune(cleaned)
		cleaned = string(runes[:160])
	}
	return cleaned
}

func isValidLeaseTaskProgress(s string) bool {
	parts := strings.Split(s, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	for _, p := range parts {
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return false
			}
		}
	}
	done, err := strconv.Atoi(parts[0])
	if err != nil || done < 0 {
		return false
	}
	total, err := strconv.Atoi(parts[1])
	if err != nil || total <= 0 || done > total {
		return false
	}
	return true
}

func isValidLeaseRole(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isDigit && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
