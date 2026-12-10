# Proposal: Fix-Guided Verification Filter (SDD-51)

## Problem

Adversarial reviewers (`Blind Hunter` and `Edge Case Hunter`) can occasionally emit speculative `critical` or `high` findings that are not backed by a reproducible failure. Allowing unverified high-severity findings to block merges causes alert fatigue and unnecessary rework, while silently dropping them loses useful advisory signal.

## Proposed Solution

Introduce a deterministic Fix-Guided Verification Filter in `internal/contracts/review_verify_filter.go`:
- Define `ReviewFinding` with `ID`, `Reviewer`, `Severity` (`critical|high|medium|low`), `File`, `Line`, `Message`, `CounterfactualTest`, `Verified`, and `VerificationStatus` (`verified|unverified_advisory|not_required`).
- Define `VerificationFilterReport` with `BlockingCount`, `VerifiedCount`, `DowngradedCount`, and `Findings`.
- Implement `ApplyFixGuidedVerificationFilter(findings []ReviewFinding) VerificationFilterReport`:
  - `critical` and `high` findings remain blocking with status `verified` only when `Verified == true` and `CounterfactualTest` is non-empty.
  - Unverified `critical` and `high` findings (or those missing a `CounterfactualTest`) are downgraded to `unverified_advisory`, do not block merge, and are counted in `DowngradedCount`.
  - `medium` and `low` findings are marked `not_required` and pass through without downgrading or blocking.

## Scope

- `openspec/changes/fix-guided-review-verification/`
- `internal/contracts/review_verify_filter.go`
- `internal/contracts/review_verify_filter_test.go`
