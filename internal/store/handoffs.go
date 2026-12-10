package store

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

const (
	TaskHandoffStatusOpen      = "open"
	TaskHandoffStatusAccepted  = "accepted"
	TaskHandoffStatusCompleted = "completed"
	TaskHandoffStatusDeclined  = "declined"

	MaxHandoffContextRefs = 16
)

var (
	ErrHandoffInput             = errors.New("invalid task handoff input")
	ErrHandoffInvalidTransition = errors.New("invalid task handoff status transition")
)

// TaskHandoff фиксирует формальную передачу задачи между участниками/агентами.
type TaskHandoff struct {
	ID               string     `json:"id"`
	TaskID           string     `json:"task_id"`
	FromActorID      string     `json:"from_actor_id"`
	FromExecutorKind string     `json:"from_executor_kind"`
	FromAgentKind    string     `json:"from_agent_kind,omitempty"`
	FromSessionID    string     `json:"from_session_id,omitempty"`
	ToActorID        string     `json:"to_actor_id"`
	Capability       string     `json:"capability,omitempty"`
	WorktreeKey      string     `json:"worktree_key,omitempty"`
	TransferLease    bool       `json:"transfer_lease"`
	Status           string     `json:"status"`
	Summary          string     `json:"summary"`
	ContextRefs      []string   `json:"context_refs,omitempty"`
	ResolutionNote   string     `json:"resolution_note,omitempty"`
	AcceptedBy       string     `json:"accepted_by,omitempty"`
	AcceptedAt       *time.Time `json:"accepted_at,omitempty"`
	ResolvedBy       string     `json:"resolved_by,omitempty"`
	ResolvedAt       *time.Time `json:"resolved_at,omitempty"`
	MessageID        string     `json:"message_id,omitempty"`
	IdempotencyKey   string     `json:"idempotency_key,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// TaskHandoffFilter фильтрует список передач задач.
type TaskHandoffFilter struct {
	TaskID      string
	FromActorID string
	ToActorID   string
	Status      string
	Limit       int
}

// AcceptTaskHandoffInput задает параметры атомарного принятия передачи задачи.
type AcceptTaskHandoffInput struct {
	HandoffID     string
	ActingActorID string
	CallerIsAdmin bool
	AgentKind     string
	SessionID     string
	Note          string
	LeaseTTL      time.Duration
}

// AcceptTaskHandoffResult возвращает обновленный handoff, задачу и статус переноса аренды.
type AcceptTaskHandoffResult struct {
	Handoff              TaskHandoff    `json:"handoff"`
	Task                 contracts.Task `json:"task"`
	LeaseTransferred     bool           `json:"lease_transferred"`
	LeaseReleased        bool           `json:"lease_released"`
	LeaseTransferSkipped bool           `json:"lease_transfer_skipped"`
}

// TaskHandoffRepository определяет операции с жизненным циклом task_handoffs для PGStore и MemoryStore.
type TaskHandoffRepository interface {
	CreateTaskHandoff(ctx context.Context, h TaskHandoff) (TaskHandoff, bool, error)
	SetTaskHandoffMessageID(ctx context.Context, handoffID, messageID string) error
	GetTaskHandoff(ctx context.Context, id string) (TaskHandoff, error)
	ListTaskHandoffs(ctx context.Context, filter TaskHandoffFilter) ([]TaskHandoff, error)
	AcceptTaskHandoff(ctx context.Context, input AcceptTaskHandoffInput) (AcceptTaskHandoffResult, error)
	CompleteTaskHandoff(ctx context.Context, id, actingActorID, note string) (TaskHandoff, error)
	DeclineTaskHandoff(ctx context.Context, id, actingActorID, note string) (TaskHandoff, error)
}

func handoffIdempotencyMatches(existing, incoming TaskHandoff) bool {
	if existing.FromActorID != incoming.FromActorID ||
		existing.ToActorID != incoming.ToActorID ||
		existing.Capability != incoming.Capability ||
		existing.WorktreeKey != incoming.WorktreeKey ||
		existing.TransferLease != incoming.TransferLease ||
		existing.Summary != incoming.Summary ||
		len(existing.ContextRefs) != len(incoming.ContextRefs) {
		return false
	}
	for i := range existing.ContextRefs {
		if existing.ContextRefs[i] != incoming.ContextRefs[i] {
			return false
		}
	}
	return true
}

// NormalizeHandoffContextRefs очищает и проверяет список ссылок контекста (относительные пути/идентификаторы).
func NormalizeHandoffContextRefs(refs []string) ([]string, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	if len(refs) > MaxHandoffContextRefs {
		return nil, ErrHandoffInput
	}
	seen := make(map[string]struct{}, len(refs))
	out := make([]string, 0, len(refs))
	for _, raw := range refs {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			continue
		}
		if utf8.RuneCountInString(ref) > 256 {
			return nil, ErrHandoffInput
		}
		if strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "~") || strings.Contains(ref, "\\") {
			return nil, ErrHandoffInput
		}
		for _, r := range ref {
			if unicode.IsControl(r) {
				return nil, ErrHandoffInput
			}
		}
		if strings.Contains(ref, "://") {
			// Разрешаем только логические ссылки viking:// без traversal.
			if !strings.HasPrefix(ref, "viking://") {
				return nil, ErrHandoffInput
			}
		} else if strings.Contains(ref, ":") {
			return nil, ErrHandoffInput
		}
		for seg := range strings.SplitSeq(ref, "/") {
			if seg == ".." {
				return nil, ErrHandoffInput
			}
		}
		if _, dup := seen[ref]; dup {
			continue
		}
		seen[ref] = struct{}{}
		out = append(out, ref)
	}
	return out, nil
}

// Normalize и Validate проверяют и канонизируют TaskHandoff перед записью.
func (h *TaskHandoff) Normalize() error {
	h.ID = strings.TrimSpace(h.ID)
	if h.ID != "" {
		parsed, err := uuid.Parse(h.ID)
		if err != nil {
			return ErrHandoffInput
		}
		h.ID = parsed.String()
	}
	h.TaskID = strings.TrimSpace(h.TaskID)
	parsedTask, err := uuid.Parse(h.TaskID)
	if err != nil {
		return ErrHandoffInput
	}
	h.TaskID = parsedTask.String()

	h.FromActorID = strings.TrimSpace(h.FromActorID)
	h.ToActorID = strings.TrimSpace(h.ToActorID)
	if h.FromActorID == "" || h.ToActorID == "" || h.FromActorID == h.ToActorID {
		return ErrHandoffInput
	}
	h.FromExecutorKind = strings.TrimSpace(h.FromExecutorKind)
	if h.FromExecutorKind == "" {
		h.FromExecutorKind = string(contracts.ExecutorHuman)
	}
	if h.FromExecutorKind != string(contracts.ExecutorHuman) && h.FromExecutorKind != string(contracts.ExecutorAgent) {
		return ErrHandoffInput
	}
	h.FromAgentKind = strings.TrimSpace(h.FromAgentKind)
	h.FromSessionID = strings.TrimSpace(h.FromSessionID)
	h.Capability = strings.TrimSpace(h.Capability)
	if h.WorktreeKey != "" {
		h.WorktreeKey = contracts.SanitizeWorktreeKey(h.WorktreeKey)
		if h.WorktreeKey == "" {
			return ErrHandoffInput
		}
	}
	if h.TransferLease && h.WorktreeKey == "" {
		return ErrHandoffInput
	}
	h.Status = strings.TrimSpace(h.Status)
	if h.Status == "" {
		h.Status = TaskHandoffStatusOpen
	}
	switch h.Status {
	case TaskHandoffStatusOpen, TaskHandoffStatusAccepted, TaskHandoffStatusCompleted, TaskHandoffStatusDeclined:
	default:
		return ErrHandoffInput
	}
	h.Summary = strings.TrimSpace(h.Summary)
	if h.Summary == "" || utf8.RuneCountInString(h.Summary) > 4000 {
		return ErrHandoffInput
	}
	refs, err := NormalizeHandoffContextRefs(h.ContextRefs)
	if err != nil {
		return err
	}
	h.ContextRefs = refs
	h.ResolutionNote = strings.TrimSpace(h.ResolutionNote)
	if utf8.RuneCountInString(h.ResolutionNote) > 2000 {
		return ErrHandoffInput
	}
	h.IdempotencyKey = strings.TrimSpace(h.IdempotencyKey)
	if utf8.RuneCountInString(h.IdempotencyKey) > 128 || utf8.RuneCountInString(h.Capability) > 128 {
		return ErrHandoffInput
	}
	h.MessageID = strings.TrimSpace(h.MessageID)
	if h.MessageID != "" {
		parsedMsg, err := uuid.Parse(h.MessageID)
		if err != nil {
			return ErrHandoffInput
		}
		h.MessageID = parsedMsg.String()
	}
	return nil
}
