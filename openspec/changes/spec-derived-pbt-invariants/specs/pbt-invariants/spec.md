# Spec-Derived PBT Invariants Specification

## ADDED Requirements

### Requirement: Parse optional Invariant blocks from OpenSpec markdown

`ParseSpecInvariants` SHALL parse optional `#### Invariant: <title>` blocks from OpenSpec markdown, extracting `FORALL` and `HOLDS` clauses as well as free-form property descriptions, while ignoring headings inside fenced code blocks.

#### Scenario: Parsing FORALL and HOLDS invariant block
- GIVEN an OpenSpec markdown document containing a `#### Invariant: Round-trip serialization` block with `- FORALL valid payloads` and `- HOLDS decode(encode(p)) == p`
- WHEN `ParseSpecInvariants` is called on the markdown
- THEN it returns one `SpecInvariant` with `Title` equal to `Round-trip serialization`, `ForAll` equal to `valid payloads`, and `Holds` equal to `decode(encode(p)) == p`

#### Scenario: Parsing free-form invariant description and ignoring fenced code blocks
- GIVEN an OpenSpec markdown document containing a `#### Invariant: Monotonic sequence` block with a prose description and a fenced code block containing `#### Invariant: Fake example`
- WHEN `ParseSpecInvariants` is called on the markdown
- THEN it returns only `Monotonic sequence` with its `Description` populated
- AND the heading inside the fenced code block is ignored

### Requirement: Check invariant test coverage via Go AST

`CheckInvariantTestCoverage` SHALL scan `*_test.go` files under `testDir` using `go/ast` for top-level `Fuzz*` and `TestProperty*` functions and report which declared `SpecInvariant` items are covered or uncovered.

#### Scenario: Matching Fuzz and TestProperty functions mark invariants as covered
- GIVEN two declared invariants `Round-trip serialization` and `Monotonic sequence` and a test directory containing `FuzzRoundTripSerialization` and `TestPropertyMonotonicSequence`
- WHEN `CheckInvariantTestCoverage` is called
- THEN the report has `Total` equal to 2, `Covered` equal to 2, and `Uncovered` equal to 0
- AND each item records the matched function name and file path

#### Scenario: Missing fuzz or property tests mark invariants as uncovered
- GIVEN a declared invariant `Idempotent normalization` and a test directory containing only `TestUnitNormalization`
- WHEN `CheckInvariantTestCoverage` is called
- THEN the report has `Total` equal to 1, `Covered` equal to 0, and `Uncovered` equal to 1
- AND the item for `Idempotent normalization` has `Covered` equal to false
