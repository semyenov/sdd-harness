# Tasks: git-spec-lifecycle-reconciliation

## Phase 1: Store & Reconciliation Contract

- [ ] **1.1 Add store reconciliation primitives for Git materials and specs**
  - Add repository methods to list active materials by `source_id`, revoke missing materials without deleting revision history, transition orphaned specs to `superseded`, and re-open `superseded` specs as a new `draft` revision even when SHA-256 matches.
  - Implement in both `internal/store/memory.go` and `internal/store/postgres.go` (+ `queries/specs.sql` / `dbgen`).

## Phase 2: Git Sync Reconciliation

- [ ] **2.1 Reconcile deleted files against full Git commit snapshot in `internal/sources/git/sync.go`**
  - Track `presentPaths` and `activeSpecSlugs` from full `git ls-tree -r --name-only <commitSHA>` before `allowlist`, `.ctxignore`, and secret-scanner filtering.
  - Revoke materials absent from `presentPaths`, mark specs `superseded` when no active file remains for `(repo_name, slug)`, and close open `spec_approve` Action Pages scoped to `(repo_name, slug)`.
  - Ensure files excluded by `allowlist`, `.ctxignore`, or blocked by secret scanner are never revoked.
  - Ensure re-appearing files pass normal ingestion and open a new `draft` revision.

## Phase 3: Governance Approval & UI Visibility

- [ ] **3.1 Enforce approval guard and `/specs` + Cmd+K visibility**
  - Reject approval of revoked or `superseded` revisions in `internal/api/decision_actions.go` and `internal/api/action_pages_respond.go`.
  - Hide `superseded` specs from default `/specs` list and Cmd+K (`internal/api/ui_search.go`), while exposing them on `/specs?status=superseded` (`internal/api/specs_page.go`).

## Phase 4: Verification

- [ ] **4.1 Add automated tests for every OpenSpec Scenario and run checks**
  - Cover all scenarios in `internal/sources/git/sync_test.go`, `internal/store/core_integrity*_test.go`, and `internal/api/*_test.go`.
  - Run `make check`, `ctx agent arch check --dir .`, and PostgreSQL 17 integration tests.
