package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

const (
	ActionPageModeSingle  = "single"
	ActionPageModeMulti   = "multi"
	ActionPageModeConfirm = "confirm"

	ActionPageStatusOpen     = "open"
	ActionPageStatusAnswered = "answered"
	ActionPageStatusClosed   = "closed"

	ActionPageKindCheckpoint      = "checkpoint"
	ActionPageKindQuestion        = "question"
	ActionPageKindProposalApprove = "proposal_approve"
	ActionPageKindSpecApprove     = "spec_approve"
	ActionPageKindSignoff         = "signoff"

	GateLevelL0 = "L0"
	GateLevelL1 = "L1"
	GateLevelL2 = "L2"
	GateLevelL3 = "L3"

	MaxActionPageOptions = 32
	MaxReviewAnnotations = 50
)

var (
	ErrActionPageInput = errors.New("invalid action page payload")
	reValidLineRange   = regexp.MustCompile(`^[0-9]{1,7}(-[0-9]{1,7})?$`)
)

// ReviewAnnotation описывает структурированное замечание ревьюера к конкретному файлу/строкам/требованию.
type ReviewAnnotation struct {
	FilePath       string `json:"file_path,omitempty"`
	LineRange      string `json:"line_range,omitempty"`
	RequirementRef string `json:"requirement_ref,omitempty"`
	Comment        string `json:"comment"`
}

