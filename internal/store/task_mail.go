package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	AudienceTeam       = "team"
	AudienceRestricted = "restricted"

	TaskMessageAuthorHuman  = "human"
	TaskMessageAuthorAgent  = "agent"
	TaskMessageAuthorSystem = "system"

	TaskMessageKindQuestion     = "question"
	TaskMessageKindReply        = "reply"
	TaskMessageKindHandoff      = "handoff"
	TaskMessageKindDecisionNote = "decision_note"

	DefaultAgentMailHourlyQuota = 20
)

var (
	ErrTaskMessageInput = errors.New("invalid task message payload")
	ErrRateLimited      = errors.New("rate limit exceeded")
)

// TaskMessage представляет одну неизменяемую реплику в асинхронном треде командной задачи.
type TaskMessage struct {
	ID               string    `json:"id"`
	TaskID           string    `json:"task_id"`
	ParentID         string    `json:"parent_id,omitempty"`
	IdempotencyKey   string    `json:"idempotency_key,omitempty"`
	AuthorActorID    string    `json:"author_actor_id"`
	AuthorKind       string    `json:"author_kind"`
	RecipientActorID string    `json:"recipient_actor_id,omitempty"`
	Audience         string    `json:"audience"`
	Kind             string    `json:"kind"`
	RequirementRef   string    `json:"requirement_ref,omitempty"`
	VersionRef       string    `json:"version_ref,omitempty"`
	Capability       string    `json:"capability,omitempty"`
	ActionPageID     string    `json:"action_page_id,omitempty"`
	DecisionID       string    `json:"decision_id,omitempty"`
	BodyMarkdown     string    `json:"body_markdown"`
	ContentSHA256    string    `json:"content_sha256"`
	CreatedAt        time.Time `json:"created_at"`
}

// TaskMessageFilter задает фильтрацию сообщений треда/почты.
type TaskMessageFilter struct {
	TaskID           string
	RecipientActorID string
	AuthorActorID    string
	Kind             string
	Limit            int
}

