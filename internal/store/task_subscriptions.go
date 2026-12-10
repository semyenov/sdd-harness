package store

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

const (
	TaskSubscriptionSourceAuto   = "auto"
	TaskSubscriptionSourceManual = "manual"
)

// TaskSubscription описывает подписку человека или ИИ-агента на тред задачи.
type TaskSubscription struct {
	TaskID            string    `json:"task_id"`
	SubscriberAddress string    `json:"subscriber_address"`
	SubscriberKind    string    `json:"subscriber_kind"` // human | agent
	ActorID           string    `json:"actor_id"`
	SessionID         string    `json:"session_id,omitempty"`
	WorktreeKey       string    `json:"worktree_key,omitempty"`
	Source            string    `json:"source"` // auto | manual
	CreatedAt         time.Time `json:"created_at"`
}

// TaskSubscriptionInput описывает входные данные для идемпотентной подписки на задачу.
type TaskSubscriptionInput struct {
	TaskID            string
	SubscriberAddress string
	ActorID           string
	SessionID         string
	WorktreeKey       string
	Source            string
}

func normalizeTaskSubscriptionInput(in TaskSubscriptionInput) (uuid.UUID, TaskSubscription, error) {
	taskUUID, err := uuid.Parse(strings.TrimSpace(in.TaskID))
	if err != nil {
		return uuid.Nil, TaskSubscription{}, fmt.Errorf("invalid task_id: %w", err)
	}
	parsed, err := contracts.ParseMailAddress(in.SubscriberAddress)
	if err != nil {
		return uuid.Nil, TaskSubscription{}, fmt.Errorf("invalid subscriber_address: %w", err)
	}
	if parsed.Kind != contracts.MailRecipientHuman && parsed.Kind != contracts.MailRecipientAgent {
		return uuid.Nil, TaskSubscription{}, fmt.Errorf("subscriber_address must be human or agent: %w", contracts.ErrInvalidMailAddress)
	}
	actorID := strings.TrimSpace(in.ActorID)
	if actorID == "" && parsed.Kind == contracts.MailRecipientHuman {
		actorID = parsed.Local
	}
	if actorID == "" {
		return uuid.Nil, TaskSubscription{}, errors.New("actor_id is required")
	}
	source := strings.ToLower(strings.TrimSpace(in.Source))
	if source != TaskSubscriptionSourceManual {
		source = TaskSubscriptionSourceAuto
	}
	wt := contracts.SanitizeWorktreeKey(in.WorktreeKey)
	if wt == "" && parsed.Kind == contracts.MailRecipientAgent {
		wt = contracts.SanitizeWorktreeKey(parsed.Target)
	}
	return taskUUID, TaskSubscription{
		TaskID:            taskUUID.String(),
		SubscriberAddress: parsed.Raw,
		SubscriberKind:    parsed.Kind,
		ActorID:           actorID,
		SessionID:         contracts.SanitizeAgentSession(in.SessionID),
		WorktreeKey:       wt,
		Source:            source,
	}, nil
}
