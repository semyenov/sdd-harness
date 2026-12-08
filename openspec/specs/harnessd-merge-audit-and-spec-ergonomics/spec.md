# Capability: harnessd-merge-audit-and-spec-ergonomics

## Requirements

### Requirement: harnessd-merge-audit-and-spec-ergonomics
The system SHALL implement harnessd-merge-audit-and-spec-ergonomics as specified in this change.

#### Scenario: Primary workflow succeeds
- **GIVEN** the required inputs are configured
- **WHEN** the harnessd-merge-audit-and-spec-ergonomics workflow is executed
- **THEN** the system produces the expected verified result

### Requirement: Read-only git invocations disable optional index locks
All read-only `git` invocations in `internal/harness/` (`stop_gate.go`, `coedit.go`, `file_overlap.go`, `leases.go`, `engine_guidance.go`) and `internal/gitops/` (`git.go`, `diff_report.go`, `merge_lock.go`) -- including `status`, `diff`, `rev-parse`, `log`, `worktree list`, `merge-tree`, `merge-base`, `show`, `ls-files`, `cat-file`, and read-only `branch` -- SHALL pass `--no-optional-locks` as the first argument to `git` (before `-C`, `--literal-pathspecs`, `-c`, and the subcommand) AND set `GIT_OPTIONAL_LOCKS=0` in `cmd.Env`, so that timed-out or interrupted read-only processes never create or leave behind a stale `.git/index.lock`.

#### Scenario: Read-only command builder places --no-optional-locks first and sets GIT_OPTIONAL_LOCKS=0
- **GIVEN** a read-only `git` invocation with leading global flags such as `-C <dir>` or `--literal-pathspecs` and a process environment that may already contain `GIT_OPTIONAL_LOCKS=1`
- **WHEN** the command is prepared via `gitops.NewReadOnlyCommand` or `gitops.PrepareCommand`
- **THEN** `--no-optional-locks` is placed at `cmd.Args[1]` before `-C` / `--literal-pathspecs` and the subcommand without duplication, and `cmd.Env` contains `GIT_OPTIONAL_LOCKS=0`

#### Scenario: Read-only git status and harness inspection do not create or block on .git/index.lock
- **GIVEN** a real git repository whose tracked file mtime has changed (triggering index stat refresh under default git behavior)
- **WHEN** `gitops.Status`, `harness.InspectGit`, `scanWorktreeDirtyHashes`, `scanWorktreeTouchedFiles`, and `listGitUnmergedPaths` are executed (both with no `.git/index.lock` and with a pre-existing `.git/index.lock`)
- **THEN** each read-only helper succeeds without creating or overwriting `.git/index.lock`

### Requirement: Mutating git commands preserve standard index locking
Mutating `git` commands executed via `internal/gitops/` (`add`, `commit`, `merge`, `checkout`, `worktree add`, `worktree remove`, `stash`, `branch -D`, and any non-allowlisted command) SHALL NOT receive `--no-optional-locks` or forced `GIT_OPTIONAL_LOCKS=0`, preserving Git's standard index locking guarantees.

#### Scenario: Mutating git commands keep default locking behavior
- **GIVEN** a mutating `git` command invocation (`add`, `commit`, `merge`, `checkout`, `worktree add`, `worktree remove`, `stash`, `branch -D`) passed to `gitops.PrepareCommand` or `gitops.Run`
- **WHEN** the command arguments and environment are prepared
- **THEN** `IsReadOnlyGitArgs` returns `false`, `--no-optional-locks` is NOT added to `cmd.Args`, and `GIT_OPTIONAL_LOCKS=0` is NOT injected into `cmd.Env`
