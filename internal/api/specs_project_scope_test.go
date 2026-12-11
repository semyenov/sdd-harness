package api

import (
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestSpecsProjectScope(t *testing.T) {
	repos := []store.RepositoryRecord{
		{RepoID: "semyenov/sdd-harness", ProjectID: "semyenov"},
		{RepoID: "riskint/ri-adapter-bki-formats", ProjectID: "riskint"},
		{RepoID: "riskint/architecture", ProjectID: "riskint"},
	}
	allSpecs := []store.SpecRecord{
		{Slug: "action-pages", RepoName: "semyenov/sdd-harness"},
		{Slug: "context-pack", RepoName: "semyenov/sdd-harness"},
		{Slug: "bki-contract", RepoName: "riskint/ri-adapter-bki-formats"},
		{Slug: "legacy-empty", RepoName: ""},
	}

	gotSemyenov := filterSpecsByProjectScope(allSpecs, repos, "semyenov")
	if len(gotSemyenov) != 2 {
		t.Fatalf("expected 2 specs for project semyenov, got %d (%+v)", len(gotSemyenov), gotSemyenov)
	}
	for _, s := range gotSemyenov {
		if s.RepoName != "semyenov/sdd-harness" {
			t.Fatalf("unexpected spec repo %q for project semyenov", s.RepoName)
		}
	}

	gotRiskint := filterSpecsByProjectScope(allSpecs, repos, "riskint")
	if len(gotRiskint) != 1 || gotRiskint[0].Slug != "bki-contract" {
		t.Fatalf("expected 1 spec (bki-contract) for project riskint, got %+v", gotRiskint)
	}
}
