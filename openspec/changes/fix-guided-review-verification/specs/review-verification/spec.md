# Capability: review-verification

Fix-guided verification filtering in `internal/contracts` ensures that `critical` and `high` findings from `Blind Hunter` and `Edge Case Hunter` only block merges when backed by a verified counterfactual test, while unverified high-severity findings are downgraded to advisory status.

## ADDED Requirements

### Requirement: Verified critical and high findings remain blocking

`ApplyFixGuidedVerificationFilter` MUST mark `critical` and `high` findings as `verified` and count them in `BlockingCount` and `VerifiedCount` when `Verified` is `true` and `CounterfactualTest` is non-empty.

#### Scenario: Verified critical finding with counterfactual test remains blocking
- **GIVEN** a `ReviewFinding` from `Blind Hunter` with `Severity: "critical"`, `Verified: true`, and a non-empty `CounterfactualTest`
- **WHEN** `ApplyFixGuidedVerificationFilter` is called
- **THEN** the returned finding has `VerificationStatus` equal to `"verified"`, `BlockingCount` is `1`, `VerifiedCount` is `1`, and `DowngradedCount` is `0`

#### Scenario: Verified high finding with counterfactual test remains blocking
- **GIVEN** a `ReviewFinding` from `Edge Case Hunter` with `Severity: "high"`, `Verified: true`, and a non-empty `CounterfactualTest`
- **WHEN** `ApplyFixGuidedVerificationFilter` is called
- **THEN** the returned finding has `VerificationStatus` equal to `"verified"`, `BlockingCount` is `1`, `VerifiedCount` is `1`, and `DowngradedCount` is `0`

### Requirement: Unverified critical and high findings are downgraded to advisory

`ApplyFixGuidedVerificationFilter` MUST downgrade `critical` and `high` findings to `unverified_advisory` and increment `DowngradedCount` without incrementing `BlockingCount` whenever `Verified` is `false` or `CounterfactualTest` is empty or whitespace-only.

#### Scenario: Unverified critical finding is downgraded
- **GIVEN** a `ReviewFinding` with `Severity: "critical"`, `Verified: false`, and a non-empty `CounterfactualTest`
- **WHEN** `ApplyFixGuidedVerificationFilter` is called
- **THEN** the returned finding has `VerificationStatus` equal to `"unverified_advisory"`, `BlockingCount` is `0`, `VerifiedCount` is `0`, and `DowngradedCount` is `1`

#### Scenario: High finding without counterfactual test is downgraded even if Verified is true
- **GIVEN** a `ReviewFinding` with `Severity: "high"`, `Verified: true`, and an empty or whitespace-only `CounterfactualTest`
- **WHEN** `ApplyFixGuidedVerificationFilter` is called
- **THEN** the returned finding has `VerificationStatus` equal to `"unverified_advisory"`, `BlockingCount` is `0`, `VerifiedCount` is `0`, and `DowngradedCount` is `1`

### Requirement: Medium and low findings pass through without verification requirement

`ApplyFixGuidedVerificationFilter` MUST mark `medium` and `low` findings as `not_required` and MUST NOT count them as blocking, verified, or downgraded.

#### Scenario: Medium and low findings receive not_required status
- **GIVEN** `ReviewFinding` entries with `Severity: "medium"` and `Severity: "low"`
- **WHEN** `ApplyFixGuidedVerificationFilter` is called
- **THEN** both returned findings have `VerificationStatus` equal to `"not_required"`, and `BlockingCount`, `VerifiedCount`, and `DowngradedCount` are all `0`
