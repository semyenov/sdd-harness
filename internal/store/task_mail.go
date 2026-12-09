package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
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
	TaskMessageKindStatusNote   = "status_note"
	TaskMessageKindConsult      = "consult"
	TaskMessageKindDraftAnswer  = "draft_answer"

	DefaultAgentMailHourlyQuota    = 20
	DefaultAgentConsultHourlyQuota = 10
	MaxConsultHops                 = 2
	MaxPeerConsultTurns            = 4
)

var (
	ErrTaskMessageInput     = errors.New("invalid task message payload")
	ErrRateLimited          = errors.New("rate limit exceeded")
	ErrConsultHopLimit      = errors.New("consult max_hops exceeded")
	ErrConsultCycle         = errors.New("consult cycle detected")
	ErrConsultSelf          = errors.New("self-consult is not allowed")
	ErrConsultQuotaExceeded = errors.New("consult hourly quota exceeded")
	ErrPeerConsultTurnLimit = errors.New("peer consult turn limit reached")
)

// TaskMessage представляет одну неизменяемую реплику в асинхронном треде командной задачи.
type TaskMessage struct {
	ID                   string    `json:"id"`
	TaskID               string    `json:"task_id"`
	ParentID             string    `json:"parent_id,omitempty"`
	IdempotencyKey       string    `json:"idempotency_key,omitempty"`
	AuthorActorID        string    `json:"author_actor_id"`
	AuthorKind           string    `json:"author_kind"`
	AuthorAgent          string    `json:"author_agent,omitempty"`
	AuthorSession        string    `json:"author_session,omitempty"`
	FromAddress          string    `json:"from_address,omitempty"`
	ToAddress            string    `json:"to_address,omitempty"`
	RecipientKind        string    `json:"recipient_kind,omitempty"`
	RecipientActorID     string    `json:"recipient_actor_id,omitempty"`
	RecipientSessionID   string    `json:"recipient_session_id,omitempty"`
	RecipientWorktreeKey string    `json:"recipient_worktree_key,omitempty"`
	Audience             string    `json:"audience"`
	Kind                 string    `json:"kind"`
	RequirementRef       string    `json:"requirement_ref,omitempty"`
	VersionRef           string    `json:"version_ref,omitempty"`
	Capability           string    `json:"capability,omitempty"`
	ActionPageID         string    `json:"action_page_id,omitempty"`
	HopCount             int       `json:"hop_count,omitempty"`
	DelegationRootID     string    `json:"delegation_root_id,omitempty"`
	DecisionID           string    `json:"decision_id,omitempty"`
	BodyMarkdown         string    `json:"body_markdown"`
	ContentSHA256        string    `json:"content_sha256"`
	CreatedAt            time.Time `json:"created_at"`
}

// TaskMessageFilter задает фильтрацию сообщений треда/почты.
type TaskMessageFilter struct {
	TaskID           string
	TaskIDs          []string
	RecipientActorID string
	AuthorActorID    string
	Kind             string
	Query            string
	ViewerActorID    string
	ViewerIsAdmin    bool
	EnforceACL       bool
	Limit            int
}

