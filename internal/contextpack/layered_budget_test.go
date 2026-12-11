package contextpack

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sdd-harness/sdd-harness/internal/store"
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

func TestLayeredBudgetDegradesL2ToL1Overview(t *testing.T) {
	overview := strings.Repeat("o", 180)
	abstract := strings.Repeat("a", 60)
	item := MaterialItem{
		MaterialID: "mat-l2",
		TrustLevel: "canonical",
		Tier:       "l2",
		BodyText:   strings.Repeat("b", 600),
		Overview:   overview,
		Abstract:   abstract,
	}

	// total=1500 -> L1 budget = 300 bytes.
	res := ApplyLayeredBudget(1500, "", nil, []MaterialItem{item}, nil, nil)
	if len(res.L1) != 1 {
		t.Fatalf("expected 1 degraded item in L1, got %d", len(res.L1))
	}
	got := res.L1[0]
	if got.BodyText != overview {
		t.Fatalf("expected BodyText degraded to Overview (len %d), got len %d", len(overview), len(got.BodyText))
	}
	if got.Tier != "l1" {
		t.Fatalf("expected Tier=l1, got %q", got.Tier)
	}
	if got.Truncated {
		t.Fatalf("expected Truncated=false when Overview fits")
	}
	if res.UsedL1 != len(overview) {
		t.Fatalf("expected UsedL1=%d, got %d", len(overview), res.UsedL1)
	}
}

func TestLayeredBudgetDegradesToL0AndUTF8Truncation(t *testing.T) {
	abstract := strings.Repeat("a", 90)
	itemL0 := MaterialItem{
		MaterialID: "mat-l0",
		TrustLevel: "task_evidence",
		Tier:       "l2",
		BodyText:   strings.Repeat("b", 600),
		Overview:   strings.Repeat("o", 250),
		Abstract:   abstract,
	}
	// total=800 -> L1 budget = 160 bytes.
	resL0 := ApplyLayeredBudget(800, "", nil, []MaterialItem{itemL0}, nil, nil)
	if len(resL0.L1) != 1 {
		t.Fatalf("expected 1 degraded item in L1, got %d", len(resL0.L1))
	}
	if resL0.L1[0].Tier != "l0" || resL0.L1[0].BodyText != abstract || resL0.L1[0].Truncated {
		t.Fatalf("expected clean L0 degradation, got %+v", resL0.L1[0])
	}
	if resL0.UsedL1 != len(abstract) {
		t.Fatalf("expected UsedL1=%d, got %d", len(abstract), resL0.UsedL1)
	}

	// total=1000 -> L1 budget = 200 bytes (>= 128). Abstract exceeds 200 bytes with multi-byte Cyrillic runes.
	itemAbsTrunc := MaterialItem{
		MaterialID: "mat-abs-trunc",
		TrustLevel: "task_evidence",
		Tier:       "l2",
		BodyText:   strings.Repeat("Б", 300),
		Overview:   strings.Repeat("О", 200),
		Abstract:   strings.Repeat("А", 150), // 300 bytes
	}
	resAbs := ApplyLayeredBudget(1000, "", nil, []MaterialItem{itemAbsTrunc}, nil, nil)
	if len(resAbs.L1) != 1 || !resAbs.L1[0].Truncated || resAbs.L1[0].Tier != "l0" || !utf8.ValidString(resAbs.L1[0].BodyText) || len(resAbs.L1[0].BodyText) > 200 {
		t.Fatalf("expected UTF-8 truncated Abstract with Tier=l0, got %+v", resAbs.L1)
	}

	// BodyText truncation when Abstract and Overview are empty.
	itemBodyTrunc := MaterialItem{
		MaterialID: "mat-body-trunc",
		TrustLevel: "task_evidence",
		Tier:       "l2",
		BodyText:   strings.Repeat("Ж", 200), // 400 bytes
	}
	resBody := ApplyLayeredBudget(1000, "", nil, []MaterialItem{itemBodyTrunc}, nil, nil)
	if len(resBody.L1) != 1 || !resBody.L1[0].Truncated || resBody.L1[0].Tier != "l2" || !utf8.ValidString(resBody.L1[0].BodyText) || len(resBody.L1[0].BodyText) > 200 {
		t.Fatalf("expected UTF-8 truncated BodyText with Tier=l2, got %+v", resBody.L1)
	}

	// Overview truncation when Abstract is empty and Overview > remaining >= 128.
	itemOverviewTrunc := MaterialItem{
		MaterialID: "mat-ov-trunc",
		TrustLevel: "task_evidence",
		Tier:       "l2",
		BodyText:   strings.Repeat("Б", 300),
		Overview:   strings.Repeat("О", 150), // 300 bytes
	}
	resOv := ApplyLayeredBudget(1000, "", nil, []MaterialItem{itemOverviewTrunc}, nil, nil)
	if len(resOv.L1) != 1 || !resOv.L1[0].Truncated || resOv.L1[0].Tier != "l1" || !utf8.ValidString(resOv.L1[0].BodyText) || len(resOv.L1[0].BodyText) > 200 {
		t.Fatalf("expected UTF-8 truncated Overview with Tier=l1, got %+v", resOv.L1)
	}

	// Empty Tier defaults to l2 when truncating BodyText.
	itemEmptyTier := MaterialItem{
		MaterialID: "mat-empty-tier",
		TrustLevel: "task_evidence",
		BodyText:   strings.Repeat("В", 200), // 400 bytes
	}
	resEmpty := ApplyLayeredBudget(1000, "", nil, []MaterialItem{itemEmptyTier}, nil, nil)
	if len(resEmpty.L1) != 1 || !resEmpty.L1[0].Truncated || resEmpty.L1[0].Tier != "l2" || !utf8.ValidString(resEmpty.L1[0].BodyText) || len(resEmpty.L1[0].BodyText) > 200 {
		t.Fatalf("expected default Tier=l2 on empty-tier truncation, got %+v", resEmpty.L1)
	}
}

