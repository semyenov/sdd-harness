package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestMemoryStore_ADRs_BiTemporalAndSupersede(t *testing.T) {
	ctx := context.Background()
	ms := NewMemoryStore()

	t0 := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	adr1, inserted, err := ms.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-1",
		Scope:      contracts.ADRScopePlatform,
		RepoName:   "platform",
		SourcePath: "docs/adr/0001-db.md",
		Title:      "Use Postgres 16",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "# ADR-0001",
		ValidFrom:  &t0,
	})
	if err != nil || !inserted {
		t.Fatalf("UpsertADR adr1: err=%v inserted=%v", err, inserted)
	}
	if adr1.ValidFrom == nil || !adr1.ValidFrom.Equal(t0) {
		t.Fatalf("expected ValidFrom=%v, got %v", t0, adr1.ValidFrom)
	}
	if adr1.ValidUntil != nil || adr1.SupersededBy != "" {
		t.Fatalf("expected empty ValidUntil and SupersededBy, got %v / %q", adr1.ValidUntil, adr1.SupersededBy)
	}

	adr2, _, err := ms.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-1",
		Scope:      contracts.ADRScopePlatform,
		RepoName:   "platform",
		SourcePath: "docs/adr/0002-db.md",
		Title:      "Upgrade to Postgres 17",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "# ADR-0002",
	})
	if err != nil {
		t.Fatalf("UpsertADR adr2: err=%v", err)
	}
	if adr2.ValidFrom == nil {
		t.Fatalf("expected default ValidFrom to be set on insert")
	}

	// Self-supersede must be rejected.
	if _, err := ms.SupersedeADR(ctx, adr1.ID, adr1.ID, time.Now().UTC()); err == nil {
		t.Fatalf("expected error on self-supersede, got nil")
	}

	// Cross-project supersede must be rejected.
	otherProjADR, _, err := ms.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-2",
		Scope:      contracts.ADRScopePlatform,
		RepoName:   "platform",
		SourcePath: "docs/adr/0001-other.md",
		Title:      "Other Project ADR",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "# Other",
	})
	if err != nil {
		t.Fatalf("UpsertADR otherProjADR: err=%v", err)
	}
	if _, err := ms.SupersedeADR(ctx, adr1.ID, otherProjADR.ID, time.Now().UTC()); err == nil {
		t.Fatalf("expected error on cross-project supersede, got nil")
	}

	// Missing ADR must return ErrNotFound.
	if _, err := ms.SupersedeADR(ctx, "missing-id", adr2.ID, time.Now().UTC()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// Valid supersede updates status, valid_until, and superseded_by.
	tSuperseded := time.Date(2026, 6, 1, 9, 30, 0, 0, time.UTC)
	superseded, err := ms.SupersedeADR(ctx, adr1.ID, adr2.ID, tSuperseded)
	if err != nil {
		t.Fatalf("SupersedeADR: %v", err)
	}
	if superseded.Status != contracts.ADRStatusSuperseded {
		t.Fatalf("expected status=%s, got %s", contracts.ADRStatusSuperseded, superseded.Status)
	}
	if superseded.ValidUntil == nil || !superseded.ValidUntil.Equal(tSuperseded) {
		t.Fatalf("expected ValidUntil=%v, got %v", tSuperseded, superseded.ValidUntil)
	}
	if superseded.SupersededBy != adr2.ID {
		t.Fatalf("expected SupersededBy=%q, got %q", adr2.ID, superseded.SupersededBy)
	}

	// Verify persistence via GetADR.
	fetched, err := ms.GetADR(ctx, adr1.ID)
	if err != nil {
		t.Fatalf("GetADR: %v", err)
	}
	if fetched.Status != contracts.ADRStatusSuperseded || fetched.SupersededBy != adr2.ID || fetched.ValidUntil == nil || !fetched.ValidUntil.Equal(tSuperseded) {
		t.Fatalf("persisted ADR mismatch: %+v", fetched)
	}
}