func hasControlRune(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// HashReviewAnnotations возвращает канонический SHA-256 hex нормализованного списка замечаний ревью.
// Используется для криптографической привязки annotations[] к Ed25519-подписи оператора (v2).
func HashReviewAnnotations(in []ReviewAnnotation) string {
	norm, err := NormalizeReviewAnnotations(in)
	if err != nil || len(norm) == 0 {
		sum := sha256.Sum256([]byte("[]"))
		return hex.EncodeToString(sum[:])
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(norm)
	raw := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// NormalizeReviewAnnotations проверяет и санитизирует список структурированных замечаний ревью.
// Запрещает абсолютные пути хоста (POSIX/Windows/URI/home), обход "..", обратные слэши и управляющие символы.
func NormalizeReviewAnnotations(in []ReviewAnnotation) ([]ReviewAnnotation, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if len(in) > MaxReviewAnnotations {
		return nil, ErrActionPageInput
	}
	out := make([]ReviewAnnotation, 0, len(in))
	for _, a := range in {
		comment := strings.TrimSpace(a.Comment)
		if comment == "" || utf8.RuneCountInString(comment) > 1000 {
			return nil, ErrActionPageInput
		}
		fp := strings.TrimSpace(a.FilePath)
		if fp != "" {
			if utf8.RuneCountInString(fp) > 240 ||
				strings.HasPrefix(fp, "/") ||
				strings.HasPrefix(fp, "~") ||
				strings.Contains(fp, "..") ||
				strings.Contains(fp, "\\") ||
				strings.Contains(fp, ":") ||
				hasControlRune(fp) {
				return nil, ErrActionPageInput
			}
		}
		lr := strings.TrimSpace(a.LineRange)
		if lr != "" {
			if len(lr) > 32 || !reValidLineRange.MatchString(lr) {
				return nil, ErrActionPageInput
			}
		}
		reqRef := strings.TrimSpace(a.RequirementRef)
		if reqRef != "" {
			if utf8.RuneCountInString(reqRef) > 64 || hasControlRune(reqRef) {
				return nil, ErrActionPageInput
			}
		}
		out = append(out, ReviewAnnotation{
			FilePath:       fp,
			LineRange:      lr,
			RequirementRef: reqRef,
			Comment:        comment,
		})
	}
	return out, nil
}

// ActionPageOption описывает один вариант выбора на странице действия.
type ActionPageOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Style       string `json:"style,omitempty"`
}

// ActionPageResponse фиксирует неизменяемый человеческий выбор по странице.
type ActionPageResponse struct {
	ActorID     string             `json:"actor_id"`
	ActorName   string             `json:"actor_name,omitempty"`
	SelectedIDs []string           `json:"selected_ids"`
	Comment     string             `json:"comment,omitempty"`
	Annotations []ReviewAnnotation `json:"annotations,omitempty"`
	PageSHA256  string             `json:"page_sha256"`
	RespondedAt time.Time          `json:"responded_at"`
}

// ActionPage описывает неизменяемую одноразовую страницу действия в стиле telegra.ph.
type ActionPage struct {
	ID               string              `json:"id"`
	RepoName         string              `json:"repo_name,omitempty"`
	IdempotencyKey   string              `json:"idempotency_key,omitempty"`
	Kind             string              `json:"kind,omitempty"`
	GateLevel        string              `json:"gate_level,omitempty"`
	TargetID         string              `json:"target_id,omitempty"`
	TargetSHA256     string              `json:"target_sha256,omitempty"`
	TargetRevision   int64               `json:"target_revision,omitempty"`
	TaskID           string              `json:"task_id,omitempty"`
	CreatedBy        string              `json:"created_by"`
	CreatedByKind    string              `json:"created_by_kind,omitempty"`
	CreatedByAgent   string              `json:"created_by_agent,omitempty"`
	CreatedBySession string              `json:"created_by_session,omitempty"`
	RecipientActorID string              `json:"recipient_actor_id,omitempty"`
	Audience         string              `json:"audience,omitempty"`
	RequirementRef   string              `json:"requirement_ref,omitempty"`
	VersionRef       string              `json:"version_ref,omitempty"`
	Capability       string              `json:"capability,omitempty"`
	ParentMessageID  string              `json:"parent_message_id,omitempty"`
	Title            string              `json:"title"`
	Subtitle         string              `json:"subtitle,omitempty"`
	BodyMarkdown     string              `json:"body_markdown"`
	Mode             string              `json:"mode"`
	Options          []ActionPageOption  `json:"options"`
	Sources          []SourceReference   `json:"sources,omitempty"`
	AllowComment     bool                `json:"allow_comment"`
	ContentSHA256    string              `json:"content_sha256"`
	Status           string              `json:"status"`
	Response         *ActionPageResponse `json:"response,omitempty"`
	ClosedBy         string              `json:"closed_by,omitempty"`
	CloseReason      string              `json:"close_reason,omitempty"`
	CreatedAt        time.Time           `json:"created_at"`
	RespondedAt      *time.Time          `json:"responded_at,omitempty"`
	ClosedAt         *time.Time          `json:"closed_at,omitempty"`
	WebURL           string              `json:"web_url,omitempty"`
}

// ActionPageFilter задает параметры списка страниц действий.
type ActionPageFilter struct {
	RepoName         string
	TaskID           string
	TaskIDs          []string
	RecipientActorID string
	Status           string
	Kind             string
	GateLevel        string
	TargetID         string
	Query            string
	ViewerActorID    string
	ViewerIsAdmin    bool
	EnforceACL       bool
	Limit            int
}

type canonicalActionPageSnapshot struct {
	RepoName         string             `json:"repo_name,omitempty"`
	Kind             string             `json:"kind,omitempty"`
	GateLevel        string             `json:"gate_level,omitempty"`
	TargetID         string             `json:"target_id,omitempty"`
	TargetSHA256     string             `json:"target_sha256,omitempty"`
	TargetRevision   int64              `json:"target_revision,omitempty"`
	TaskID           string             `json:"task_id,omitempty"`
	RecipientActorID string             `json:"recipient_actor_id,omitempty"`
	Audience         string             `json:"audience,omitempty"`
	RequirementRef   string             `json:"requirement_ref,omitempty"`
	VersionRef       string             `json:"version_ref,omitempty"`
	Capability       string             `json:"capability,omitempty"`
	ParentMessageID  string             `json:"parent_message_id,omitempty"`
	Title            string             `json:"title"`
	Subtitle         string             `json:"subtitle,omitempty"`
	BodyMarkdown     string             `json:"body_markdown"`
	Mode             string             `json:"mode"`
	Options          []ActionPageOption `json:"options"`
	Sources          []SourceReference  `json:"sources,omitempty"`
	AllowComment     bool               `json:"allow_comment"`
}

// Normalize приводит строковые идентификаторы и поля к каноническому виду.
func (p *ActionPage) Normalize() error {
	p.ID = strings.TrimSpace(p.ID)
	if p.ID != "" {
		parsed, err := uuid.Parse(p.ID)
		if err != nil {
			return ErrActionPageInput
		}
		p.ID = parsed.String()
	}
	p.RepoName = strings.TrimSpace(p.RepoName)
	p.IdempotencyKey = strings.TrimSpace(p.IdempotencyKey)
	p.Kind = strings.TrimSpace(p.Kind)
	if p.Kind == "" {
		p.Kind = ActionPageKindQuestion
	}
	p.GateLevel = strings.ToUpper(strings.TrimSpace(p.GateLevel))
	if p.GateLevel == "" {
		p.GateLevel = GateLevelL2
	}
	p.TargetID = strings.TrimSpace(p.TargetID)
	p.TargetSHA256 = strings.TrimSpace(p.TargetSHA256)
	p.TaskID = strings.TrimSpace(p.TaskID)
	if p.TaskID != "" {
		parsed, err := uuid.Parse(p.TaskID)
		if err != nil {
			return ErrActionPageInput
		}
		p.TaskID = parsed.String()
	}
	p.CreatedBy = strings.TrimSpace(p.CreatedBy)
	p.CreatedByKind = contracts.NormalizeExecutorKind(strings.TrimSpace(p.CreatedByKind))
	p.CreatedByAgent = strings.TrimSpace(p.CreatedByAgent)
	p.CreatedBySession = strings.TrimSpace(p.CreatedBySession)
	p.RecipientActorID = strings.TrimSpace(p.RecipientActorID)
	p.Audience = strings.TrimSpace(p.Audience)
	if p.Audience == "" {
		p.Audience = AudienceTeam
	}
	p.RequirementRef = strings.TrimSpace(p.RequirementRef)
	p.VersionRef = strings.TrimSpace(p.VersionRef)
	p.Capability = strings.TrimSpace(p.Capability)
	p.ParentMessageID = strings.TrimSpace(p.ParentMessageID)
	if p.ParentMessageID != "" {
		parsedParent, err := uuid.Parse(p.ParentMessageID)
		if err != nil {
			return ErrActionPageInput
		}
		p.ParentMessageID = parsedParent.String()
	}
	p.Title = strings.TrimSpace(p.Title)
	p.Subtitle = strings.TrimSpace(p.Subtitle)
	p.Mode = strings.TrimSpace(p.Mode)
	if len(p.Options) > 0 {
		norm := make([]ActionPageOption, len(p.Options))
		for i, opt := range p.Options {
			norm[i] = ActionPageOption{
				ID:          strings.TrimSpace(opt.ID),
				Label:       strings.TrimSpace(opt.Label),
				Description: strings.TrimSpace(opt.Description),
				Style:       strings.TrimSpace(opt.Style),
			}
		}
		p.Options = norm
	}
	if len(p.Sources) > 0 {
		norm := make([]SourceReference, len(p.Sources))
		for i, src := range p.Sources {
			norm[i] = SourceReference{
				MaterialID: strings.TrimSpace(src.MaterialID),
				Version:    strings.TrimSpace(src.Version),
				Status:     strings.TrimSpace(src.Status),
			}
		}
		p.Sources = norm
	}
	return nil
}

// ComputeContentSHA256 вычисляет канонический SHA-256 снимка содержимого страницы.
func (p ActionPage) ComputeContentSHA256() string {
	aud := strings.TrimSpace(p.Audience)
	if aud == AudienceTeam {
		// Сохраняем обратную совместимость канонического SHA для стандартных командных страниц.
		aud = ""
	}
	kind := strings.TrimSpace(p.Kind)
	if kind == ActionPageKindQuestion {
		// Сохраняем обратную совместимость канонического SHA для обычных страниц.
		kind = ""
	}
	gate := strings.ToUpper(strings.TrimSpace(p.GateLevel))
	if gate == GateLevelL2 {
		// Сохраняем обратную совместимость канонического SHA для дефолтного L2.
		gate = ""
	}
	snap := canonicalActionPageSnapshot{
		RepoName:         strings.TrimSpace(p.RepoName),
		Kind:             kind,
		GateLevel:        gate,
		TargetID:         strings.TrimSpace(p.TargetID),
		TargetSHA256:     strings.TrimSpace(p.TargetSHA256),
		TargetRevision:   p.TargetRevision,
		TaskID:           strings.TrimSpace(p.TaskID),
		RecipientActorID: strings.TrimSpace(p.RecipientActorID),
		Audience:         aud,
		RequirementRef:   strings.TrimSpace(p.RequirementRef),
		VersionRef:       strings.TrimSpace(p.VersionRef),
		Capability:       strings.TrimSpace(p.Capability),
		ParentMessageID:  strings.TrimSpace(p.ParentMessageID),
		Title:            strings.TrimSpace(p.Title),
		Subtitle:         strings.TrimSpace(p.Subtitle),
		BodyMarkdown:     p.BodyMarkdown,
		Mode:             p.Mode,
		Options:          p.Options,
		Sources:          p.Sources,
		AllowComment:     p.AllowComment,
	}
	raw, _ := json.Marshal(snap)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Validate проверяет корректность полей страницы перед сохранением.
func (p ActionPage) Validate() error {
	if strings.TrimSpace(p.Title) == "" {
		return ErrActionPageInput
	}
	if strings.TrimSpace(p.BodyMarkdown) == "" {
		return ErrActionPageInput
	}
	if strings.TrimSpace(p.CreatedBy) == "" {
		return ErrActionPageInput
	}
	switch strings.TrimSpace(p.Kind) {
	case "", ActionPageKindCheckpoint, ActionPageKindQuestion, ActionPageKindProposalApprove, ActionPageKindSpecApprove, ActionPageKindSignoff:
	default:
		return ErrActionPageInput
	}
	switch strings.ToUpper(strings.TrimSpace(p.GateLevel)) {
	case "", GateLevelL1, GateLevelL2, GateLevelL3:
	default:
		return ErrActionPageInput
	}
	if (p.Kind == ActionPageKindProposalApprove || p.Kind == ActionPageKindSpecApprove) && strings.TrimSpace(p.TargetID) == "" {
		return ErrActionPageInput
	}
	switch strings.TrimSpace(p.Audience) {
	case "", AudienceTeam, AudienceRestricted:
	default:
		return ErrActionPageInput
	}
	if utf8.RuneCountInString(p.RequirementRef) > 64 || utf8.RuneCountInString(p.VersionRef) > 64 || utf8.RuneCountInString(p.Capability) > 128 {
		return ErrActionPageInput
	}
	switch p.Mode {
	case ActionPageModeSingle, ActionPageModeMulti, ActionPageModeConfirm:
	default:
		return ErrActionPageInput
	}
	if len(p.Options) == 0 || len(p.Options) > MaxActionPageOptions {
		return ErrActionPageInput
	}
	seen := make(map[string]struct{}, len(p.Options))
	for _, opt := range p.Options {
		id := strings.TrimSpace(opt.ID)
		if id == "" || len([]rune(id)) > 64 || strings.ContainsAny(id, "\r\n") || strings.TrimSpace(opt.Label) == "" {
			return ErrActionPageInput
		}
		if _, dup := seen[id]; dup {
			return ErrActionPageInput
		}
		seen[id] = struct{}{}
		switch opt.Style {
		case "", "primary", "secondary", "danger":
		default:
			return ErrActionPageInput
		}
	}
	for _, src := range p.Sources {
		if strings.TrimSpace(src.MaterialID) == "" || strings.TrimSpace(src.Version) == "" || strings.TrimSpace(src.Status) == "" {
			return ErrActionPageInput
		}
	}
	return nil
}

// ValidateSelection проверяет выбранные варианты ответа на соответствие режиму и опциям страницы.
func (p ActionPage) ValidateSelection(selected []string) ([]string, error) {
	if len(selected) == 0 {
		return nil, ErrActionPageInput
	}
	allowed := make(map[string]struct{}, len(p.Options))
	for _, opt := range p.Options {
		allowed[strings.TrimSpace(opt.ID)] = struct{}{}
	}
	seen := make(map[string]struct{}, len(selected))
	clean := make([]string, 0, len(selected))
	for _, raw := range selected {
		id := strings.TrimSpace(raw)
		if _, ok := allowed[id]; !ok {
			return nil, ErrActionPageInput
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	switch p.Mode {
	case ActionPageModeSingle, ActionPageModeConfirm:
		if len(clean) != 1 {
			return nil, ErrActionPageInput
		}
	case ActionPageModeMulti:
		if len(clean) == 0 {
			return nil, ErrActionPageInput
		}
	default:
		return nil, ErrActionPageInput
	}
	return clean, nil
}

func cloneActionPage(p ActionPage) ActionPage {
	cp := p
	if len(p.Options) > 0 {
		cp.Options = append([]ActionPageOption(nil), p.Options...)
	}
	if len(p.Sources) > 0 {
		cp.Sources = append([]SourceReference(nil), p.Sources...)
	}
	if p.Response != nil {
		resp := *p.Response
		resp.SelectedIDs = append([]string(nil), p.Response.SelectedIDs...)
		if len(p.Response.Annotations) > 0 {
			resp.Annotations = append([]ReviewAnnotation(nil), p.Response.Annotations...)
		}
		cp.Response = &resp
	}
	if p.RespondedAt != nil {
		ts := *p.RespondedAt
		cp.RespondedAt = &ts
	}
	if p.ClosedAt != nil {
		ts := *p.ClosedAt
		cp.ClosedAt = &ts
	}
	return cp
}
