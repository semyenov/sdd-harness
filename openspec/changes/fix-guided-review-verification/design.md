# Design: Fix-Guided Verification Filter

## Data Structures

```go
type ReviewSeverity string

const (
	ReviewSeverityCritical ReviewSeverity = "critical"
	ReviewSeverityHigh     ReviewSeverity = "high"
	ReviewSeverityMedium   ReviewSeverity = "medium"
	ReviewSeverityLow      ReviewSeverity = "low"
)

type VerificationStatus string

const (
	VerificationStatusVerified           VerificationStatus = "verified"
	VerificationStatusUnverifiedAdvisory VerificationStatus = "unverified_advisory"
	VerificationStatusNotRequired        VerificationStatus = "not_required"
)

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

type VerificationFilterReport struct {
	BlockingCount   int             `json:"blocking_count"`
	VerifiedCount   int             `json:"verified_count"`
	DowngradedCount int             `json:"downgraded_count"`
	Findings        []ReviewFinding `json:"findings"`
}
```

## Filtering Invariants

1. **Immutability**: `ApplyFixGuidedVerificationFilter` allocates a new `Findings` slice and never mutates the caller's input slice.
2. **High-Severity Gate (`critical`, `high`)**:
   - Severity is matched case-insensitively after trimming whitespace.
   - If `Verified == true` and `strings.TrimSpace(CounterfactualTest) != ""`, the finding receives `VerificationStatus = "verified"` and increments both `BlockingCount` and `VerifiedCount`.
   - Otherwise, the finding is downgraded to `VerificationStatus = "unverified_advisory"`, increments `DowngradedCount`, and does not increment `BlockingCount`.
3. **Non-Blocking Severities (`medium`, `low`)**:
   - Receive `VerificationStatus = "not_required"` and pass through without incrementing `BlockingCount`, `VerifiedCount`, or `DowngradedCount`.
4. **Order Preservation**: Output `Findings` preserve the exact input order.
