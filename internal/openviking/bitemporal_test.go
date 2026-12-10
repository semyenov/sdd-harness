package openviking

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestTemporalStore_UpsertAndActiveAt(t *testing.T) {
	store := NewTemporalStore()

	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t1 := t0.Add(24 * time.Hour)
	t2 := t0.Add(48 * time.Hour)
	t3 := t0.Add(72 * time.Hour)

	store.Upsert(TemporalRecord{
		URI:       "viking://resources/mem/b",
		Title:     "Record B",
		Summary:   "Active from t0 to t2",
		ValidFrom: t0,
		ValidUntil: func() *time.Time {
			v := t2
			return &v
		}(),
	})
	store.Upsert(TemporalRecord{
		URI:       "viking://resources/mem/a",
		Title:     "Record A",
		Summary:   "Active from t1 onward",
		ValidFrom: t1,
	})

	// Before t0: nothing active.
	if got := store.ActiveAt(t0.Add(-time.Second)); len(got) != 0 {
		t.Fatalf("expected 0 active records before t0, got %d", len(got))
	}

	// At t0 (inclusive ValidFrom): only B is active.
	got := store.ActiveAt(t0)
	if len(got) != 1 || got[0].URI != "viking://resources/mem/b" {
		t.Fatalf("expected only B at t0, got %+v", got)
	}

	// At t1: both A and B are active, sorted deterministically by URI (A then B).
	got = store.ActiveAt(t1)
	if len(got) != 2 {
		t.Fatalf("expected 2 active records at t1, got %d", len(got))
	}
	if got[0].URI != "viking://resources/mem/a" || got[1].URI != "viking://resources/mem/b" {
		t.Fatalf("expected deterministic URI ordering [a, b], got [%s, %s]", got[0].URI, got[1].URI)
	}

	// At t2 (exclusive ValidUntil for B): only A is active.
	got = store.ActiveAt(t2)
	if len(got) != 1 || got[0].URI != "viking://resources/mem/a" {
		t.Fatalf("expected only A at t2, got %+v", got)
	}

	// At t3: A remains open-ended active.
	got = store.ActiveAt(t3)
	if len(got) != 1 || got[0].URI != "viking://resources/mem/a" {
		t.Fatalf("expected only A at t3, got %+v", got)
	}
}

func TestTemporalStore_SupersedeAndPointInTimeAsOf(t *testing.T) {
	store := NewTemporalStore()

	t0 := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	t1 := time.Date(2026, 2, 10, 10, 0, 0, 0, time.UTC)

	oldURI := "viking://resources/adr/auth-v1"
	newURI := "viking://resources/adr/auth-v2"

	store.Upsert(TemporalRecord{
		URI:       oldURI,
		Title:     "Auth v1",
		Summary:   "Cookie sessions",
		ValidFrom: t0,
	})
	store.Upsert(TemporalRecord{
		URI:       newURI,
		Title:     "Auth v2",
		Summary:   "Short-lived JWTs",
		ValidFrom: t1,
	})

	if err := store.Supersede(oldURI, newURI, t1); err != nil {
		t.Fatalf("Supersede returned unexpected error: %v", err)
	}

	// Point-in-time (--as-of) before supersession: old record is active with metadata populated.
	asOfBefore := store.ActiveAt(t1.Add(-time.Nanosecond))
	if len(asOfBefore) != 1 || asOfBefore[0].URI != oldURI {
		t.Fatalf("expected only %s before t1, got %+v", oldURI, asOfBefore)
	}
	if asOfBefore[0].SupersededBy != newURI {
		t.Fatalf("expected SupersededBy=%q, got %q", newURI, asOfBefore[0].SupersededBy)
	}
	if asOfBefore[0].ValidUntil == nil || !asOfBefore[0].ValidUntil.Equal(t1) {
		t.Fatalf("expected ValidUntil=%v, got %v", t1, asOfBefore[0].ValidUntil)
	}

	// Point-in-time (--as-of) at supersession timestamp: old is excluded, new is active.
	asOfAt := store.ActiveAt(t1)
	if len(asOfAt) != 1 || asOfAt[0].URI != newURI {
		t.Fatalf("expected only %s at t1, got %+v", newURI, asOfAt)
	}
}

func TestTemporalStore_SupersedeErrors(t *testing.T) {
	store := NewTemporalStore()
	now := time.Now().UTC()

	if err := store.Supersede("", "viking://resources/new", now); err == nil {
		t.Fatal("expected error for empty oldURI")
	}
	if err := store.Supersede("viking://resources/old", "", now); err == nil {
		t.Fatal("expected error for empty newURI")
	}
	err := store.Supersede("viking://resources/missing", "viking://resources/new", now)
	if !errors.Is(err, ErrTemporalRecordNotFound) {
		t.Fatalf("expected ErrTemporalRecordNotFound, got %v", err)
	}
}

func TestTemporalStore_ConcurrentAccess(t *testing.T) {
	store := NewTemporalStore()
	base := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

	const workers = 16
	const iters = 50

	var wg sync.WaitGroup
	wg.Add(workers * 3)

	// Writers upserting records.
	for w := 0; w < workers; w++ {
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				uri := fmt.Sprintf("viking://resources/mem/%d-%d", id, i)
				store.Upsert(TemporalRecord{
					URI:       uri,
					Title:     "Entry",
					Summary:   "Concurrent upsert",
					ValidFrom: base.Add(time.Duration(i) * time.Minute),
				})
			}
		}(w)
	}

	// Writers superseding records.
	for w := 0; w < workers; w++ {
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				oldURI := fmt.Sprintf("viking://resources/mem/%d-%d", id, i)
				newURI := fmt.Sprintf("viking://resources/mem/%d-%d-v2", id, i)
				_ = store.Supersede(oldURI, newURI, base.Add(time.Duration(i+1)*time.Minute))
			}
		}(w)
	}

	// Readers querying point-in-time snapshots and mutating returned slices/pointers.
	for w := 0; w < workers; w++ {
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				res := store.ActiveAt(base.Add(time.Duration(i) * time.Minute))
				for idx := range res {
					if res[idx].ValidUntil != nil {
						*res[idx].ValidUntil = time.Time{}
					}
				}
			}
		}(w)
	}

	wg.Wait()
}
