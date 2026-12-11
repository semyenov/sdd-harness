package contracts

import (
	"testing"
)

func TestAuditURLCollisionsCleanDataset(t *testing.T) {
	report := AuditURLCollisions(URLAuditInput{
		Repositories: []URLAuditRepository{
			{RepoID: "org-a/ledger", ProjectID: "payments", RepoSlug: "ledger"},
			{RepoID: "org-b/api", ProjectID: "payments", RepoSlug: "api"},
			{RepoID: "org-c/api", ProjectID: "billing", RepoSlug: "api"},
		},
		Tasks: []URLAuditTask{
			{ID: "t-1", ProjectKey: "payments", TicketKey: "SDD-101", PrimaryRepoID: "org-a/ledger"},
			{ID: "t-2", ProjectKey: "billing", TicketKey: "SDD-101", PrimaryRepoID: "org-c/api"},
		},
		Specs: []URLAuditSpec{
			{ID: "s-1", ProjectID: "payments", RepoID: "org-a/ledger", RepoName: "org-a/ledger", Slug: "ledger-api"},
			{ID: "s-2", ProjectID: "default", RepoID: "", RepoName: "", Slug: "global-policy"},
		},
		ADRs: []URLAuditADR{
			{ID: "a-1", ProjectID: "payments", Scope: ADRScopePlatform},
			{ID: "a-2", ProjectID: "payments", Scope: ADRScopeService, RepoName: "org-a/ledger"},
		},
	})
	if report.HasBlocking {
		t.Fatalf("expected HasBlocking=false, got findings: %+v", report.Findings)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("expected 0 findings, got %d: %+v", len(report.Findings), report.Findings)
	}
}

func TestAuditURLCollisionsDetectsAllCollisionTypes(t *testing.T) {
	report := AuditURLCollisions(URLAuditInput{
		Repositories: []URLAuditRepository{
			{RepoID: "inbox/svc", ProjectID: "inbox", RepoSlug: "svc"},
			{RepoID: "org-a/api", ProjectID: "pay", RepoSlug: ""},
			{RepoID: "org-b/api", ProjectID: "pay", RepoSlug: ""},
			{RepoID: "org-c/tasks", ProjectID: "pay", RepoSlug: ""},
		},
		Tasks: []URLAuditTask{
			{ID: "t-1", ProjectKey: "pay", TicketKey: "SDD-1"},
			{ID: "t-2", ProjectKey: "pay", TicketKey: "sdd-1"},
			{ID: "t-3", ProjectKey: "", TicketKey: "SDD-2", PrimaryRepoID: "org-a/api"},
		},
		Specs: []URLAuditSpec{
			{ID: "s-1", ProjectID: "pay", RepoID: "org-a/api", RepoName: "org-a/api", Slug: "bad..slug"},
			{ID: "s-2", ProjectID: "pay", RepoID: "missing/repo", RepoName: "missing/repo", Slug: "valid-slug"},
		},
		ADRs: []URLAuditADR{
			{ID: "a-1", ProjectID: "pay", Scope: ADRScopeService, RepoName: "unregistered/svc"},
		},
	})

	if !report.HasBlocking {
		t.Fatalf("expected HasBlocking=true")
	}
	wantCodes := []string{
		URLAuditCodeReservedProjectSegment,
		URLAuditCodeDuplicateProjectRepoSlug,
		URLAuditCodeReservedRepoSlug,
		URLAuditCodeDuplicateProjectTicketKeyCI,
		URLAuditCodeMissingTaskProjectKey,
		URLAuditCodeInvalidSpecSlug,
		URLAuditCodeOrphanRepoReference,
	}
	for _, code := range wantCodes {
		if report.Counts[code] == 0 {
			t.Errorf("expected finding code %q to be reported, counts=%+v, findings=%+v", code, report.Counts, report.Findings)
		}
	}
	// Verify deterministic ordering by running twice.
	report2 := AuditURLCollisions(URLAuditInput{
		Repositories: []URLAuditRepository{
			{RepoID: "org-c/tasks", ProjectID: "pay", RepoSlug: ""},
			{RepoID: "org-b/api", ProjectID: "pay", RepoSlug: ""},
			{RepoID: "org-a/api", ProjectID: "pay", RepoSlug: ""},
			{RepoID: "inbox/svc", ProjectID: "inbox", RepoSlug: "svc"},
		},
		Tasks: []URLAuditTask{
			{ID: "t-3", ProjectKey: "", TicketKey: "SDD-2", PrimaryRepoID: "org-a/api"},
			{ID: "t-2", ProjectKey: "pay", TicketKey: "sdd-1"},
			{ID: "t-1", ProjectKey: "pay", TicketKey: "SDD-1"},
		},
		Specs: []URLAuditSpec{
			{ID: "s-2", ProjectID: "pay", RepoID: "missing/repo", RepoName: "missing/repo", Slug: "valid-slug"},
			{ID: "s-1", ProjectID: "pay", RepoID: "org-a/api", RepoName: "org-a/api", Slug: "bad..slug"},
		},
		ADRs: []URLAuditADR{
			{ID: "a-1", ProjectID: "pay", Scope: ADRScopeService, RepoName: "unregistered/svc"},
		},
	})
	if len(report.Findings) != len(report2.Findings) {
		t.Fatalf("finding count mismatch across input orders: %d vs %d", len(report.Findings), len(report2.Findings))
	}
	for i := range report.Findings {
		if report.Findings[i] != report2.Findings[i] {
			t.Fatalf("non-deterministic finding at index %d: %+v vs %+v", i, report.Findings[i], report2.Findings[i])
		}
	}
}
