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

func TestMemoryStoreSupersedesPendingDeleteAndMultirepoRecoveryURI(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	if err := st.UpsertActor(ctx, Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: HashToken("tok"), Active: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertSource(ctx, Source{ID: "src-1", Name: "repo-a", Kind: "git", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	const uri = "viking://resources/git/repo-a/docs/guide.md"
	res1, err := st.CommitSourceVersion(ctx, AtomicIngestInput{
		Material: UpsertMaterialInput{
			SourceID:    "src-1",
			ExternalKey: "git:repo-a:docs/guide.md",
			Zone:        contracts.ZoneConfirmed,
			VikingURI:   uri,
			Title:       "Guide",
			BodyText:    "# Guide\n\nBody.\n",
		},
	})
	if err != nil {
		t.Fatalf("CommitSourceVersion v1: %v", err)
	}
	if err := st.RevokeMaterial(ctx, res1.Material.ID); err != nil {
		t.Fatalf("RevokeMaterial: %v", err)
	}
	pendingAfterRevoke, err := st.ListPendingPublicationIntents(ctx, 50)
	if err != nil {
		t.Fatalf("ListPendingPublicationIntents after revoke: %v", err)
	}
	hasDelete := false
	for _, it := range pendingAfterRevoke {
		if it.Status == PublicationPendingDelete {
			hasDelete = true
		}
	}
	if !hasDelete {
		t.Fatalf("expected pending_delete intent after revoke, got %+v", pendingAfterRevoke)
	}

	// Restore exact same content -> pending_delete MUST be superseded.
	res2, err := st.CommitSourceVersion(ctx, AtomicIngestInput{
		Material: UpsertMaterialInput{
			SourceID:    "src-1",
			ExternalKey: "git:repo-a:docs/guide.md",
			Zone:        contracts.ZoneConfirmed,
			VikingURI:   uri,
			Title:       "Guide",
			BodyText:    "# Guide\n\nBody.\n",
		},
	})
	if err != nil {
		t.Fatalf("CommitSourceVersion restore: %v", err)
	}
	pendingAfterRestore, err := st.ListPendingPublicationIntents(ctx, 50)
	if err != nil {
		t.Fatalf("ListPendingPublicationIntents after restore: %v", err)
	}
	if len(pendingAfterRestore) != 1 || pendingAfterRestore[0].ID != res2.Intent.ID || pendingAfterRestore[0].Status != PublicationPending {
		t.Fatalf("expected only restored pending intent (pending_delete superseded), got %+v", pendingAfterRestore)
	}

	// Multirepo specs with identical slug MUST produce distinct spec://<repo>/<slug> URIs.
	if _, _, err := st.UpsertSpecForRepo(ctx, "repo-a", "auth", "Auth A", res2.Material.ID, HashBytes([]byte("a")), "internal"); err != nil {
		t.Fatalf("UpsertSpecForRepo repo-a: %v", err)
	}
	if _, _, err := st.UpsertSpecForRepo(ctx, "repo-b", "auth", "Auth B", res2.Material.ID, HashBytes([]byte("b")), "internal"); err != nil {
		t.Fatalf("UpsertSpecForRepo repo-b: %v", err)
	}
	if _, _, err := st.UpsertSpecForRepo(ctx, "", "legacy", "Legacy", res2.Material.ID, HashBytes([]byte("c")), "internal"); err != nil {
		t.Fatalf("UpsertSpecForRepo legacy: %v", err)
	}

	snap, err := st.CreateRecoverySnapshot(ctx, "dev-1", "all", 50, time.Minute, 5*time.Minute)
	if err != nil {
		t.Fatalf("CreateRecoverySnapshot: %v", err)
	}
	page, err := st.GetRecoveryPage(ctx, "dev-1", snap.SnapshotID, snap.LeaseToken, snap.PageToken, 50)
	if err != nil {
		t.Fatalf("GetRecoveryPage: %v", err)
	}
	uris := make(map[string]bool)
	for _, it := range page.Items {
		if it.Kind == "spec" {
			uris[it.URI] = true
		}
	}
	for _, want := range []string{"spec://repo-a/auth", "spec://repo-b/auth", "spec://legacy"} {
		if !uris[want] {
			t.Fatalf("expected spec URI %q in recovery snapshot, got %+v", want, uris)
		}
	}
}
