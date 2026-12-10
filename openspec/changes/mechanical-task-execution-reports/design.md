# Design: mechanical-task-execution-reports

## 1. Execution Report Contract (`internal/contracts/execution_report.go`)

```go
type ExecutionReport struct {
    CommitSHA    string   `json:"commit_sha,omitempty"`
    Summary      string   `json:"summary,omitempty"`
    FilesChanged []string `json:"files_changed,omitempty"`
    ChecksPassed []string `json:"checks_passed,omitempty"`
}
```

`FormatExecutionReportMarkdown(r ExecutionReport) string` renders a deterministic Markdown block with:
- Heading: `### Execution Report`
- Commit SHA (when non-empty)
- Summary (when non-empty)
- Files Changed bullet list (when non-empty, trimmed and deduplicated)
- Checks Passed bullet list (when non-empty, trimmed and deduplicated)

## 2. Atomic Task Close Report (`internal/api/tasks.go`)

`PatchTaskInput.Body` gains an optional `ExecutionReport *contracts.ExecutionReport` (`json:"execution_report,omitempty"`).

When `PATCH /api/v1/tasks/{id}` transitions a task to `contracts.TaskStatusDone` and `in.Body.ExecutionReport != nil`:
- Format Markdown via `contracts.FormatExecutionReportMarkdown(*in.Body.ExecutionReport)`.
- If the formatted body is non-empty, call `deps.Repo.PostTaskMessage` with:
  - `TaskID: updated.ID`
  - `Kind: store.TaskMessageKindStatusNote` (`"status_note"`, valid under PostgreSQL CHECK constraint and exempt from agent hourly rate limits)
  - `Audience: store.AudienceTeam`
  - `AuthorActorID: actor.ID` (fallback `"system"`)
  - `AuthorKind: store.TaskMessageAuthorSystem` (or actor kind)
  - `FromAddress`: actor address or `"system@ctx"`
  - `ToAddress: "team@all"`
  - `IdempotencyKey`: deterministic key based on task ID and revision (`fmt.Sprintf("exec-report:%s:%d", updated.ID, updated.Revision)`)
  - `BodyMarkdown`: formatted report
  - Associated `contracts.Event` (`Kind: contracts.EventTaskMessagePosted`) so the report also appears on `/timeline`.

## 3. CLI Command `ctx agent close` (`cmd/ctx/agent_close.go`)

`ctx agent close --task <SDD-XX|uuid> [--commit <sha>] --summary "..." [--checks "go test -race,arch check"]`
- Defaults `--commit` to `HEAD` and resolves the full commit SHA via `git rev-parse <commit>`.
- Extracts changed files via `git diff-tree --no-commit-id --name-only -r <sha>` using `os/exec` with explicit argument slices.
- Splits comma-separated `--checks` into trimmed non-empty strings.
- Resolves `--task`: if UUID, uses `GET /api/v1/tasks/{id}`; otherwise searches `GET /api/v1/tasks?q=<key>` for exact `ticket_key` or `change_slug` match.
- Sends `PATCH /api/v1/tasks/{id}` with `expected_revision`, `status: "done"`, and `execution_report`.

## 4. Deterministic `in_review` Reconciliation (`internal/openspec/task_sync_reconcile.go`)

```go
type ReconcileCandidate struct {
    Slug   string `json:"slug"`
    Source string `json:"source"` // "archive" or "git_log"
    Match  string `json:"match"`
}
```

`ReconcileMergedInReviewTasks(inReviewSlugs []string, archivedSlugs []string, mergedCommitSubjects []string) []ReconcileCandidate`:
- Normalizes and deduplicates `inReviewSlugs`.
- Checks `archivedSlugs` first (matching exact slug or `<YYYY-MM-DD>-<slug>` archive directory naming).
- Otherwise checks `mergedCommitSubjects` (case-insensitive substring match for the slug).
- Returns candidates sorted deterministically by `Slug`.
