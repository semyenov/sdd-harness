# Capability: brownfield-base-branch-and-ctxignore

## ADDED Requirements

### Requirement: ResolveBaseBranch in finish merge target and archive lineage checks
When `preflightFinishMergeTarget` validates the main worktree branch in `internal/ctxclient/agent_finish_paths.go`, it SHALL resolve the repository base branch via `ResolveBaseBranch(ctx, mainRoot, "")` (stripping any leading `origin/` prefix) and SHALL accept the main worktree when its checked-out branch matches the resolved base branch (`develop`, `openspec/config.yaml` `base_branch`, `main`, or `master`). When the main worktree is on a detached HEAD or a non-base branch, `preflightFinishMergeTarget` MUST return an error naming the expected base branch.
When `wasArchivedInCurrentWorktreeOrBranch` checks archive commit lineage in `internal/ctxclient/agent_finish_paths.go`, it SHALL resolve the base branch via `ResolveBaseBranch(ctx, absDir, "")` (falling back to `main`/`master` only if resolution fails) before running `git merge-base`, `git diff`, `isGitAncestor`, and post-merge ancestry checks.

#### Scenario: Finish merge preflight accepts develop and configured base_branch
- **GIVEN** a git repository whose main worktree is checked out on `develop` (or a custom `base_branch: release/v2` in `openspec/config.yaml`) and a clean linked worktree on `feat/demo`
- **WHEN** `preflightFinishMergeTarget(ctx, wtDir, "")` is called
- **THEN** it succeeds with `mainBranch` equal to `develop` (or `release/v2`)
- **AND** when the main worktree is checked out on an unrelated branch `feat/other`, `preflightFinishMergeTarget` returns a non-nil error

#### Scenario: Archive lineage check recognizes branch archived against develop base
- **GIVEN** a git repository with base branch `develop` (without `main` or `master`) and a linked worktree branch `feat/demo` containing a committed archive under `openspec/changes/archive/`
- **WHEN** `wasArchivedInCurrentWorktreeOrBranch(ctx, wtDir, "demo", nil, "feat/demo")` is called
- **THEN** it returns `true` using the `merge-base` with `develop`

### Requirement: ResolveBaseBranch in diff report, brief, and wave base detection
When `resolveReviewBaseRef` in `internal/ctxclient/diff_report.go` is called with an empty `baseRef`, it SHALL resolve the base branch via `ResolveBaseBranch(ctx, absDir, "")` and compute `git merge-base HEAD <resolved>` (matching `CleanReviewDiff`) before falling back to `"HEAD"`, while preserving `ValidateGitBaseRef` when `baseRef` is explicitly provided.
When `detectBaseBranch` and `collectLinkedWorktreeBriefsWithOptions` in `internal/ctxclient/brief.go` inspect base-branch diffs and merge-tree conflicts for `ctx brief` and `ctx wave status`, `detectBaseBranch` SHALL delegate to `ResolveBaseBranch(ctx, dir, "")`, and linked-worktree touched-file collection SHALL skip the resolved base branch (with any leading `origin/` stripped) instead of hardcoding `main`/`master`.

#### Scenario: Review diff report uses develop merge-base instead of falling back to HEAD
- **GIVEN** a git repository with base branch `develop` (without `main` or `master`) and a linked worktree branch `feat/demo` with a committed change in `feature.go`
- **WHEN** `BuildReviewDiffReport(ctx, wtDir, "")` is called
- **THEN** `report.BaseRef` equals the `merge-base` SHA with `develop` rather than `"HEAD"`
- **AND** `report.Files` includes `feature.go`

#### Scenario: Brief and wave base detection detects conflicts and touched files against develop and custom base_branch
- **GIVEN** a git repository with base branch `develop` (or a custom `base_branch` in `openspec/config.yaml`) and a linked feature worktree modifying a file that conflicts with the base branch
- **WHEN** `detectBaseBranch(ctx, repoDir)` and `BuildBrief(ctx, nil, wtDir)` are called
- **THEN** `detectBaseBranch` returns `develop` (or the configured `base_branch`)
- **AND** `BuildBrief` reports the conflict against that base branch and populates `TouchedFiles` for linked feature worktrees while skipping the base branch worktree
