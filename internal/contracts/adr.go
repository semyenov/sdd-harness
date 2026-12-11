package contracts

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ADRScope identifies whether an ADR applies to a single service or a project platform.
type ADRScope string

const (
	ADRScopeService  ADRScope = "service"
	ADRScopePlatform ADRScope = "platform"
)

// ValidADRScope reports whether s is a supported ADR scope.
func ValidADRScope(s ADRScope) bool {
	return s == ADRScopeService || s == ADRScopePlatform
}

// ADRStatus is the canonical lifecycle state of an ADR.
type ADRStatus string

const (
	ADRStatusDraft      ADRStatus = "draft"
	ADRStatusProposed   ADRStatus = "proposed"
	ADRStatusAccepted   ADRStatus = "accepted"
	ADRStatusAmended    ADRStatus = "amended"
	ADRStatusSuperseded ADRStatus = "superseded"
	ADRStatusDeprecated ADRStatus = "deprecated"
	ADRStatusRejected   ADRStatus = "rejected"
)

// ValidADRStatus reports whether st is a canonical ADR status.
func ValidADRStatus(st ADRStatus) bool {
	switch st {
	case ADRStatusDraft, ADRStatusProposed, ADRStatusAccepted, ADRStatusAmended,
		ADRStatusSuperseded, ADRStatusDeprecated, ADRStatusRejected:
		return true
	default:
		return false
	}
}

// IsActiveADRStatus reports whether an ADR is active for architecture badges.
func IsActiveADRStatus(st ADRStatus) bool {
	return st == ADRStatusAccepted || st == ADRStatusAmended
}

// ADRLinkKind is the directed relationship kind between two ADRs.
type ADRLinkKind string

const (
	ADRLinkSupersedes ADRLinkKind = "supersedes"
	ADRLinkParent     ADRLinkKind = "parent"
	ADRLinkRelatesTo  ADRLinkKind = "relates_to"
)

// ValidADRLinkKind reports whether k is a supported ADR link kind.
func ValidADRLinkKind(k ADRLinkKind) bool {
	return k == ADRLinkSupersedes || k == ADRLinkParent || k == ADRLinkRelatesTo
}

// ADREvidenceRef links an ADR to external supporting context (chat, email, Jira, Confluence, URL).
type ADREvidenceRef struct {
	Kind  string `json:"kind"`
	Ref   string `json:"ref"`
	Title string `json:"title,omitempty"`
}

// ADRParseWarning records a non-fatal brownfield parser diagnostic (for example, number drift).
type ADRParseWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ADRLink represents a directed edge in adr_links.
type ADRLink struct {
	FromADRID string      `json:"from_adr_id"`
	ToADRID   string      `json:"to_adr_id"`
	Kind      ADRLinkKind `json:"kind"`
	CreatedAt time.Time   `json:"created_at"`
}

// ADR is the first-class Architecture Decision Record entity.
type ADR struct {
	ID               string            `json:"id"`
	ProjectID        string            `json:"project_id"`
	Scope            ADRScope          `json:"scope"`
	RepoName         string            `json:"repo_name"`
	SourcePath       string            `json:"source_path"`
	ADRNumber        *int              `json:"adr_number,omitempty"`
	TicketKey        string            `json:"ticket_key,omitempty"`
	Title            string            `json:"title"`
	Status           ADRStatus         `json:"status"`
	BodyMD           string            `json:"body_md"`
	AffectsC4        []string          `json:"affects_c4"`
	EvidenceRefs     []ADREvidenceRef  `json:"evidence_refs"`
	DiagramRefs      []string          `json:"diagram_refs"`
	ParseWarnings    []ADRParseWarning `json:"parse_warnings"`
	SourceMaterialID string            `json:"source_material_id,omitempty"`
	CurrentSHA256    string            `json:"current_sha256"`
	ApprovedSHA256   string            `json:"approved_sha256"`
	Revision         int               `json:"revision"`
	ValidFrom        *time.Time        `json:"valid_from,omitempty"`
	ValidUntil       *time.Time        `json:"valid_until,omitempty"`
	SupersededBy     string            `json:"superseded_by,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
	OutgoingLinks    []ADRLink         `json:"outgoing_links,omitempty"`
	IncomingLinks    []ADRLink         `json:"incoming_links,omitempty"`
	WebURL           string            `json:"web_url,omitempty"`
}

// ADRFilter filters ADR list queries. ProjectID is required for strict project isolation.
type ADRFilter struct {
	ProjectID string
	Scope     ADRScope
	RepoName  string
	Status    ADRStatus
	TicketKey string
	C4Ref     string
	Query     string
	Limit     int
}

// ADRUpsertInput is the payload for creating or idempotently syncing an ADR.
type ADRUpsertInput struct {
	ProjectID        string            `json:"project_id"`
	Scope            ADRScope          `json:"scope"`
	RepoName         string            `json:"repo_name"`
	SourcePath       string            `json:"source_path"`
	ADRNumber        *int              `json:"adr_number,omitempty"`
	TicketKey        string            `json:"ticket_key,omitempty"`
	Title            string            `json:"title"`
	Status           ADRStatus         `json:"status"`
	BodyMD           string            `json:"body_md"`
	AffectsC4        []string          `json:"affects_c4,omitempty"`
	EvidenceRefs     []ADREvidenceRef  `json:"evidence_refs,omitempty"`
	DiagramRefs      []string          `json:"diagram_refs,omitempty"`
	ParseWarnings    []ADRParseWarning `json:"parse_warnings,omitempty"`
	SourceMaterialID string            `json:"source_material_id,omitempty"`
	CurrentSHA256    string            `json:"current_sha256,omitempty"`
	ValidFrom        *time.Time        `json:"valid_from,omitempty"`
	ValidUntil       *time.Time        `json:"valid_until,omitempty"`
	SupersededBy     string            `json:"superseded_by,omitempty"`
}

// Validate checks required fields and enum constraints on ADRUpsertInput.
func (in *ADRUpsertInput) Validate() error {
	if strings.TrimSpace(in.ProjectID) == "" {
		return errors.New("project_id is required")
	}
	if !ValidADRScope(in.Scope) {
		return fmt.Errorf("invalid scope %q", in.Scope)
	}
	if strings.TrimSpace(in.Title) == "" {
		return errors.New("title is required")
	}
	if !ValidADRStatus(in.Status) {
		return fmt.Errorf("invalid status %q", in.Status)
	}
	return nil
}
