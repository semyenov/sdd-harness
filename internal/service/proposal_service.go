// Package service encapsulates domain workflows shared across HTTP API and MCP entrypoints.
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

var (
	// ErrForbidden indicates that the actor is not authorized to create proposals.
	ErrForbidden = errors.New("forbidden")
	// ErrScannerUnavailable indicates that fail-closed secret scanning cannot run.
	ErrScannerUnavailable = errors.New("secret scanner unavailable")
	// ErrSecretDetected indicates that a secret was found in proposal input.
	ErrSecretDetected = errors.New("secret detected")
	// ErrInvalidInput indicates invalid proposal fields or unsupported ProposalKind.
	ErrInvalidInput = errors.New("invalid proposal input")
)

// AuditEventWriter is a narrow interface for persisting redacted audit records.
type AuditEventWriter interface {
	InsertAuditEvents(ctx context.Context, events []contracts.AuditEvent) error
}

// ProposalService coordinates proposal creation with unified RBAC, fail-closed secret
// scanning, PII redaction, repo scoping, audit logging, and event publication.
type ProposalService struct {
	proposals store.SpecProposalStore
	events    store.EventStreamStore
	audit     AuditEventWriter
	scanner   *security.Scanner
}

// NewProposalService constructs a ProposalService with narrow persistence and security dependencies.
// If audit is nil and proposals implements AuditEventWriter, it is used automatically.
func NewProposalService(
	proposals store.SpecProposalStore,
	events store.EventStreamStore,
	audit AuditEventWriter,
	scanner *security.Scanner,
) *ProposalService {
	if audit == nil {
		if w, ok := proposals.(AuditEventWriter); ok {
			audit = w
		}
	}
	return &ProposalService{
		proposals: proposals,
		events:    events,
		audit:     audit,
		scanner:   scanner,
	}
}

// CreateProposalInput carries the normalized inputs for creating a team proposal.
type CreateProposalInput struct {
	Actor     store.Actor
	RepoID    string
	SpecID    string
	TaskUUID  string
	Kind      contracts.ProposalKind
	Title     string
	Body      string
	AgentKind string
	SessionID string
}

// CreateProposal validates RBAC, scans for secrets fail-closed, redacts PII, validates ProposalKind,
// persists the proposal with repo_id, records an AuditEvent, and appends an event stream entry.
func (s *ProposalService) CreateProposal(ctx context.Context, in CreateProposalInput) (*store.ProposalRecord, error) {
	if s == nil || s.proposals == nil {
		return nil, errors.New("proposal store unavailable")
	}
	if strings.TrimSpace(in.Actor.ID) == "" {
		return nil, fmt.Errorf("%w: actor is required", ErrForbidden)
	}
	if in.Actor.Role == contracts.RoleViewer {
		return nil, fmt.Errorf("%w: viewer role cannot create proposals", ErrForbidden)
	}
	if s.scanner == nil {
		return nil, fmt.Errorf("%w: proposal rejected fail-closed", ErrScannerUnavailable)
	}

	rawTitle := strings.TrimSpace(in.Title)
	rawBody := strings.TrimSpace(in.Body)
	if rawTitle == "" || rawBody == "" {
		return nil, fmt.Errorf("%w: title and body are required", ErrInvalidInput)
	}

	kind := contracts.ProposalKind(strings.TrimSpace(string(in.Kind)))
	if kind == "" {
		kind = contracts.ProposalNote
	}
	switch kind {
	case contracts.ProposalDecision, contracts.ProposalNote, contracts.ProposalSpecDelta:
	default:
		return nil, fmt.Errorf("%w: unsupported proposal kind %q", ErrInvalidInput, kind)
	}

	sanitizedTitle, titleFindings := s.scanner.SanitizeForIngestion(rawTitle)
	if len(titleFindings) > 0 {
		return nil, fmt.Errorf("%w: title (%s)", ErrSecretDetected, titleFindings[0].RuleID)
	}
	sanitizedBody, bodyFindings := s.scanner.SanitizeForIngestion(rawBody)
	if len(bodyFindings) > 0 {
		return nil, fmt.Errorf("%w: body (%s)", ErrSecretDetected, bodyFindings[0].RuleID)
	}

	repoID := strings.TrimSpace(in.RepoID)
	specID := strings.TrimSpace(in.SpecID)
	taskUUID := strings.TrimSpace(in.TaskUUID)

	var taskArgs []string
	if taskUUID != "" {
		taskArgs = []string{taskUUID}
	}
	pr, err := s.proposals.CreateProposalForRepo(ctx, repoID, specID, in.Actor.ID, kind, sanitizedTitle, sanitizedBody, taskArgs...)
	if err != nil {
		return nil, err
	}

	if s.audit != nil {
		reason := "proposal_id=" + pr.ID
		if repoID != "" {
			reason += " repo_id=" + repoID
		}
		_ = s.audit.InsertAuditEvents(ctx, []contracts.AuditEvent{{
			OccurredAt: time.Now().UTC(),
			ActorID:    in.Actor.ID,
			AgentKind:  strings.TrimSpace(in.AgentKind),
			SessionID:  strings.TrimSpace(in.SessionID),
			Phase:      contracts.PhaseSpec,
			HookEvent:  "proposal.created",
			Decision:   "allow",
			Audience:   store.AudienceTeam,
			Reason:     reason,
		}})
	}

	if s.events != nil {
		actorLabel := strings.TrimSpace(in.Actor.Name)
		if actorLabel == "" {
			actorLabel = in.Actor.ID
		}
		payload := map[string]any{
			"proposal_id": pr.ID,
			"sha256":      pr.BlobSHA256,
		}
		if repoID != "" {
			payload["repo_id"] = repoID
		}
		_, _ = s.events.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventProposalCreated,
			EntityID: pr.ID,
			SpecID:   pr.SpecID,
			Summary:  fmt.Sprintf("Proposal %q submitted by %s", pr.Title, actorLabel),
			Payload:  payload,
		})
	}

	return pr, nil
}
