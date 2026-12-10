# Capability: task-execution-reports

Mechanical execution report publication on task close, CLI support via `ctx agent close`, and deterministic reconciliation of merged `in_review` tasks.

## ADDED Requirements

### Requirement: Format execution report as structured Markdown

`FormatExecutionReportMarkdown` MUST format an `ExecutionReport` into a structured Markdown string containing the commit SHA, summary, changed files list, and passed checks list when those fields are present.

#### Scenario: Full execution report renders all sections
- **GIVEN** an `ExecutionReport` with `CommitSHA`, `Summary`, `FilesChanged`, and `ChecksPassed`
- **WHEN** `FormatExecutionReportMarkdown(r)` is called
- **THEN** the returned Markdown contains the commit SHA, summary, each changed file, and each passed check

#### Scenario: Empty execution report returns empty string
- **GIVEN** an `ExecutionReport` with all fields empty or whitespace-only
- **WHEN** `FormatExecutionReportMarkdown(r)` is called
- **THEN** the returned string is empty

### Requirement: Publish execution report on task close via PATCH /api/v1/tasks/{id}

When `PATCH /api/v1/tasks/{id}` updates a task's status to `done` and includes a non-empty `execution_report`, the server MUST publish a structured `task_message` (`kind="status_note"`, `to_address="team@all"`) to the task thread and emit a timeline event.

#### Scenario: Closing a task with execution_report posts a task_message
- **GIVEN** an existing task in status `in_progress`
- **WHEN** `PATCH /api/v1/tasks/{id}` is called with `status: "done"` and a populated `execution_report`
- **THEN** the task status becomes `done` and `GET /api/v1/tasks/{id}/messages` contains a `status_note` message with `to_address="team@all"` and the formatted execution report

#### Scenario: Updating a task without closing to done does not post an execution report
- **GIVEN** an existing task in status `in_progress`
- **WHEN** `PATCH /api/v1/tasks/{id}` is called with `status: "in_review"` and an `execution_report`
- **THEN** no execution report `task_message` is posted to the task thread

### Requirement: CLI ctx agent close collects commit files and closes task

`ctx agent close` MUST resolve the target commit's changed files via `git diff-tree --no-commit-id --name-only -r <sha>` and send `PATCH /api/v1/tasks/{id}` with `status: "done"` and `execution_report`.

#### Scenario: Closing a task by ticket key with commit and checks
- **GIVEN** a git repository with a commit modifying files and a CTX Hub task with ticket key `SDD-42`
- **WHEN** `ctx agent close --task SDD-42 --commit HEAD --summary "Done" --checks "go test -race,arch check"` is executed
- **THEN** the CLI resolves `SDD-42`, reads changed files from git, and sends `PATCH /api/v1/tasks/{id}` with `status: "done"` and the populated `execution_report`

### Requirement: Deterministic reconciliation of merged in_review tasks

`ReconcileMergedInReviewTasks` MUST identify `in_review` task slugs that already exist in `openspec/changes/archive/` (exact or date-prefixed `<YYYY-MM-DD>-<slug>`) or appear in merged commit subjects on `main`.

#### Scenario: In-review slug present in archived slugs is returned with source archive
- **GIVEN** `inReviewSlugs: ["my-feature", "still-open"]` and `archivedSlugs: ["2026-12-10-my-feature"]`
- **WHEN** `ReconcileMergedInReviewTasks` is called
- **THEN** the result contains a `ReconcileCandidate` with `Slug: "my-feature"` and `Source: "archive"`, and does not contain `"still-open"`

#### Scenario: In-review slug present in merged commit subjects is returned with source git_log
- **GIVEN** `inReviewSlugs: ["auth-fix"]`, empty `archivedSlugs`, and `mergedCommitSubjects: ["feat(auth): implement auth-fix"]`
- **WHEN** `ReconcileMergedInReviewTasks` is called
- **THEN** the result contains a `ReconcileCandidate` with `Slug: "auth-fix"` and `Source: "git_log"`
