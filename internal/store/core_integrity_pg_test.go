package store

import (
	"context"
	"encoding/hex"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPGStoreRecoveryLeaseHashHandoffPinAndUpsertSpecReset(t *testing.T) {
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	pg := NewPGStore(pool)
	suffix := uuid.NewString()[:8]
	actorID := "pg-int-" + suffix
	if err := pg.UpsertActor(ctx, Actor{ID: actorID, Name: "PG Int", Role: contracts.RoleMember, TokenHash: HashToken("tok-" + suffix), Active: true}); err != nil {
		t.Fatal(err)
	}

	snap, err := pg.CreateRecoverySnapshot(ctx, actorID, "all", 10, 5*time.Minute, 30*time.Minute)
	if err != nil {
		t.Fatalf("CreateRecoverySnapshot: %v", err)
	}
	var storedHash string
	var pinned bool
	if err := pool.QueryRow(ctx, `SELECT page_secret_hash, handoff_pinned FROM recovery_leases WHERE snapshot_id = $1`, snap.SnapshotID).Scan(&storedHash, &pinned); err != nil {
		t.Fatal(err)
	}
	if len(storedHash) != 64 || pinned {
		t.Fatalf("expected 64-char SHA-256 hex and handoff_pinned=false initially, got len=%d pinned=%v", len(storedHash), pinned)
	}
	if _, err := hex.DecodeString(storedHash); err != nil {
		t.Fatalf("stored page_secret_hash is not valid hex: %v", err)
	}

	_, release, err := pg.ValidateRecoveryHandoff(ctx, actorID, snap.SnapshotID, snap.LeaseToken, snap.Epoch, snap.Cursor)
	if err != nil {
		t.Fatalf("ValidateRecoveryHandoff: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT handoff_pinned FROM recovery_leases WHERE snapshot_id = $1`, snap.SnapshotID).Scan(&pinned); err != nil || !pinned {
		t.Fatalf("expected handoff_pinned=true in DB, got pinned=%v err=%v", pinned, err)
	}
	release()
	if err := pool.QueryRow(ctx, `SELECT handoff_pinned FROM recovery_leases WHERE snapshot_id = $1`, snap.SnapshotID).Scan(&pinned); err != nil || pinned {
		t.Fatalf("expected handoff_pinned=false in DB after release, got pinned=%v err=%v", pinned, err)
	}

	slug := "pg-spec-" + suffix
	sp, _, err := pg.UpsertSpec(ctx, slug, "PG Spec", "", "sha-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pg.ApproveSpec(ctx, slug, "sha-1", sp.Revision, actorID); err != nil {
		t.Fatal(err)
	}
	sp2, changed, err := pg.UpsertSpec(ctx, slug, "PG Spec v2", "", "sha-2")
	if err != nil || !changed || sp2.Status != contracts.SpecDraft {
		t.Fatalf("expected PG UpsertSpec new SHA to reset approved -> draft, got status=%s changed=%v err=%v", sp2.Status, changed, err)
	}
}
