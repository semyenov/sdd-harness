package store

import (
	"context"
	"encoding/hex"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestRecoveryLeaseHashedPageSecretAndPersistentHandoffPin(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	_ = st.UpsertActor(ctx, Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: HashToken("tok-1"), Active: true})

	for i := 0; i < 3; i++ {
		_, _ = st.AppendEvent(ctx, contracts.Event{Kind: contracts.EventContextUpdated, EntityID: "e", Summary: "ev"})
	}

	snap, err := st.CreateRecoverySnapshot(ctx, "dev-1", "all", 10, 5*time.Minute, 30*time.Minute)
	if err != nil {
		t.Fatalf("CreateRecoverySnapshot: %v", err)
	}
	memSnap := st.snapshots[snap.SnapshotID]
	if memSnap == nil {
		t.Fatalf("snapshot %s not stored", snap.SnapshotID)
	}
	if len(memSnap.PageSecretHash) != 64 {
		t.Fatalf("expected 64-char SHA-256 hex in PageSecretHash, got len=%d (%q)", len(memSnap.PageSecretHash), memSnap.PageSecretHash)
	}
	if _, err := hex.DecodeString(memSnap.PageSecretHash); err != nil {
		t.Fatalf("PageSecretHash must be valid hex: %v", err)
	}

	// page_token привязан к leaseToken: чужой leaseToken не проходит валидацию.
	if _, err := st.GetRecoveryPage(ctx, "dev-1", snap.SnapshotID, snap.LeaseToken, snap.PageToken, 10); err != nil {
		t.Fatalf("expected valid page fetch, got %v", err)
	}
	if _, ok := parsePageToken(snap.SnapshotID, "different-lease-token", memSnap.PageSecretHash, snap.PageToken); ok {
		t.Fatalf("page token must not validate with a different lease token")
	}

	// ValidateRecoveryHandoff выставляет HandoffPinned=true и защищает события даже после ReleaseRecoveryLease.
	_, release1, err := st.ValidateRecoveryHandoff(ctx, "dev-1", snap.SnapshotID, snap.LeaseToken, snap.Epoch, snap.Cursor)
	if err != nil {
		t.Fatalf("ValidateRecoveryHandoff 1: %v", err)
	}
	_, release2, err := st.ValidateRecoveryHandoff(ctx, "dev-1", snap.SnapshotID, snap.LeaseToken, snap.Epoch, snap.Cursor)
	if err != nil {
		t.Fatalf("ValidateRecoveryHandoff 2: %v", err)
	}
	if !memSnap.HandoffPinned {
		t.Fatalf("expected HandoffPinned=true during active handoff")
	}
	if err := st.ReleaseRecoveryLease(ctx, "dev-1", snap.SnapshotID, snap.LeaseToken); err != nil {
		t.Fatalf("ReleaseRecoveryLease: %v", err)
	}
	// Добавляем событие сверх cursor и пробуем обрезать до highWatermark -- курсор должен остаться защищенным.
	_, _ = st.AppendEvent(ctx, contracts.Event{Kind: contracts.EventContextUpdated, EntityID: "e4", Summary: "ev4"})
	stAfterPrune, err := st.PruneEvents(ctx, 100)
	if err != nil {
		t.Fatalf("PruneEvents while pinned: %v", err)
	}
	if stAfterPrune.RetentionBoundary > snap.Cursor {
		t.Fatalf("PruneEvents bypassed active handoff pin: boundary=%d > cursor=%d", stAfterPrune.RetentionBoundary, snap.Cursor)
	}

	// Освобождение первого пина НЕ должно снимать HandoffPinned пока активен второй.
	release1()
	if !memSnap.HandoffPinned {
		t.Fatalf("HandoffPinned cleared prematurely while second pin is active")
	}
	release2()
	if memSnap.HandoffPinned {
		t.Fatalf("expected HandoffPinned=false after all pins released")
	}
	stFinal, err := st.PruneEvents(ctx, 100)
	if err != nil {
		t.Fatalf("PruneEvents after unpin: %v", err)
	}
	if stFinal.RetentionBoundary != stFinal.HighWatermark {
		t.Fatalf("expected full prune after unpin, boundary=%d hw=%d", stFinal.RetentionBoundary, stFinal.HighWatermark)
	}
}

func TestUpsertSpecResetsApprovedStatusOnContentChange(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()
	sp, _, err := st.UpsertSpec(ctx, "demo-spec", "Demo", "", "sha-v1")
	if err != nil {
		t.Fatal(err)
	}
	approved, err := st.ApproveSpec(ctx, "demo-spec", "sha-v1", sp.Revision, "admin-1")
	if err != nil || approved.Status != contracts.SpecApproved {
		t.Fatalf("ApproveSpec: %+v err=%v", approved, err)
	}
	updated, changed, err := st.UpsertSpec(ctx, "demo-spec", "Demo v2", "", "sha-v2")
	if err != nil || !changed {
		t.Fatalf("UpsertSpec v2: changed=%v err=%v", changed, err)
	}
	if updated.Status != contracts.SpecDraft {
		t.Fatalf("expected UpsertSpec with new SHA to reset status to draft, got %s", updated.Status)
	}
}
