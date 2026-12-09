package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestMemoryStore_ListAuditEventsPage_CursorAndFilters(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	base := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	events := []contracts.AuditEvent{
		{OccurredAt: base.Add(1 * time.Second), ActorID: "u1", SessionID: "s1", Decision: "allow", Reason: "r1"},
		{OccurredAt: base.Add(2 * time.Second), ActorID: "u1", SessionID: "s1", Decision: "deny", Reason: "r2"},
		// Same timestamp as previous to verify tie-breaking by ID DESC.
		{OccurredAt: base.Add(2 * time.Second), ActorID: "u1", SessionID: "s1", Decision: "deny", Reason: "r3"},
		{OccurredAt: base.Add(3 * time.Second), ActorID: "u2", SessionID: "s2", Decision: "deny", Reason: "r4"},
		{OccurredAt: base.Add(4 * time.Second), ActorID: "u1", SessionID: "s1", Decision: "allow", Reason: "r5"},
	}
	if err := repo.InsertAuditEvents(ctx, events); err != nil {
		t.Fatalf("InsertAuditEvents: %v", err)
	}

	// Paginate with limit 2 and collect all 5 items in (occurred_at DESC, id DESC) order.
	var collected []store.AuditEventPageItem
	filter := store.AuditExportFilter{Limit: 2}
	for {
		page, err := repo.ListAuditEventsPage(ctx, filter)
		if err != nil {
			t.Fatalf("ListAuditEventsPage: %v", err)
		}
		if len(page) == 0 {
			break
		}
		collected = append(collected, page...)
		if len(page) < filter.Limit {
			break
		}
		last := page[len(page)-1]
		ts := last.Event.OccurredAt.UTC()
		filter.CursorOccurredAt = &ts
		filter.CursorID = last.ID
	}

	if len(collected) != 5 {
		t.Fatalf("expected 5 items, got %d", len(collected))
	}
	wantReasons := []string{"r5", "r4", "r3", "r2", "r1"}
	for i, want := range wantReasons {
		if collected[i].Event.Reason != want {
			t.Fatalf("item %d: got reason %q, want %q", i, collected[i].Event.Reason, want)
		}
	}

	// Filter by session_id, decision, from, to.
	fromTS := base.Add(2 * time.Second)
	toTS := base.Add(3 * time.Second)
	filtered, err := repo.ListAuditEventsPage(ctx, store.AuditExportFilter{
		SessionID: "s1",
		Decision:  "DENY",
		From:      &fromTS,
		To:        &toTS,
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("ListAuditEventsPage filtered: %v", err)
	}
	if len(filtered) != 2 {
		t.Fatalf("expected 2 filtered items, got %d", len(filtered))
	}
	if filtered[0].Event.Reason != "r3" || filtered[1].Event.Reason != "r2" {
		t.Fatalf("unexpected filtered reasons: %q, %q", filtered[0].Event.Reason, filtered[1].Event.Reason)
	}

	// Verify >500 items paginate cleanly across batches.
	bulk := make([]contracts.AuditEvent, 550)
	for i := range bulk {
		bulk[i] = contracts.AuditEvent{
			OccurredAt: base.Add(time.Duration(10+i) * time.Second),
			ActorID:    "bulk",
			SessionID:  "bulk-s",
			Decision:   "allow",
			Reason:     fmt.Sprintf("bulk-%d", i),
		}
	}
	if err := repo.InsertAuditEvents(ctx, bulk); err != nil {
		t.Fatalf("InsertAuditEvents bulk: %v", err)
	}
	total := 0
	bulkFilter := store.AuditExportFilter{SessionID: "bulk-s", Limit: 500}
	batches := 0
	for {
		page, err := repo.ListAuditEventsPage(ctx, bulkFilter)
		if err != nil {
			t.Fatalf("ListAuditEventsPage bulk: %v", err)
		}
		batches++
		total += len(page)
		if len(page) < 500 {
			break
		}
		last := page[len(page)-1]
		ts := last.Event.OccurredAt.UTC()
		bulkFilter.CursorOccurredAt = &ts
		bulkFilter.CursorID = last.ID
	}
	if total != 550 || batches != 2 {
		t.Fatalf("expected 550 items across 2 batches, got %d items across %d batches", total, batches)
	}
}