// CapabilityMaintainer связывает capability спецификации с ответственным ревьюером (MAINTAINERS).
type CapabilityMaintainer struct {
	Capability      string    `json:"capability"`
	ReviewerActorID string    `json:"reviewer_actor_id"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type canonicalTaskMessageSnapshot struct {
	TaskID           string `json:"task_id"`
	ParentID         string `json:"parent_id,omitempty"`
	AuthorActorID    string `json:"author_actor_id"`
	AuthorKind       string `json:"author_kind"`
	RecipientActorID string `json:"recipient_actor_id,omitempty"`
	Audience         string `json:"audience"`
	Kind             string `json:"kind"`
	RequirementRef   string `json:"requirement_ref,omitempty"`
	VersionRef       string `json:"version_ref,omitempty"`
	Capability       string `json:"capability,omitempty"`
	ActionPageID     string `json:"action_page_id,omitempty"`
	DecisionID       string `json:"decision_id,omitempty"`
	BodyMarkdown     string `json:"body_markdown"`
}

// Normalize приводит идентификаторы и значения по умолчанию сообщения к каноническому виду.
func (m *TaskMessage) Normalize() error {
	m.ID = strings.TrimSpace(m.ID)
	if m.ID != "" {
		parsed, err := uuid.Parse(m.ID)
		if err != nil {
			return ErrTaskMessageInput
		}
		m.ID = parsed.String()
	}
	m.TaskID = strings.TrimSpace(m.TaskID)
	if m.TaskID == "" {
		return ErrTaskMessageInput
	}
	parsedTask, err := uuid.Parse(m.TaskID)
	if err != nil {
		return ErrTaskMessageInput
	}
	m.TaskID = parsedTask.String()

	m.ParentID = strings.TrimSpace(m.ParentID)
	if m.ParentID != "" {
		parsedParent, err := uuid.Parse(m.ParentID)
		if err != nil {
			return ErrTaskMessageInput
		}
		m.ParentID = parsedParent.String()
	}
	m.ActionPageID = strings.TrimSpace(m.ActionPageID)
	if m.ActionPageID != "" {
		parsedPage, err := uuid.Parse(m.ActionPageID)
		if err != nil {
			return ErrTaskMessageInput
		}
		m.ActionPageID = parsedPage.String()
	}
	m.IdempotencyKey = strings.TrimSpace(m.IdempotencyKey)
	m.AuthorActorID = strings.TrimSpace(m.AuthorActorID)
	m.AuthorKind = strings.TrimSpace(m.AuthorKind)
	if m.AuthorKind == "" {
		m.AuthorKind = TaskMessageAuthorHuman
	}
	m.RecipientActorID = strings.TrimSpace(m.RecipientActorID)
	m.Audience = strings.TrimSpace(m.Audience)
	if m.Audience == "" {
		m.Audience = AudienceTeam
	}
	m.Kind = strings.TrimSpace(m.Kind)
	if m.Kind == "" {
		m.Kind = TaskMessageKindReply
	}
	m.RequirementRef = strings.TrimSpace(m.RequirementRef)
	m.VersionRef = strings.TrimSpace(m.VersionRef)
	m.Capability = strings.TrimSpace(m.Capability)
	m.DecisionID = strings.TrimSpace(m.DecisionID)
	return nil
}

// Validate проверяет корректность полей сообщения задачи.
func (m TaskMessage) Validate() error {
	if m.TaskID == "" || m.AuthorActorID == "" || strings.TrimSpace(m.BodyMarkdown) == "" {
		return ErrTaskMessageInput
	}
	switch m.AuthorKind {
	case TaskMessageAuthorHuman, TaskMessageAuthorAgent, TaskMessageAuthorSystem:
	default:
		return ErrTaskMessageInput
	}
	switch m.Audience {
	case AudienceTeam, AudienceRestricted:
	default:
		return ErrTaskMessageInput
	}
	switch m.Kind {
	case TaskMessageKindQuestion, TaskMessageKindReply, TaskMessageKindHandoff, TaskMessageKindDecisionNote:
	default:
		return ErrTaskMessageInput
	}
	if utf8.RuneCountInString(m.IdempotencyKey) > 128 || utf8.RuneCountInString(m.RequirementRef) > 64 || utf8.RuneCountInString(m.VersionRef) > 64 || utf8.RuneCountInString(m.Capability) > 128 {
		return ErrTaskMessageInput
	}
	return nil
}

// ComputeContentSHA256 вычисляет канонический SHA-256 снимка сообщения.
func (m TaskMessage) ComputeContentSHA256() string {
	snap := canonicalTaskMessageSnapshot{
		TaskID:           m.TaskID,
		ParentID:         m.ParentID,
		AuthorActorID:    m.AuthorActorID,
		AuthorKind:       m.AuthorKind,
		RecipientActorID: m.RecipientActorID,
		Audience:         m.Audience,
		Kind:             m.Kind,
		RequirementRef:   m.RequirementRef,
		VersionRef:       m.VersionRef,
		Capability:       m.Capability,
		ActionPageID:     m.ActionPageID,
		DecisionID:       m.DecisionID,
		BodyMarkdown:     m.BodyMarkdown,
	}
	raw, _ := json.Marshal(snap)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func buildActionPageReplyMessage(page ActionPage, resp ActionPageResponse) TaskMessage {
	labelByID := make(map[string]string, len(page.Options))
	for _, opt := range page.Options {
		if lbl := strings.TrimSpace(opt.Label); lbl != "" {
			labelByID[opt.ID] = lbl
		}
	}
	selected := make([]string, 0, len(resp.SelectedIDs))
	for _, rawID := range resp.SelectedIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if lbl, ok := labelByID[id]; ok {
			selected = append(selected, lbl)
		} else {
			selected = append(selected, id)
		}
	}

	var b strings.Builder
	b.WriteString("Ответ по странице «")
	b.WriteString(page.Title)
	b.WriteString("»: выбрано «")
	b.WriteString(strings.Join(selected, ", "))
	b.WriteString("»")
	if strings.TrimSpace(resp.Comment) != "" {
		b.WriteString("\n\n")
		b.WriteString(strings.TrimSpace(resp.Comment))
	}
	recipient := page.CreatedBy
	if recipient == resp.ActorID {
		recipient = ""
	}
	msg := TaskMessage{
		ID:               uuid.NewString(),
		TaskID:           page.TaskID,
		ParentID:         page.ParentMessageID,
		AuthorActorID:    resp.ActorID,
		AuthorKind:       TaskMessageAuthorHuman,
		RecipientActorID: recipient,
		Audience:         page.Audience,
		Kind:             TaskMessageKindReply,
		RequirementRef:   page.RequirementRef,
		VersionRef:       page.VersionRef,
		Capability:       page.Capability,
		ActionPageID:     page.ID,
		BodyMarkdown:     b.String(),
		CreatedAt:        resp.RespondedAt,
	}
	_ = msg.Normalize()
	msg.ContentSHA256 = msg.ComputeContentSHA256()
	return msg
}
