package store

import (
	"context"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestPGStoreListEventsBefore(t *testing.T) {
	ctx := context.Background()
	st := openIsolatedPostgresStore(t)

	var seqs []int64
	for i := range 6 {
		ev, err := st.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventSpecUpdated,
			EntityID: "e",
			SpecID:   "action-pages",
			Summary:  "ev",
		})
		if err != nil {
			t.Fatalf("AppendEvent %d: %v", i, err)
		}
		seqs = append(seqs, ev.Seq)
	}

	// Latest 3 events (beforeSeq=0) -> newest-first: seqs[5], seqs[4], seqs[3].
	got, err := st.ListEventsBefore(ctx, 0, 3)
	if err != nil {
		t.Fatalf("ListEventsBefore(0, 3): %v", err)
	}
	if len(got) != 3 || got[0].Seq != seqs[5] || got[1].Seq != seqs[4] || got[2].Seq != seqs[3] {
		t.Fatalf("unexpected latest page: %+v", got)
	}

	// Next older page using beforeSeq=seqs[3] -> seqs[2], seqs[1], seqs[0].
	older, err := st.ListEventsBefore(ctx, seqs[3], 5)
	if err != nil {
		t.Fatalf("ListEventsBefore(%d, 5): %v", seqs[3], err)
	}
	if len(older) != 3 || older[0].Seq != seqs[2] || older[1].Seq != seqs[1] || older[2].Seq != seqs[0] {
		t.Fatalf("unexpected older page: %+v", older)
	}

	// Before the very first seq -> empty.
	empty, err := st.ListEventsBefore(ctx, seqs[0], 5)
	if err != nil {
		t.Fatalf("ListEventsBefore(%d, 5): %v", seqs[0], err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected 0 events before first seq, got %d", len(empty))
	}
}
