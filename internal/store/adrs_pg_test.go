package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPGStore_ADRs_ProjectIsolationAndIdempotentUpsert(t *testing.T) {
	ctx := context.Background()
	pg := openIsolatedPostgresStore(t)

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

func TestPGStore_ADRs_LinkIsolationInvalidUUIDAndSearchParity(t *testing.T) {
	ctx := context.Background()
	pg := openIsolatedPostgresStore(t)

	adrA, _, err := pg.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "project-a",
		Scope:      contracts.ADRScopeService,
		RepoName:   "service-one",
		SourcePath: "docs/adr/0001-alpha.md",
		TicketKey:  "SDD-777",
		Title:      `100% coverage for a_b path\dir`,
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Alpha body text",
	})
	if err != nil {
		t.Fatalf("UpsertADR adrA: %v", err)
	}
	adrA2, _, err := pg.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "project-a",
		Scope:      contracts.ADRScopeService,
		RepoName:   "service-one",
		SourcePath: "docs/adr/0002-beta.md",
		TicketKey:  "SDD-888",
		Title:      "1000 coverage for axb pathXdir",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Beta body text",
	})
	if err != nil {
		t.Fatalf("UpsertADR adrA2: %v", err)
	}
	adrB, _, err := pg.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "project-b",
		Scope:      contracts.ADRScopeService,
		RepoName:   "service-two",
		SourcePath: "docs/adr/0001-other.md",
		TicketKey:  "OTH-100",
		Title:      "Other Project ADR",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Other project body",
	})
	if err != nil {
		t.Fatalf("UpsertADR adrB: %v", err)
	}

	// 1. Cross-project CreateADRLink must be rejected with error matching MemoryStore.
	if _, err := pg.CreateADRLink(ctx, adrA.ID, adrB.ID, contracts.ADRLinkRelatesTo); err == nil || !strings.Contains(err.Error(), "cannot link ADRs across different projects") {
		t.Fatalf("expected cross-project link rejection, got %v", err)
	}
	outLinks, inLinks, err := pg.ListADRLinks(ctx, adrA.ID)
	if err != nil || len(outLinks) != 0 || len(inLinks) != 0 {
		t.Fatalf("expected zero links after rejected cross-project attempt, err=%v out=%+v in=%+v", err, outLinks, inLinks)
	}

	// 2. Missing ADR UUID and malformed UUID in CreateADRLink must return ErrNotFound.
	missingID := uuid.NewString()
	if _, err := pg.CreateADRLink(ctx, adrA.ID, missingID, contracts.ADRLinkRelatesTo); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing target ADR, got %v", err)
	}
	if _, err := pg.CreateADRLink(ctx, missingID, adrA.ID, contracts.ADRLinkRelatesTo); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing source ADR, got %v", err)
	}
	if _, err := pg.CreateADRLink(ctx, "not-a-uuid", adrA.ID, contracts.ADRLinkRelatesTo); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for malformed fromID, got %v", err)
	}
	if _, err := pg.CreateADRLink(ctx, adrA.ID, "not-a-uuid", contracts.ADRLinkRelatesTo); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for malformed toID, got %v", err)
	}

	// 3. GetADR, ApproveADR, and SupersedeADR must map malformed UUIDs to ErrNotFound.
	if _, err := pg.GetADR(ctx, "bad-uuid"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetADR malformed UUID: want ErrNotFound, got %v", err)
	}
	if _, err := pg.ApproveADR(ctx, "bad-uuid"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ApproveADR malformed UUID: want ErrNotFound, got %v", err)
	}
	now := time.Now().UTC()
	if _, err := pg.SupersedeADR(ctx, "bad-uuid", adrA.ID, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SupersedeADR malformed oldID: want ErrNotFound, got %v", err)
	}
	if _, err := pg.SupersedeADR(ctx, adrA.ID, "bad-uuid", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SupersedeADR malformed newID: want ErrNotFound, got %v", err)
	}
	if _, err := pg.SupersedeADR(ctx, "same-id", "same-id", now); err == nil || !strings.Contains(err.Error(), "cannot supersede an ADR with itself") {
		t.Fatalf("SupersedeADR self-supersede: got %v", err)
	}
	if _, err := pg.SupersedeADR(ctx, adrA.ID, adrA.ID, now); err == nil || !strings.Contains(err.Error(), "cannot supersede an ADR with itself") {
		t.Fatalf("SupersedeADR valid-UUID self-supersede: got %v", err)
	}

	// 3b. Duplicate CreateADRLink idempotency plus DeleteADRLink/ListADRLinks invalid and uppercase UUID handling.
	if _, err := pg.CreateADRLink(ctx, adrA.ID, adrA2.ID, contracts.ADRLinkRelatesTo); err != nil {
		t.Fatalf("CreateADRLink first: %v", err)
	}
	if _, err := pg.CreateADRLink(ctx, strings.ToUpper(adrA.ID), strings.ToUpper(adrA2.ID), contracts.ADRLinkRelatesTo); err != nil {
		t.Fatalf("CreateADRLink duplicate uppercase: %v", err)
	}
	outUpper, inUpper, err := pg.ListADRLinks(ctx, " "+strings.ToUpper(adrA.ID)+" ")
	if err != nil || len(outUpper) != 1 || len(inUpper) != 0 {
		t.Fatalf("ListADRLinks uppercase UUID: err=%v out=%+v in=%+v", err, outUpper, inUpper)
	}
	outBad, inBad, err := pg.ListADRLinks(ctx, "not-a-uuid")
	if err != nil || len(outBad) != 0 || len(inBad) != 0 {
		t.Fatalf("ListADRLinks invalid UUID: err=%v out=%+v in=%+v", err, outBad, inBad)
	}
	deleted, err := pg.DeleteADRLink(ctx, "not-a-uuid", adrA2.ID, contracts.ADRLinkRelatesTo)
	if err != nil || deleted {
		t.Fatalf("DeleteADRLink invalid fromID: deleted=%v err=%v", deleted, err)
	}
	deleted, err = pg.DeleteADRLink(ctx, adrA.ID, "not-a-uuid", contracts.ADRLinkRelatesTo)
	if err != nil || deleted {
		t.Fatalf("DeleteADRLink invalid toID: deleted=%v err=%v", deleted, err)
	}
	deleted, err = pg.DeleteADRLink(ctx, strings.ToUpper(adrA.ID), strings.ToUpper(adrA2.ID), contracts.ADRLinkRelatesTo)
	if err != nil || !deleted {
		t.Fatalf("DeleteADRLink uppercase UUID: deleted=%v err=%v", deleted, err)
	}

	// 4. ListADRs escapes %, _, and \ as literal characters.
	pctList, err := pg.ListADRs(ctx, contracts.ADRFilter{ProjectID: "project-a", Query: "100%"})
	if err != nil {
		t.Fatalf("ListADRs 100%%: %v", err)
	}
	if len(pctList) != 1 || pctList[0].ID != adrA.ID {
		t.Fatalf("expected only adrA for literal 100%% query (excluding %s), got %+v", adrA2.ID, pctList)
	}

	underscoreList, err := pg.ListADRs(ctx, contracts.ADRFilter{ProjectID: "project-a", Query: "a_b"})
	if err != nil {
		t.Fatalf("ListADRs a_b: %v", err)
	}
	if len(underscoreList) != 1 || underscoreList[0].ID != adrA.ID {
		t.Fatalf("expected only adrA for literal a_b query (excluding %s), got %+v", adrA2.ID, underscoreList)
	}

	backslashList, err := pg.ListADRs(ctx, contracts.ADRFilter{ProjectID: "project-a", Query: `path\dir`})
	if err != nil {
		t.Fatalf("ListADRs backslash: %v", err)
	}
	if len(backslashList) != 1 || backslashList[0].ID != adrA.ID {
		t.Fatalf("expected only adrA for literal backslash query (excluding %s), got %+v", adrA2.ID, backslashList)
	}

	// 5. ListADRs matches ticket_key case-insensitively (MemoryStore parity).
	ticketList, err := pg.ListADRs(ctx, contracts.ADRFilter{ProjectID: "project-a", Query: "sdd-777"})
	if err != nil {
		t.Fatalf("ListADRs ticket_key: %v", err)
	}
	if len(ticketList) != 1 || ticketList[0].ID != adrA.ID {
		t.Fatalf("expected only adrA for ticket_key query sdd-777, got %+v", ticketList)
	}
}
