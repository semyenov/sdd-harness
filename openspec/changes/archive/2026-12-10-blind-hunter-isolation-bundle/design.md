# Design: Blind Hunter Isolation Bundle

## Data Structures

```go
type BlindReviewInput struct {
	SpecMarkdown  string   `json:"spec_markdown"`
	SpecSHA256    string   `json:"spec_sha256,omitempty"`
	GitDiff       string   `json:"git_diff"`
	ChangedFiles  []string `json:"changed_files,omitempty"`
	ExecutorNotes string   `json:"executor_notes,omitempty"`
	AgentCoT      string   `json:"agent_cot,omitempty"`
}

type BlindReviewBundle struct {
	SpecMarkdown   string   `json:"spec_markdown"`
	SpecSHA256     string   `json:"spec_sha256"`
	GitDiff        string   `json:"git_diff"`
	ChangedFiles   []string `json:"changed_files,omitempty"`
	StrippedFields []string `json:"stripped_fields,omitempty"`
	BundleSHA256   string   `json:"bundle_sha256"`
}
```

## Isolation & Determinism Invariants

1. **Structural Isolation**: `BlindReviewBundle` has no `ExecutorNotes` or `AgentCoT` fields. Serializing a `BlindReviewBundle` to JSON can never emit executor notes or chain-of-thought.
2. **Auditability of Stripping**: When `strings.TrimSpace(in.ExecutorNotes) != ""`, `"executor_notes"` is appended to `StrippedFields`. When `strings.TrimSpace(in.AgentCoT) != ""`, `"agent_cot"` is appended to `StrippedFields`. The order is deterministic (`["executor_notes", "agent_cot"]`).
3. **Validation**:
   - `SpecMarkdown` must be non-empty after trimming (`ErrEmptySpecMarkdown`).
   - `GitDiff` must be non-empty after trimming (`ErrEmptyGitDiff`).
   - If `SpecSHA256` is empty, it is computed as lowercase hex SHA-256 of `SpecMarkdown`. If provided, it must be a valid 64-character hex string (`ErrInvalidSpecSHA256`), normalized to lowercase.
4. **Canonical Normalization & `BundleSHA256`**:
   - `ChangedFiles` is defensively copied, trimmed, empty entries removed, deduplicated, and sorted lexicographically.
   - `BundleSHA256` is computed as SHA-256 over a canonical JSON payload of `{spec_markdown, spec_sha256, git_diff, changed_files}` (excluding `StrippedFields` so that identical sanitized review bundles always yield the same digest regardless of what was stripped).