func TestLayeredBudgetMonotonicL0NeverUpgradesToL1(t *testing.T) {
	// L0 item with shorter Overview than Abstract must never upgrade to l1.
	abstractFits := strings.Repeat("a", 120)
	l0FitsAbstract := MaterialItem{
		MaterialID: "l0-fit-abs",
		TrustLevel: "task_evidence",
		Tier:       "l0",
		BodyText:   strings.Repeat("b", 300),
		Overview:   strings.Repeat("o", 90),
		Abstract:   abstractFits,
	}
	// total=1000 -> L0 budget = 150 bytes.
	resFit := ApplyLayeredBudget(1000, "", []MaterialItem{l0FitsAbstract}, nil, nil, nil)
	if len(resFit.L0) != 1 || resFit.L0[0].Tier != "l0" || resFit.L0[0].BodyText != abstractFits || resFit.L0[0].Truncated {
		t.Fatalf("expected l0 item to keep Tier=l0 using Abstract, got %+v", resFit.L0)
	}

	// L0 item with no Abstract and oversized BodyText must truncate BodyText at l0, not upgrade to Overview l1.
	l0NoAbstract := MaterialItem{
		MaterialID: "l0-no-abs",
		TrustLevel: "task_evidence",
		Tier:       "l0",
		BodyText:   strings.Repeat("Ж", 150), // 300 bytes
		Overview:   strings.Repeat("О", 120), // 240 bytes
	}
	resTrunc := ApplyLayeredBudget(1000, "", []MaterialItem{l0NoAbstract}, nil, nil, nil)
	if len(resTrunc.L0) != 1 || resTrunc.L0[0].Tier != "l0" || !resTrunc.L0[0].Truncated || !utf8.ValidString(resTrunc.L0[0].BodyText) || len(resTrunc.L0[0].BodyText) > 150 {
		t.Fatalf("expected l0 item without Abstract to stay Tier=l0 via truncated BodyText, got %+v", resTrunc.L0)
	}
}

