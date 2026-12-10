package contextpack

import (
	"strings"
	"testing"
)

func TestLayeredBudgetQuotasAndArchOverviewReservation(t *testing.T) {
	total := 1000
	arch := strings.Repeat("A", 100) // fits inside L0 (150)
	makeItems := func(n, size int, trust string) []MaterialItem {
		out := make([]MaterialItem, n)
		for i := range out {
			out[i] = MaterialItem{
				MaterialID: trust + string(rune('a'+i)),
				TrustLevel: trust,
				BodyText:   strings.Repeat("x", size),
			}
		}
		return out
	}

	res := ApplyLayeredBudget(
		total,
		arch,
		makeItems(5, 40, "canonical"),
		makeItems(5, 80, "canonical"),
		makeItems(10, 100, "canonical"),
		makeItems(5, 80, "task_evidence"),
	)

	if res.ArchitectureOverview != arch {
		t.Fatalf("expected ArchitectureOverview to be reserved in L0")
	}
	if res.UsedL0 > 150 {
		t.Fatalf("L0 exceeded 15%% quota: %d > 150", res.UsedL0)
	}
	if res.UsedL1 > 200 {
		t.Fatalf("L1 exceeded 20%% quota: %d > 200", res.UsedL1)
	}
	if res.UsedL2 > 450 {
		t.Fatalf("L2 exceeded 45%% quota: %d > 450", res.UsedL2)
	}
	if res.UsedL3 > 200 {
		t.Fatalf("L3 exceeded 20%% quota: %d > 200", res.UsedL3)
	}
}

func TestExpandL1NeighborsVisitedAndProjectIsolation(t *testing.T) {
	adj := map[string][]GraphNode{
		"A": {
			{ID: "B", ProjectID: "alpha", URI: "viking://resources/projects/alpha/repos/org/b"},
			{ID: "A", ProjectID: "alpha", URI: "viking://resources/projects/alpha/repos/org/a"},
			{ID: "B", ProjectID: "alpha", URI: "viking://resources/projects/alpha/repos/org/b"},
			{ID: "C", ProjectID: "beta", URI: "viking://resources/projects/beta/repos/org/c"},
		},
		"B": {
			{ID: "D", ProjectID: "alpha", URI: "viking://resources/projects/alpha/repos/org/d"},
		},
	}

	got := ExpandL1Neighbors("alpha", "A", adj)
	if len(got) != 1 || got[0].ID != "B" {
		t.Fatalf("expected only 1-hop same-project neighbor B, got %+v", got)
	}
}

func TestProjectScopedTargetURIs(t *testing.T) {
	got := ProjectScopedTargetURIs("payments", []string{
		"viking://resources/projects/payments/repos/acme/api/specs/s1/",
		"viking://resources/projects/other/repos/acme/other/specs/s2/",
	})
	if len(got) != 1 || got[0] != "viking://resources/projects/payments/repos/acme/api/specs/s1/" {
		t.Fatalf("unexpected scoped TargetURIs: %+v", got)
	}

	fallback := ProjectScopedTargetURIs("payments", nil)
	if len(fallback) != 1 || fallback[0] != "viking://resources/projects/payments/" {
		t.Fatalf("unexpected fallback TargetURIs: %+v", fallback)
	}
}

func TestUShapePriorityTrustLevelOrdering(t *testing.T) {
	pCanon := uShapePriority(MaterialItem{TrustLevel: "canonical", Reason: "hybrid", Tier: "l2"})
	pTask := uShapePriority(MaterialItem{TrustLevel: "task_evidence", Reason: "hybrid", Tier: "l2"})
	pExt := uShapePriority(MaterialItem{TrustLevel: "external_evidence", Reason: "hybrid", Tier: "l2"})
	if !(pCanon > pTask && pTask > pExt) {
		t.Fatalf("expected canonical (%d) > task_evidence (%d) > external_evidence (%d)", pCanon, pTask, pExt)
	}
}
