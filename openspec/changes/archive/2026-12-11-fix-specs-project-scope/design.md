# Design: Fix Project Scope Filtering on /specs

## Context

`internal/api/repo_scope.go` encodes project-wide selection as `project:<ns>` in `ctx_repo`. `ui_adrs.go` and `architecture_page.go` parse this with `parseActiveScope`, but `specs_page.go` passes the raw string to `ListSpecsByRepo`.

## Decision

In `internal/api/specs_page.go`:
- Call `scope := parseActiveScope(repoFilter)`.
- If `scope.Kind == "repo"`, keep calling `deps.Repo.ListSpecsByRepo(req.Context(), scope.Value)`.
- If `scope.Kind == "project"`, filter `allSpecs` using the set of `repo_id`s whose `ProjectID == scope.Value` (from `registeredRepos`) or whose `RepoName` starts with `scope.Value + "/"`.
