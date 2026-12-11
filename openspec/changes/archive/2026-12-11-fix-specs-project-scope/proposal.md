# Proposal: Fix Project Scope Filtering on /specs

new_capability: true

## Why

When a user selects a project with "Все репозитории проекта" in the Web UI sidebar, the `ctx_repo` cookie is set to `project:<ns>` (e.g. `project:semyenov` or `project:riskint`). In `internal/api/specs_page.go:112,148-149`, `repoFilter := resolveActiveRepo(req)` returns `"project:semyenov"` and passes it verbatim to `deps.Repo.ListSpecsByRepo(ctx, "project:semyenov")`, which matches zero rows and renders an empty `/specs` page.

## What Changes

1. Parse `repoFilter` with `parseActiveScope(repoFilter)` in `internal/api/specs_page.go`.
2. When `scope.Kind == "project"`, filter `allSpecs` to repositories belonging to `scope.Value` (matching `registeredRepos` with `ProjectID == scope.Value` or `RepoName` prefixed with `scope.Value + "/"`).
3. Add a unit test in `internal/api/specs_page_test.go` (or `specs_project_scope_test.go`) verifying `/specs` returns specs for `project:<ns>`.

## Impact

- Affected code: `internal/api/specs_page.go`, `internal/api/specs_project_scope_test.go`.
- Fixes empty `/specs` page whenever a project scope (`project:semyenov`, `project:riskint`) is selected.
