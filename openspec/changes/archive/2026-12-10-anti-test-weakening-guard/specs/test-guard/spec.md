# Test Guard Specification

## ADDED Requirements

### Requirement: Detect newly skipped Go tests

`CheckTestWeakening` SHALL compare Go AST of a `*_test.go` file before and after edits and emit a `test_skipped` finding when an existing `Test*` function gains new `Skip`, `Skipf`, or `SkipNow` calls.

#### Scenario: Adding t.Skip to an existing test emits test_skipped
- GIVEN a `*_test.go` file with an existing `TestParse` function containing no `Skip` calls
- WHEN `t.Skip("flaky")` is added to `TestParse` and `CheckTestWeakening` is called
- THEN the returned findings include `test_skipped` for `TestParse`

#### Scenario: Preserving an existing t.Skip does not emit test_skipped
- GIVEN a `*_test.go` file with an existing `TestIntegration` function that already contains `t.Skip("requires docker")`
- WHEN unrelated lines in `TestIntegration` are refactored without adding new `Skip` calls
- THEN `CheckTestWeakening` does not emit `test_skipped` for `TestIntegration`

### Requirement: Detect deleted Go tests

`CheckTestWeakening` SHALL emit a `test_deleted` finding for every top-level `Test*` function present in `beforeSrc` that is absent in `afterSrc`.

#### Scenario: Removing an existing Test function emits test_deleted
- GIVEN a `*_test.go` file containing `TestAlpha` and `TestBeta`
- WHEN `TestBeta` is removed from `afterSrc` and `CheckTestWeakening` is called
- THEN the returned findings include `test_deleted` for `TestBeta`
- AND no finding is emitted for `TestAlpha`

### Requirement: Detect sharp assertion reduction in existing Go tests

`CheckTestWeakening` SHALL count assertion calls (`Fatal`, `Fatalf`, `Error`, `Errorf`, `Fail`, `FailNow`, `assert.*`, `require.*`) in each existing `Test*` function and emit `assertions_reduced` when assertions drop to zero or decrease by at least 50 percent.

#### Scenario: Sharp reduction of assertions emits assertions_reduced
- GIVEN a `*_test.go` file with `TestValidate` containing 4 assertion calls
- WHEN `TestValidate` is edited to keep only 1 assertion call and `CheckTestWeakening` is called
- THEN the returned findings include `assertions_reduced` for `TestValidate` with `BeforeAssertions` equal to 4 and `AfterAssertions` equal to 1

#### Scenario: Non-weakening refactoring produces no findings
- GIVEN a `*_test.go` file with `TestValidate` containing 3 assertion calls
- WHEN `TestValidate` is refactored while preserving all 3 assertions and adding a new test `TestExtra`
- THEN `CheckTestWeakening` returns no findings
