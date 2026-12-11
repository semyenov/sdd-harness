# Capability: ctx-cli-and-home

## ADDED Requirements

### Requirement: Read-only merge-tree conflict precheck before OpenSpec archive in FinishChange

When `FinishChange` (`internal/ctxclient/agent_ops.go`) is called with `opts.Merge == true` and the feature worktree `HEAD` is not already an ancestor of the resolved target base branch (`AlreadyMerged`), `FinishChange` MUST execute a read-only `git merge-tree --write-tree` conflict precheck (`preflightFinishMergeConflicts` in `internal/ctxclient/agent_finish_paths.go`, <= 120 LOC) comparing the target base branch in `mainRoot` against the current worktree `HEAD` BEFORE calling `ArchiveChange` or creating any commit.

If `merge-tree` detects a conflict that cannot be cleanly resolved by semantic 3-way OpenSpec spec merging (`tryResolveSemanticSpecMergeForRefs`), or if `git merge-tree` returns an unexpected execution error, `FinishChange` MUST fail fast immediately before archiving. On fail-fast rejection, `FinishChange` MUST leave `openspec/changes/<slug>/`, `openspec/specs/`, `.ctx/session.json` (`phase`, `spec_slug`, and `spec_sha256`), the feature branch `HEAD`, and `mainRoot` completely untouched, and MUST return an actionable error listing the conflicting file paths and instructing the user or agent to run `ctx agent merge-sync --dir <worktree>`.

When `opts.Merge == false`, `FinishChange` MUST NOT run `preflightFinishMergeConflicts`. When `opts.Merge == true` and the precheck passes, `FinishChange` MUST retain the post-commit `GitMergeTreeCheckRefs` check inside the merge lock prior to `git merge` as defense-in-depth.

#### Scenario: Production file conflict aborts FinishChange before archive and preserves session
- **GIVEN** a linked feature worktree on `feat/<slug>` in `phase=implement` or `phase=review` with active `openspec/changes/<slug>/`, a pinned `.ctx/session.json`, and a committed edit to a production file (e.g. `internal/app.go`) that conflicts with a newer commit on the target base branch `main`
- **WHEN** `FinishChange` is invoked with `Merge: true`
- **THEN** `preflightFinishMergeConflicts` detects the conflict via read-only `git merge-tree --write-tree` and fails fast BEFORE `ArchiveChange` runs
- **AND** `openspec/changes/<slug>/` remains unarchived, `.ctx/session.json` retains its original `phase`, `spec_slug`, and `spec_sha256`, feature `HEAD` and `main` remain completely clean and unchanged (no `MERGE_HEAD`), and the returned error lists `internal/app.go` and instructs `ctx agent merge-sync --dir <worktree>`

#### Scenario: Clean diverged feature branch passes precheck and merges cleanly
- **GIVEN** a linked feature worktree on `feat/<slug>` with a committed non-conflicting change diverged from `main` and an active valid `openspec/changes/<slug>/`
- **WHEN** `FinishChange` is invoked with `CommitMessage` and `Merge: true`
- **THEN** `preflightFinishMergeConflicts` succeeds without modifying `main` or the feature worktree
- **AND** `FinishChange` archives OpenSpec, commits the archive, and merges `feat/<slug>` into `main` cleanly (`Merged == true`)

#### Scenario: Already-merged branch skips precheck failure and completes idempotently
- **GIVEN** a linked feature worktree whose `HEAD` is already an ancestor of `main` and whose change is already archived
- **WHEN** `FinishChange` is invoked with `Merge: true`
- **THEN** `preflightFinishMergeConflicts` recognizes the ancestor relationship and returns `nil`
- **AND** `FinishChange` completes idempotently with `Merged == true` and `AlreadyMerged == true`

#### Scenario: Semantic spec-only conflicts allow clean merge while true spec conflicts fail before archive
- **GIVEN** a linked feature worktree whose committed `HEAD` conflicts with `main` exclusively in `openspec/specs/<cap>/spec.md`
- **WHEN** `FinishChange` is invoked with `Merge: true` for (a) non-overlapping requirements that resolve cleanly via `tryResolveSemanticSpecMergeForRefs` and (b) overlapping edits to the same requirement that fail semantic 3-way merge
- **THEN** case (a) passes `preflightFinishMergeConflicts` and completes semantic merge cleanly
- **AND** case (b) fails fast before `ArchiveChange`, leaving `openspec/changes/<slug>/` and `.ctx/session.json` untouched with an error citing the conflicting requirement and `ctx agent merge-sync --dir <worktree>`

#### Scenario: FinishChange without Merge skips merge-tree precheck
- **GIVEN** a linked feature worktree with a committed production file conflicting with `main` and an active `openspec/changes/<slug>/`
- **WHEN** `FinishChange` is invoked with `CommitMessage` and `Merge: false`
- **THEN** `preflightFinishMergeConflicts` is skipped and `FinishChange` archives and commits on the feature branch without a merge-conflict error

#### Scenario: Post-commit merge-tree check still guards archive-induced or uncommitted conflicts
- **GIVEN** a linked feature worktree whose `HEAD` is clean relative to `main`, but whose archive commit or newly committed working-tree edit introduces a conflict with `main`
- **WHEN** `FinishChange` is invoked with `CommitMessage` and `Merge: true`
- **THEN** the post-commit `GitMergeTreeCheckRefs` check inside `sdd-merge.lock` catches the conflict before `git merge`
- **AND** `FinishChange` returns a merge conflict error instructing `ctx agent merge-sync --dir <worktree>` while leaving `main` completely clean and at its previous `HEAD`
