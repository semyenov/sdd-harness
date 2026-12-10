package contracts

import "testing"

func TestApplyFixGuidedVerificationFilter_VerifiedCriticalAndHighRemainBlocking(t *testing.T) {
	input := []ReviewFinding{
		{
			ID:                 "F-1",
			Reviewer:           "Blind Hunter",
			Severity:           ReviewSeverityCritical,
			File:               "internal/auth/token.go",
			Line:               42,
			Message:            "expired token accepted when clock skew is negative",
			CounterfactualTest: "TestTokenRejectsNegativeSkew",
			Verified:           true,
		},
		{
			ID:                 "F-2",
			Reviewer:           "Edge Case Hunter",
			Severity:           ReviewSeverityHigh,
			File:               "internal/store/tx.go",
			Line:               88,
			Message:            "nil pointer dereference on empty batch",
			CounterfactualTest: "TestBatchEmptyReturnsError",
			Verified:           true,
		},
	}

	report := ApplyFixGuidedVerificationFilter(input)

	if report.BlockingCount != 2 {
		t.Fatalf("BlockingCount = %d, want 2", report.BlockingCount)
	}
	if report.VerifiedCount != 2 {
		t.Fatalf("VerifiedCount = %d, want 2", report.VerifiedCount)
	}
	if report.DowngradedCount != 0 {
		t.Fatalf("DowngradedCount = %d, want 0", report.DowngradedCount)
	}
	if len(report.Findings) != 2 {
		t.Fatalf("len(Findings) = %d, want 2", len(report.Findings))
	}
	for i, f := range report.Findings {
		if f.VerificationStatus != VerificationStatusVerified {
			t.Errorf("Findings[%d].VerificationStatus = %q, want %q", i, f.VerificationStatus, VerificationStatusVerified)
		}
	}
}

func TestApplyFixGuidedVerificationFilter_UnverifiedOrMissingCounterfactualDowngraded(t *testing.T) {
	input := []ReviewFinding{
		{
			ID:                 "F-3",
			Reviewer:           "Blind Hunter",
			Severity:           ReviewSeverityCritical,
			Message:            "suspected race condition",
			CounterfactualTest: "TestRaceRepro",
			Verified:           false,
		},
		{
			ID:                 "F-4",
			Reviewer:           "Edge Case Hunter",
			Severity:           ReviewSeverityHigh,
			Message:            "claimed overflow without repro test",
			CounterfactualTest: "   ",
			Verified:           true,
		},
		{
			ID:       "F-5",
			Reviewer: "Blind Hunter",
			Severity: ReviewSeverityHigh,
			Message:  "unverified speculative issue",
			Verified: false,
		},
	}

	report := ApplyFixGuidedVerificationFilter(input)

	if report.BlockingCount != 0 {
		t.Fatalf("BlockingCount = %d, want 0", report.BlockingCount)
	}
	if report.VerifiedCount != 0 {
		t.Fatalf("VerifiedCount = %d, want 0", report.VerifiedCount)
	}
	if report.DowngradedCount != 3 {
		t.Fatalf("DowngradedCount = %d, want 3", report.DowngradedCount)
	}
	for i, f := range report.Findings {
		if f.VerificationStatus != VerificationStatusUnverifiedAdvisory {
			t.Errorf("Findings[%d].VerificationStatus = %q, want %q", i, f.VerificationStatus, VerificationStatusUnverifiedAdvisory)
		}
	}
}

func TestApplyFixGuidedVerificationFilter_MediumAndLowNotRequired(t *testing.T) {
	input := []ReviewFinding{
		{
			ID:       "F-6",
			Reviewer: "Blind Hunter",
			Severity: ReviewSeverityMedium,
			Message:  "missing comment on exported helper",
			Verified: false,
		},
		{
			ID:       "F-7",
			Reviewer: "Edge Case Hunter",
			Severity: ReviewSeverityLow,
			Message:  "minor naming inconsistency",
			Verified: false,
		},
	}

	report := ApplyFixGuidedVerificationFilter(input)

	if report.BlockingCount != 0 {
		t.Fatalf("BlockingCount = %d, want 0", report.BlockingCount)
	}
	if report.VerifiedCount != 0 {
		t.Fatalf("VerifiedCount = %d, want 0", report.VerifiedCount)
	}
	if report.DowngradedCount != 0 {
		t.Fatalf("DowngradedCount = %d, want 0", report.DowngradedCount)
	}
	for i, f := range report.Findings {
		if f.VerificationStatus != VerificationStatusNotRequired {
			t.Errorf("Findings[%d].VerificationStatus = %q, want %q", i, f.VerificationStatus, VerificationStatusNotRequired)
		}
	}
}

func TestApplyFixGuidedVerificationFilter_MixedBatchAndImmutability(t *testing.T) {
	input := []ReviewFinding{
		{
			ID:                 "F-10",
			Reviewer:           "Blind Hunter",
			Severity:           " CRITICAL ",
			Message:            "verified critical",
			CounterfactualTest: "TestCriticalRepro",
			Verified:           true,
		},
		{
			ID:       "F-11",
			Reviewer: "Edge Case Hunter",
			Severity: "High",
			Message:  "unverified high",
			Verified: false,
		},
		{
			ID:       "F-12",
			Reviewer: "Blind Hunter",
			Severity: ReviewSeverityMedium,
			Message:  "medium note",
		},
	}

	report := ApplyFixGuidedVerificationFilter(input)

	if report.BlockingCount != 1 || report.VerifiedCount != 1 || report.DowngradedCount != 1 {
		t.Fatalf("unexpected counts: blocking=%d verified=%d downgraded=%d",
			report.BlockingCount, report.VerifiedCount, report.DowngradedCount)
	}
	if input[0].VerificationStatus != "" || input[1].VerificationStatus != "" || input[2].VerificationStatus != "" {
		t.Fatalf("input slice was mutated: %+v", input)
	}
	if report.Findings[0].ID != "F-10" || report.Findings[1].ID != "F-11" || report.Findings[2].ID != "F-12" {
		t.Fatalf("finding order was not preserved: %+v", report.Findings)
	}
}

func TestApplyFixGuidedVerificationFilter_EmptyInput(t *testing.T) {
	report := ApplyFixGuidedVerificationFilter(nil)
	if report.BlockingCount != 0 || report.VerifiedCount != 0 || report.DowngradedCount != 0 {
		t.Fatalf("expected zero counts for nil input, got %+v", report)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("expected empty findings, got %d", len(report.Findings))
	}
}
