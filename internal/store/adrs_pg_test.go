package store

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPGStore_ADRs_ProjectIsolationAndIdempotentUpsert(t *testing.T) {
	dsn := os.Getenv("SDD_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SDD_TEST_POSTGRES_DSN is not set")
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

	// 1. Platform ADRs in different projects must be isolated
	adrA, inserted, err := pg.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:     "project-a",
		Scope:         contracts.ADRScopePlatform,
		RepoName:      "platform-repo",
		SourcePath:    "docs/adr/0001-platform.md",
		Title:         "Platform Decision A",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "# ADR-0001\nUse Postgres 17",
		AffectsC4:     []string{"billing-api"},
		DiagramRefs:   []string{"./arch.mmd"},
		CurrentSHA256: "sha-v1",
	})
	if err != nil || !inserted {
		t.Fatalf("UpsertADR project-a: err=%v inserted=%v", err, inserted)
	}

	_, _, err = pg.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:     "project-b",
		Scope:         contracts.ADRScopePlatform,
		RepoName:      "platform-repo",
		SourcePath:    "docs/adr/0001-platform.md",
		Title:         "Platform Decision B",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "# ADR-0001\nOther project",
		CurrentSHA256: "sha-b1",
	})
	if err != nil {
		t.Fatalf("UpsertADR project-b: %v", err)
	}

	listA, err := pg.ListADRs(ctx, contracts.ADRFilter{ProjectID: "project-a", Scope: contracts.ADRScopePlatform})
	if err != nil {
		t.Fatalf("ListADRs project-a: %v", err)
	}
	if len(listA) != 1 || listA[0].ProjectID != "project-a" {
		t.Fatalf("expected 1 platform ADR for project-a, got %+v", listA)
	}

	// 2. Approve and verify idempotent re-sync + revision increment on content change
	approved, err := pg.ApproveADR(ctx, adrA.ID)
	if err != nil || approved.ApprovedSHA256 != "sha-v1" {
		t.Fatalf("ApproveADR: err=%v approved=%+v", err, approved)
	}

	same, inserted, err := pg.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:     "project-a",
		Scope:         contracts.ADRScopePlatform,
		RepoName:      "platform-repo",
		SourcePath:    "docs/adr/0001-platform.md",
		Title:         "Platform Decision A",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "# ADR-0001\nUse Postgres 17",
		AffectsC4:     []string{"billing-api"},
		CurrentSHA256: "sha-v1",
	})
	if err != nil || inserted || same.Revision != 1 {
		t.Fatalf("idempotent re-sync failed: err=%v inserted=%v rev=%d", err, inserted, same.Revision)
	}

	updated, inserted, err := pg.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:     "project-a",
		Scope:         contracts.ADRScopePlatform,
		RepoName:      "platform-repo",
		SourcePath:    "docs/adr/0001-platform.md",
		Title:         "Platform Decision A v2",
		Status:        contracts.ADRStatusAmended,
		BodyMD:        "# ADR-0001\nUpdated body",
		CurrentSHA256: "sha-v2",
	})
	if err != nil || inserted || updated.Revision != 2 || updated.ApprovedSHA256 != "sha-v1" {
		t.Fatalf("content-change re-sync failed: err=%v inserted=%v rev=%d approved=%q", err, inserted, updated.Revision, updated.ApprovedSHA256)
	}

	// 3. Links and self-link rejection
	adrA2, _, err := pg.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "project-a",
		Scope:      contracts.ADRScopeService,
		RepoName:   "service-one",
		SourcePath: "docs/adr/0002-service.md",
		Title:      "Service Decision",
		Status:     contracts.ADRStatusProposed,
		BodyMD:     "# ADR-0002",
	})
	if err != nil {
		t.Fatalf("UpsertADR adrA2: %v", err)
	}
	if _, err := pg.CreateADRLink(ctx, adrA2.ID, adrA.ID, contracts.ADRLinkSupersedes); err != nil {
		t.Fatalf("CreateADRLink: %v", err)
	}
	if _, err := pg.CreateADRLink(ctx, adrA.ID, adrA.ID, contracts.ADRLinkRelatesTo); err == nil {
		t.Fatalf("expected self-link error, got nil")
	}
	fetched, err := pg.GetADR(ctx, adrA2.ID)
	if err != nil || len(fetched.OutgoingLinks) != 1 {
		t.Fatalf("GetADR with links: err=%v links=%+v", err, fetched.OutgoingLinks)
	}
}
