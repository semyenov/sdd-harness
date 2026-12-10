# Proposal: Blind Hunter Isolation Bundle (SDD-49)

## Problem

Adversarial reviewers ("Blind Hunter") must evaluate an implementation strictly against the approved specification and the resulting git diff. If an executor's self-rationale (`ExecutorNotes`) or chain-of-thought (`AgentCoT`) leaks into the review input, the reviewer suffers from confirmation bias and sycophancy, degrading defect detection.

## Proposed Solution

Introduce a typed contract and builder in `internal/contracts/blind_review_bundle.go`:
- `BlindReviewInput` accepts `SpecMarkdown`, `SpecSHA256`, `GitDiff`, `ChangedFiles`, plus optional `ExecutorNotes` and `AgentCoT` fields that may be present in upstream pipeline payloads.
- `BlindReviewBundle` contains only the sanitized review artifacts (`SpecMarkdown`, `SpecSHA256`, `GitDiff`, `ChangedFiles`), an audit list of `StrippedFields`, and a deterministic `BundleSHA256`.
- `BuildBlindReviewBundle(in BlindReviewInput) (BlindReviewBundle, error)` enforces non-empty `SpecMarkdown` and `GitDiff`, unconditionally strips `ExecutorNotes` and `AgentCoT` (recording their field names in `StrippedFields` when present), normalizes `ChangedFiles`, and computes a deterministic `BundleSHA256` over the sanitized payload.

## Scope

- `openspec/changes/blind-hunter-isolation-bundle/`
- `internal/contracts/blind_review_bundle.go`
- `internal/contracts/blind_review_bundle_test.go`
