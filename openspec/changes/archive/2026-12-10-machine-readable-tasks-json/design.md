# Design: Machine-Readable `tasks.json` Registry and Append-Only `progress.jsonl`

## Data Model

### `tasks.json` (`TaskRegistry`)

```go
type TaskRegistry struct {
	ChangeSlug string         `json:"change_slug"`
	SpecSHA256 string         `json:"spec_sha256"`
	Scenarios  []ScenarioTask `json:"scenarios"`
}

type ScenarioTask struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	TestCmd        string `json:"test_cmd"`
	Status         string `json:"status"` // pending | failing | passing
	LastVerifiedAt string `json:"last_verified_at,omitempty"`
	EvidenceHash   string `json:"evidence_hash,omitempty"`
}
```

### `progress.jsonl` (`ProgressEntry`)

```go
type ProgressEntry struct {
	Timestamp  string `json:"timestamp"`
	Actor      string `json:"actor"`
	SessionID  string `json:"session_id"`
	ScenarioID string `json:"scenario_id"`
	FromStatus string `json:"from_status"`
	ToStatus   string `json:"to_status"`
	Note       string `json:"note,omitempty"`
}
```

## Deterministic Generation

`GenerateTaskRegistryFromSpecs(changeDir string)`:
1. Resolves `ChangeSlug` as `filepath.Base(filepath.Clean(changeDir))`.
2. Scans `<changeDir>/specs/<capability>/spec.md` in sorted capability order.
3. Computes `SpecSHA256` as SHA-256 over the sorted relative paths and raw contents of all discovered `spec.md` files.
4. Extracts every `#### Scenario: <Title>` line using `reScenario`, generating a deterministic `ID` (`<capability>/<slugified-title>` with numeric disambiguation if duplicate titles exist within the same capability).
5. Initializes each `ScenarioTask` with `Status: "pending"` and empty `TestCmd`, `LastVerifiedAt`, `EvidenceHash`.

## Atomic Update and Append-Only Audit Log

`RecordScenarioVerification(changeDir, scenarioID string, passed bool, evidenceHash, actor, sessionID string)`:
1. Reads existing `<changeDir>/tasks.json` (or returns an error if missing/invalid).
2. Finds the scenario matching `scenarioID` (returns an error if not found).
3. Computes `toStatus` (`"passing"` if `passed` is true, else `"failing"`), updates `Status`, `LastVerifiedAt` (RFC3339 UTC), and `EvidenceHash`.
4. Atomically writes updated `tasks.json` via temporary file in `changeDir` + `os.Rename`.
5. Appends a single JSON line (`ProgressEntry`) to `<changeDir>/progress.jsonl` using `os.O_CREATE|os.O_WRONLY|os.O_APPEND`.