// CapabilityMaintainer связывает capability спецификации с ответственным ревьюером (MAINTAINERS).
type CapabilityMaintainer struct {
	Capability      string    `json:"capability"`
	ReviewerActorID string    `json:"reviewer_actor_id"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// IsValidCapabilityName проверяет безопасность и длину имени capability для MAINTAINERS и REST/HTML-маршрутов.
func IsValidCapabilityName(raw string) bool {
	capName := strings.TrimSpace(raw)
	if capName == "" || utf8.RuneCountInString(capName) > 128 {
		return false
	}
	if strings.Contains(capName, "/") || strings.Contains(capName, "\\") || strings.Contains(capName, "..") {
		return false
	}
	for _, r := range capName {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

type canonicalTaskMessageSnapshot struct {
	TaskID               string `json:"task_id"`
	ParentID             string `json:"parent_id,omitempty"`
	AuthorActorID        string `json:"author_actor_id"`
	AuthorKind           string `json:"author_kind"`
	RecipientActorID     string `json:"recipient_actor_id,omitempty"`
	RecipientSessionID   string `json:"recipient_session_id,omitempty"`
	RecipientWorktreeKey string `json:"recipient_worktree_key,omitempty"`
	Audience             string `json:"audience"`
	Kind                 string `json:"kind"`
	RequirementRef       string `json:"requirement_ref,omitempty"`
	VersionRef           string `json:"version_ref,omitempty"`
	Capability           string `json:"capability,omitempty"`
	ActionPageID         string `json:"action_page_id,omitempty"`
	DecisionID           string `json:"decision_id,omitempty"`
	BodyMarkdown         string `json:"body_markdown"`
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
	m.DelegationRootID = strings.TrimSpace(m.DelegationRootID)
	if m.DelegationRootID != "" {
		parsedRoot, err := uuid.Parse(m.DelegationRootID)
		if err != nil {
			return ErrTaskMessageInput
		}
		m.DelegationRootID = parsedRoot.String()
	}
	m.IdempotencyKey = strings.TrimSpace(m.IdempotencyKey)
	m.AuthorActorID = strings.TrimSpace(m.AuthorActorID)
	m.AuthorKind = strings.TrimSpace(m.AuthorKind)
	if m.AuthorKind == "" {
		m.AuthorKind = TaskMessageAuthorHuman
	}
	m.AuthorAgent = strings.TrimSpace(m.AuthorAgent)
	m.AuthorSession = strings.TrimSpace(m.AuthorSession)
	m.RecipientActorID = strings.TrimSpace(m.RecipientActorID)
	m.RecipientSessionID = contracts.SanitizeAgentSession(m.RecipientSessionID)
	m.RecipientWorktreeKey = contracts.SanitizeWorktreeKey(m.RecipientWorktreeKey)
	if rawFrom := strings.TrimSpace(m.FromAddress); rawFrom != "" {
		normFrom := contracts.NormalizeMailAddress(rawFrom)
		if normFrom == "" {
			return ErrTaskMessageInput
		}
		m.FromAddress = normFrom
	}
	if rawTo := strings.TrimSpace(m.ToAddress); rawTo != "" {
		normTo := contracts.NormalizeMailAddress(rawTo)
		if normTo == "" {
			return ErrTaskMessageInput
		}
		m.ToAddress = normTo
	}
	m.RecipientKind = contracts.NormalizeRecipientKind(m.RecipientKind)
	m.EnsureAddresses()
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

// EnsureAddresses гарантирует детерминированное заполнение from_address, to_address и recipient_kind
// (включая обратную совместимость с историческими строками без этих колонок).
func (m *TaskMessage) EnsureAddresses() {
	derivedFrom, derivedTo, derivedKind := contracts.DeriveTaskMessageAddresses(
		m.AuthorKind, m.AuthorActorID, m.AuthorAgent, "",
		m.RecipientKind, m.RecipientActorID, "", m.RecipientWorktreeKey,
	)
	if strings.TrimSpace(m.FromAddress) == "" {
		m.FromAddress = derivedFrom
	} else if norm := contracts.NormalizeMailAddress(m.FromAddress); norm != "" {
		m.FromAddress = norm
	}
	if strings.TrimSpace(m.ToAddress) == "" {
		m.ToAddress = derivedTo
	} else if norm := contracts.NormalizeMailAddress(m.ToAddress); norm != "" {
		m.ToAddress = norm
	}
	if normKind := contracts.NormalizeRecipientKind(m.RecipientKind); normKind != "" {
		m.RecipientKind = normKind
	} else if parsed, err := contracts.ParseMailAddress(m.ToAddress); err == nil {
		m.RecipientKind = parsed.Kind
	} else {
		m.RecipientKind = derivedKind
	}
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
	case TaskMessageKindQuestion, TaskMessageKindReply, TaskMessageKindHandoff, TaskMessageKindDecisionNote, TaskMessageKindStatusNote, TaskMessageKindConsult, TaskMessageKindDraftAnswer:
	default:
		return ErrTaskMessageInput
	}
	if m.HopCount < 0 || m.HopCount > MaxConsultHops {
		return ErrConsultHopLimit
	}
	if utf8.RuneCountInString(m.IdempotencyKey) > 128 || utf8.RuneCountInString(m.RequirementRef) > 64 || utf8.RuneCountInString(m.VersionRef) > 64 || utf8.RuneCountInString(m.Capability) > 128 || utf8.RuneCountInString(m.RecipientSessionID) > 128 || utf8.RuneCountInString(m.RecipientWorktreeKey) > 180 {
		return ErrTaskMessageInput
	}
	return nil
}

// isConsultTargetDistinct проверяет, что consult адресован либо другому актору,
// либо другой непустой агентской сессии (защита от self-consult той же сессии).
func isConsultTargetDistinct(m TaskMessage) bool {
	if m.RecipientSessionID != "" {
		if m.AuthorSession != "" && m.RecipientSessionID == m.AuthorSession {
			return false
		}
		if m.RecipientActorID != "" && m.RecipientActorID != m.AuthorActorID {
			return true
		}
		return m.AuthorSession != "" && m.RecipientSessionID != m.AuthorSession
	}
	return m.RecipientActorID != "" && m.RecipientActorID != m.AuthorActorID
}

func isPeerTurnKind(kind string) bool {
	return kind == TaskMessageKindConsult || kind == TaskMessageKindReply
}

// ComputeContentSHA256 вычисляет канонический SHA-256 снимка сообщения.
func (m TaskMessage) ComputeContentSHA256() string {
	snap := canonicalTaskMessageSnapshot{
		TaskID:               m.TaskID,
		ParentID:             m.ParentID,
		AuthorActorID:        m.AuthorActorID,
		AuthorKind:           m.AuthorKind,
		RecipientActorID:     m.RecipientActorID,
		RecipientSessionID:   m.RecipientSessionID,
		RecipientWorktreeKey: m.RecipientWorktreeKey,
		Audience:             m.Audience,
		Kind:                 m.Kind,
		RequirementRef:       m.RequirementRef,
		VersionRef:           m.VersionRef,
		Capability:           m.Capability,
		ActionPageID:         m.ActionPageID,
		DecisionID:           m.DecisionID,
		BodyMarkdown:         m.BodyMarkdown,
	}
	raw, _ := json.Marshal(snap)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
