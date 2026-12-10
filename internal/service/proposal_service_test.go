package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func newTestScanner(t *testing.T) *security.Scanner {
	t.Helper()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	return scanner
}

func TestProposalService_CreateProposal_Success(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	scanner := newTestScanner(t)

	svc := NewProposalService(mem, mem, mem, scanner)
	pr, err := svc.CreateProposal(ctx, CreateProposalInput{
		Actor: store.Actor{
			ID:   "dev-1",
			Name: "Alice",
			Role: contracts.RoleMember,
		},
		RepoID:    "org/app",
		Title:     "Use Postgres 17",
		Body:      "Contact alice@example.com for migration notes.",
		AgentKind: "codex",
		SessionID: "sess-1",
	})
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}
	if pr.Kind != contracts.ProposalNote {
		t.Fatalf("expected default kind %q, got %q", contracts.ProposalNote, pr.Kind)
	}
	if pr.RepoName != "org/app" {
		t.Fatalf("expected repo_name %q, got %q", "org/app", pr.RepoName)
	}
	if strings.Contains(pr.BodyText, "alice@example.com") || !strings.Contains(pr.BodyText, "[REDACTED:EMAIL]") {
		t.Fatalf("expected PII redaction in body, got %q", pr.BodyText)
	}

	audits, err := mem.ListAuditEvents(ctx, store.AuditFilter{Limit: 10})
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	if len(audits) != 1 {
		t.Fatalf("expected 1 audit event, got %d", len(audits))
	}
	if audits[0].HookEvent != "proposal.created" || audits[0].ActorID != "dev-1" {
		t.Fatalf("unexpected audit event: %+v", audits[0])
	}
	if !strings.Contains(audits[0].Reason, "repo_id=org/app") {
		t.Fatalf("expected repo_id in audit reason, got %q", audits[0].Reason)
	}

	events, err := mem.ListEventsSince(ctx, 0, 10)
	if err != nil {
		t.Fatalf("ListEventsSince: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 stream event, got %d", len(events))
	}
	if events[0].Kind != contracts.EventProposalCreated || events[0].EntityID != pr.ID {
		t.Fatalf("unexpected stream event: %+v", events[0])
	}
	if events[0].Payload["repo_id"] != "org/app" {
		t.Fatalf("expected repo_id in event payload, got %+v", events[0].Payload)
	}
}

func TestProposalService_CreateProposal_RejectsViewer(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	svc := NewProposalService(mem, mem, mem, newTestScanner(t))

	_, err := svc.CreateProposal(ctx, CreateProposalInput{
		Actor: store.Actor{ID: "viewer-1", Name: "Bob", Role: contracts.RoleViewer},
		Title: "Note",
		Body:  "Body",
	})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden for viewer, got %v", err)
	}

	list, err := mem.ListProposals(ctx, "")
	if err != nil {
		t.Fatalf("ListProposals: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected no proposals created for viewer, got %d", len(list))
	}
}

func TestProposalService_CreateProposal_FailClosedScannerAndSecrets(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	nilScannerSvc := NewProposalService(mem, mem, mem, nil)
	_, err := nilScannerSvc.CreateProposal(ctx, CreateProposalInput{
		Actor: store.Actor{ID: "dev-1", Role: contracts.RoleMember},
		Title: "Note",
		Body:  "Body",
	})
	if !errors.Is(err, ErrScannerUnavailable) {
		t.Fatalf("expected ErrScannerUnavailable when scanner is nil, got %v", err)
	}

	svc := NewProposalService(mem, mem, mem, newTestScanner(t))
	_, err = svc.CreateProposal(ctx, CreateProposalInput{
		Actor: store.Actor{ID: "dev-1", Role: contracts.RoleMember},
		Title: "Safe title",
		Body:  "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA",
	})
	if !errors.Is(err, ErrSecretDetected) {
		t.Fatalf("expected ErrSecretDetected for secret in body, got %v", err)
	}

	_, err = svc.CreateProposal(ctx, CreateProposalInput{
		Actor: store.Actor{ID: "dev-1", Role: contracts.RoleMember},
		Title: "api_key=supersecretvalue123456",
		Body:  "Safe body",
	})
	if !errors.Is(err, ErrSecretDetected) {
		t.Fatalf("expected ErrSecretDetected for secret in title, got %v", err)
	}
}

func TestProposalService_CreateProposal_ValidatesKindAndFields(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	svc := NewProposalService(mem, mem, mem, newTestScanner(t))

	_, err := svc.CreateProposal(ctx, CreateProposalInput{
		Actor: store.Actor{ID: "dev-1", Role: contracts.RoleMember},
		Kind:  contracts.ProposalKind("invalid_kind"),
		Title: "Title",
		Body:  "Body",
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for unsupported kind, got %v", err)
	}

	_, err = svc.CreateProposal(ctx, CreateProposalInput{
		Actor: store.Actor{ID: "dev-1", Role: contracts.RoleMember},
		Kind:  contracts.ProposalDecision,
		Title: "   ",
		Body:  "Body",
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty title, got %v", err)
	}
}
