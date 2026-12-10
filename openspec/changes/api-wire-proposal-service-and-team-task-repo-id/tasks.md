# Tasks

- [x] Create OpenSpec change artifacts (`proposal.md`, `design.md`, `tasks.md`, `specs/team-hub-and-auth/spec.md`)
- [x] Wire `internal/service.ProposalService` in `internal/mcp/server.go` for `sdd_propose_note`
- [x] Add optional `RepoID` (`json:"repo_id,omitempty"`) to `ResolveProjectTaskInput.Body` in `internal/api/project_tasks.go`
- [x] Regenerate `api/openapi.json` and `internal/hubclient/client_gen.go` via `make gen-hubclient`
- [x] Add unit test in `internal/api/project_tasks_test.go` covering `PUT /api/v1/projects/{project}/tickets/{ticket}` with `repo_id` in body
- [x] Run `go vet ./internal/mcp/... ./internal/api/...` and `go test -race ./internal/mcp/... ./internal/api/...`
