# Capability: blind-review

Information isolation for adversarial "Blind Hunter" reviews in `internal/contracts` ensures that executor notes and agent chain-of-thought are stripped before review and that each sanitized bundle carries a deterministic SHA-256 audit digest.

## ADDED Requirements

### Requirement: Blind review bundle strips executor notes and agent chain-of-thought

`BuildBlindReviewBundle` MUST exclude `ExecutorNotes` and `AgentCoT` from the returned `BlindReviewBundle` and record `"executor_notes"` and/or `"agent_cot"` in `StrippedFields` whenever those inputs are non-empty.

#### Scenario: Executor notes and agent CoT are stripped and recorded
- **GIVEN** a `BlindReviewInput` with non-empty `SpecMarkdown`, `GitDiff`, `ExecutorNotes`, and `AgentCoT`
- **WHEN** `BuildBlindReviewBundle(in)` is called
- **THEN** it returns a `BlindReviewBundle` whose JSON serialization contains neither the `ExecutorNotes` nor `AgentCoT` content, and `StrippedFields` equals `["executor_notes", "agent_cot"]`

#### Scenario: Clean input without executor notes or CoT has empty StrippedFields
- **GIVEN** a `BlindReviewInput` with non-empty `SpecMarkdown` and `GitDiff`, and empty `ExecutorNotes` and `AgentCoT`
- **WHEN** `BuildBlindReviewBundle(in)` is called
- **THEN** it returns a `BlindReviewBundle` with an empty `StrippedFields` slice

### Requirement: Blind review bundle requires non-empty spec and git diff

`BuildBlindReviewBundle` MUST reject inputs with empty or whitespace-only `SpecMarkdown` (`ErrEmptySpecMarkdown`), empty or whitespace-only `GitDiff` (`ErrEmptyGitDiff`), or a malformed `SpecSHA256` (`ErrInvalidSpecSHA256`).

#### Scenario: Empty SpecMarkdown is rejected
- **GIVEN** a `BlindReviewInput` with empty or whitespace-only `SpecMarkdown` and non-empty `GitDiff`
- **WHEN** `BuildBlindReviewBundle(in)` is called
- **THEN** it returns an error wrapping `ErrEmptySpecMarkdown`

#### Scenario: Empty GitDiff is rejected
- **GIVEN** a `BlindReviewInput` with non-empty `SpecMarkdown` and empty or whitespace-only `GitDiff`
- **WHEN** `BuildBlindReviewBundle(in)` is called
- **THEN** it returns an error wrapping `ErrEmptyGitDiff`

### Requirement: Blind review bundle produces a deterministic audit SHA-256

`BuildBlindReviewBundle` MUST compute a deterministic 64-character lowercase hex `BundleSHA256` over the sanitized review payload (`SpecMarkdown`, `SpecSHA256`, `GitDiff`, and normalized `ChangedFiles`), independent of `ChangedFiles` input order or stripped `ExecutorNotes`/`AgentCoT` content.

#### Scenario: Identical sanitized content produces identical BundleSHA256
- **GIVEN** two `BlindReviewInput` values with identical `SpecMarkdown` and `GitDiff`, the same `ChangedFiles` in different orders, and different `ExecutorNotes` and `AgentCoT` values
- **WHEN** `BuildBlindReviewBundle` is called on both inputs
- **THEN** both returned `BlindReviewBundle` values have the exact same 64-character hex `BundleSHA256`