func TestLayeredBudgetSkipsWhenRemainingBelow128(t *testing.T) {
	item := MaterialItem{
		MaterialID: "mat-skip",
		TrustLevel: "canonical",
		Tier:       "l2",
		BodyText:   strings.Repeat("b", 150),
		Overview:   strings.Repeat("o", 150),
		Abstract:   strings.Repeat("a", 150),
	}
	// total=500 -> L1 budget = 100 bytes (< 128).
	res := ApplyLayeredBudget(500, "", nil, []MaterialItem{item}, nil, nil)
	if len(res.L1) != 0 || res.UsedL1 != 0 {
		t.Fatalf("expected item skipped when remaining < 128, got len=%d used=%d", len(res.L1), res.UsedL1)
	}
}

func TestProjectScopedTargetURIsRejectsTraversalAndMalformed(t *testing.T) {
	mixed := ProjectScopedTargetURIs("payments", []string{
		"viking://resources/projects/payments/../other/secret.md",
		"viking://resources/projects/payments/%2e%2e/other/secret.md",
		"viking://resources/projects/payments/a\\b",
		"viking://resources/projects/payments/./doc.md",
		"viking://resources/projects/payments//double.md",
		"viking://resources/projects/payments/ctrl\x07bell.md",
		"viking://resources/projects/payments/tab\tdoc.md",
		"viking://resources/projects/payments/del\x7fdoc.md",
		"viking://resources/projects/payments/trailtab.md\t",
		"viking://agent/memory/x",
		"viking://resources/projects/payments/repos/acme/api/specs/s1/",
		"viking://resources/projects/payments/repos/acme/api/specs/s1/",
	})
	if len(mixed) != 1 || mixed[0] != "viking://resources/projects/payments/repos/acme/api/specs/s1/" {
		t.Fatalf("expected only validated project URI, got %+v", mixed)
	}

	onlyBad := ProjectScopedTargetURIs("payments", []string{
		"viking://resources/projects/payments/../other/secret.md",
		"viking://resources/projects/payments/%2e%2e/other/secret.md",
		"viking://resources/projects/payments/a\\b",
		"viking://resources/projects/payments/ctrl\x07bell.md",
		"viking://resources/projects/payments/tab\tdoc.md",
	})
	if len(onlyBad) != 1 || onlyBad[0] != "viking://resources/projects/payments/" {
		t.Fatalf("expected safe fallback prefix, got %+v", onlyBad)
	}

	for _, badProjID := range []string{
		"../evil",
		"payments/other",
		"payments/a/b",
		"pay\x07ments",
		"pay\tments",
		"payments\t",
		"\npayments",
		"payments\r",
		"\tpayments",
	} {
		got := ProjectScopedTargetURIs(badProjID, []string{
			"viking://resources/projects/" + badProjID + "/secret.md",
		})
		if len(got) != 1 || got[0] != "viking://resources/projects/default/" {
			t.Fatalf("ProjectScopedTargetURIs(%q) = %+v, want default fallback prefix", badProjID, got)
		}
	}
}

func TestRepoMatchesProjectRejectsEmptyProjectIDMismatch(t *testing.T) {
	if repoMatchesProject(store.RepositoryRecord{RepoID: "org/payments", ProjectID: ""}, "proj-pay") {
		t.Fatalf("expected legacy empty-ProjectID repo org/payments to be rejected for proj-pay")
	}
	if !repoMatchesProject(store.RepositoryRecord{RepoID: "proj-pay/payments", ProjectID: ""}, "proj-pay") {
		t.Fatalf("expected empty-ProjectID repo matching namespace prefix proj-pay/ to be allowed")
	}
	if !repoMatchesProject(store.RepositoryRecord{RepoID: "org/payments", ProjectID: "proj-pay"}, "proj-pay") {
		t.Fatalf("expected explicit ProjectID=proj-pay to match proj-pay")
	}
	if repoMatchesProject(store.RepositoryRecord{RepoID: "org/payments", ProjectID: "org"}, "proj-pay") {
		t.Fatalf("expected mismatched explicit ProjectID=org to be rejected for proj-pay")
	}
}
