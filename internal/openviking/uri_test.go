package openviking

import "testing"

func TestUnifiedProjectURIs(t *testing.T) {
	if got := ProjectPlatformURI("Payments", "arch/overview.md"); got != "viking://resources/projects/payments/platform/arch/overview.md" {
		t.Fatalf("ProjectPlatformURI = %q", got)
	}
	if got := ProjectRepoSpecURI("payments", "acme/payments-api", "checkout-flow", "spec.md"); got != "viking://resources/projects/payments/repos/acme/payments-api/specs/checkout-flow/spec.md" {
		t.Fatalf("ProjectRepoSpecURI = %q", got)
	}
	if got := ProjectRepoDocsURI("payments", "acme/payments-api", "runbook.md"); got != "viking://resources/projects/payments/repos/acme/payments-api/docs/runbook.md" {
		t.Fatalf("ProjectRepoDocsURI = %q", got)
	}
	if got := ProjectExternalURI("payments", "confluence", "page-123.md"); got != "viking://resources/projects/payments/external/confluence/page-123.md" {
		t.Fatalf("ProjectExternalURI = %q", got)
	}
}

func TestExtractRepoFromPathAndProvenance(t *testing.T) {
	if got := ExtractRepoFromPath("viking://resources/projects/payments/repos/acme/payments-api/docs/runbook.md"); got != "acme/payments-api" {
		t.Fatalf("ExtractRepoFromPath unified = %q, want acme/payments-api", got)
	}
	if got := ExtractRepoFromPath("viking://resources/repos/solo-repo/specs/auth/spec.md"); got != "solo-repo" {
		t.Fatalf("ExtractRepoFromPath solo = %q, want solo-repo", got)
	}

	prov := map[string]string{"repo": "acme/payments-api"}
	if got := NormalizeProvenanceRepo(prov); got != "acme/payments-api" {
		t.Fatalf("NormalizeProvenanceRepo = %q", got)
	}
	if prov["repo_id"] != "acme/payments-api" || prov["repo"] != "acme/payments-api" {
		t.Fatalf("expected both repo and repo_id to be normalized, got %+v", prov)
	}
}
