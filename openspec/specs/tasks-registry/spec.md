## ADDED Requirements

### Requirement: Deterministic Task Registry Generation from OpenSpec Scenarios
The `internal/openspec` package SHALL generate a deterministic `TaskRegistry` (`tasks.json`) from all `specs/*/spec.md` files in a change directory.

#### Scenario: Generate deterministic registry from capability specs
- **GIVEN** an OpenSpec change directory containing one or more `specs/<capability>/spec.md` files with `#### Scenario:` headings
- **WHEN** `GenerateTaskRegistryFromSpecs(changeDir)` is called
- **THEN** it MUST return a `TaskRegistry` with `ChangeSlug`, deterministic `SpecSHA256`, and ordered `Scenarios` initialized to status `pending`
- **AND** repeated calls on unchanged specs MUST produce identical `SpecSHA256` and scenario IDs

#### Scenario: Reject change directory without capability specs
- **GIVEN** a change directory with no `specs/*/spec.md` files
- **WHEN** `GenerateTaskRegistryFromSpecs(changeDir)` is called
- **THEN** it MUST return a non-nil error

### Requirement: Atomic Scenario Verification and Append-Only Progress Log
The `internal/openspec` package SHALL atomically update `tasks.json` and append a `ProgressEntry` line to `progress.jsonl` whenever a scenario verification is recorded.

#### Scenario: Record passing and failing scenario verifications
- **GIVEN** a change directory with an existing `tasks.json` containing a scenario in `pending` status
- **WHEN** `RecordScenarioVerification` is called with `passed=false` and then with `passed=true`
- **THEN** `tasks.json` MUST be atomically updated to `failing` and then `passing` with `LastVerifiedAt` and `EvidenceHash`
- **AND** `progress.jsonl` MUST contain two append-only JSON lines recording `pending -> failing` and `failing -> passing` transitions with `Actor`, `SessionID`, and `Timestamp`

#### Scenario: Reject unknown scenario ID during verification
- **GIVEN** a change directory with an existing `tasks.json`
- **WHEN** `RecordScenarioVerification` is called with a `scenarioID` not present in `tasks.json`
- **THEN** it MUST return a non-nil error without modifying `tasks.json` or `progress.jsonl`
