package contracts

import "strings"

// ReviewSeverity represents the severity level of an adversarial review finding.
type ReviewSeverity string

const (
	ReviewSeverityCritical ReviewSeverity = "critical"
	ReviewSeverityHigh     ReviewSeverity = "high"
	ReviewSeverityMedium   ReviewSeverity = "medium"
	ReviewSeverityLow      ReviewSeverity = "low"
)

// VerificationStatus represents the outcome of fix-guided verification filtering.
type VerificationStatus string

const (
	VerificationStatusVerified           VerificationStatus = "verified"
	VerificationStatusUnverifiedAdvisory VerificationStatus = "unverified_advisory"
	VerificationStatusNotRequired        VerificationStatus = "not_required"
)

// ReviewFinding is a finding emitted by an adversarial reviewer such as
// Blind Hunter or Edge Case Hunter.
type ReviewFinding struct {
	ID                 string             `json:"id"`
	Reviewer           string             `json:"reviewer"`
	Severity           ReviewSeverity     `json:"severity"`
	File               string             `json:"file,omitempty"`
	Line               int                `json:"line,omitempty"`
	Message            string             `json:"message"`
	CounterfactualTest string             `json:"counterfactual_test,omitempty"`
	Verified           bool               `json:"verified"`
	VerificationStatus VerificationStatus `json:"verification_status"`
}

// VerificationFilterReport summarizes the results of ApplyFixGuidedVerificationFilter.
type VerificationFilterReport struct {
	BlockingCount   int             `json:"blocking_count"`
	VerifiedCount   int             `json:"verified_count"`
	DowngradedCount int             `json:"downgraded_count"`
	Findings        []ReviewFinding `json:"findings"`
}

// ApplyFixGuidedVerificationFilter applies the fix-guided verification gate to
// Blind Hunter and Edge Case Hunter findings:
//   - critical and high findings remain blocking (status "verified") only when
//     Verified is true and CounterfactualTest is non-empty; otherwise they are
//     downgraded to "unverified_advisory" and do not block merge.
//   - medium and low findings receive status "not_required" and pass through
//     without downgrading.
func ApplyFixGuidedVerificationFilter(findings []ReviewFinding) VerificationFilterReport {
	report := VerificationFilterReport{
		Findings: make([]ReviewFinding, 0, len(findings)),
	}

	for _, f := range findings {
		out := f
		severity := ReviewSeverity(strings.ToLower(strings.TrimSpace(string(f.Severity))))
		switch severity {
		case ReviewSeverityCritical, ReviewSeverityHigh:
			if f.Verified && strings.TrimSpace(f.CounterfactualTest) != "" {
				out.VerificationStatus = VerificationStatusVerified
				report.BlockingCount++
				report.VerifiedCount++
			} else {
				out.VerificationStatus = VerificationStatusUnverifiedAdvisory
				report.DowngradedCount++
			}
		case ReviewSeverityMedium, ReviewSeverityLow:
			out.VerificationStatus = VerificationStatusNotRequired
		default:
			out.VerificationStatus = VerificationStatusNotRequired
		}
		report.Findings = append(report.Findings, out)
	}

	return report
}
