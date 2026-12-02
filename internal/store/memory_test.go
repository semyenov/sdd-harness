package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestMemoryStoreRejectProposal(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	pr, err := st.CreateProposal(ctx, "spec-1", "dev-1", contracts.ProposalDecision, "Use Redis", "Decision body")
	if err != nil {
		t.Fatalf("create proposal: %v", err)
	}

	if _, err := st.RejectProposal(ctx, "missing", pr.BlobSHA256, "admin-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if _, err := st.RejectProposal(ctx, pr.ID, "wrong-sha", "admin-1"); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for wrong sha, got %v", err)
	}

	rej, err := st.RejectProposal(ctx, pr.ID, pr.BlobSHA256, "admin-1")
	if err != nil {
		t.Fatalf("reject proposal: %v", err)
	}
	if rej.Status != contracts.ProposalRejected || rej.ReviewedBy != "admin-1" || rej.ReviewedAt == nil {
		t.Fatalf("unexpected rejected proposal: %+v", rej)
	}
	if rej.PublishedMaterialID != "" {
		t.Fatalf("rejected proposal must not have published material id: %q", rej.PublishedMaterialID)
	}

	if _, err := st.RejectProposal(ctx, pr.ID, pr.BlobSHA256, "admin-1"); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict rejecting already rejected proposal, got %v", err)
	}
}

func TestMemoryStoreListAdmissionsAndAuditEvents(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	base := time.Now().UTC().Add(-10 * time.Minute)

	_, _ = st.RecordAdmission(ctx, contracts.Admission{
		ID:           "adm-1",
		SessionID:    "sess-1",
		ActorID:      "dev-1",
		RepoName:     "repo",
		BranchName:   "feat-a",
		CommitSHA:    "aaa111",
		SpecID:       "spec-a",
		ChecksPassed: true,
		CreatedAt:    base,
	})
	_, _ = st.RecordAdmission(ctx, contracts.Admission{
		ID:           "adm-2",
		SessionID:    "sess-2",
		ActorID:      "dev-1",
		RepoName:     "repo",
		BranchName:   "feat-b",
		CommitSHA:    "bbb222",
		SpecID:       "spec-b",
		ChecksPassed: false,
		CreatedAt:    base.Add(2 * time.Minute),
	})
	_, _ = st.RecordAdmission(ctx, contracts.Admission{
		ID:           "adm-3",
		SessionID:    "sess-3",
		ActorID:      "dev-1",
		RepoName:     "repo",
		BranchName:   "feat-a",
		CommitSHA:    "ccc333",
		SpecID:       "spec-a",
		ChecksPassed: true,
		CreatedAt:    base.Add(5 * time.Minute),
	})

	allAdm, err := st.ListAdmissions(ctx, "", 10)
	if err != nil {
		t.Fatalf("list admissions: %v", err)
	}
	if len(allAdm) != 3 || allAdm[0].ID != "adm-3" || allAdm[2].ID != "adm-1" {
		t.Fatalf("expected newest-first admissions, got %+v", allAdm)
	}

	specAAdm, err := st.ListAdmissions(ctx, "spec-a", 1)
	if err != nil {
		t.Fatalf("list admissions spec-a: %v", err)
	}
	if len(specAAdm) != 1 || specAAdm[0].ID != "adm-3" {
		t.Fatalf("expected single newest spec-a admission, got %+v", specAAdm)
	}

	_ = st.InsertAuditEvents(ctx, []contracts.AuditEvent{
		{OccurredAt: base, ActorID: "dev-1", AgentKind: "agy", SessionID: "s1", Phase: contracts.PhaseImplement, HookEvent: "pre_tool", Decision: "allow"},
		{OccurredAt: base.Add(time.Minute), ActorID: "dev-1", AgentKind: "agy", SessionID: "s1", Phase: contracts.PhaseImplement, HookEvent: "pre_tool", Decision: "deny", Reason: "blocked"},
		{OccurredAt: base.Add(2 * time.Minute), ActorID: "dev-1", AgentKind: "codex", SessionID: "s2", Phase: contracts.PhaseReview, HookEvent: "pre_tool", Decision: "deny", Reason: "read-only"},
	})

	denied, err := st.ListAuditEvents(ctx, AuditFilter{Decision: "deny", Limit: 10})
	if err != nil {
		t.Fatalf("list audit denied: %v", err)
	}
	if len(denied) != 2 || denied[0].SessionID != "s2" || denied[1].SessionID != "s1" {
		t.Fatalf("unexpected denied audit events: %+v", denied)
	}

	s1Denied, err := st.ListAuditEvents(ctx, AuditFilter{SessionID: "s1", Decision: "deny", Limit: 10})
	if err != nil {
		t.Fatalf("list audit s1 denied: %v", err)
	}
	if len(s1Denied) != 1 || s1Denied[0].Reason != "blocked" {
		t.Fatalf("unexpected s1 denied audit events: %+v", s1Denied)
	}
}
