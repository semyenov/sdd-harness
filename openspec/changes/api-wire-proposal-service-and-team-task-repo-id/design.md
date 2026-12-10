# Design: Wire ProposalService in MCP and Accept repo_id in Project Task Ensure

## MCP `sdd_propose_note` Wiring

In `internal/mcp/server.go`, `NewHandler` constructs:

```go
proposalSvc := service.NewProposalService(repo, repo, repo, scanner)
```

Inside the `sdd_propose_note` tool handler:
1. Verify `actor := actorFromContext(ctx)` is non-nil (returning `errors.New("unauthorized")` if nil).
2. Preserve default executor context (`contracts.ExecutorAgent`, `execAgent = "mcp"`, `execSession`) via `store.WithProposalExecutor`.
3. Resolve `repoID := effectiveRepoID(ctx, in.RepoID)`.
4. Delegate to `proposalSvc.CreateProposal(ctx, service.CreateProposalInput{...})`, passing `Actor`, `RepoID`, `SpecID`, `Kind`, `Title`, `Body`, `AgentKind`, and `SessionID`.
5. Return the same `proposeNoteOut` payload (`ProposalID`, `RepoID`, `Status`, `BlobSHA256`, `Message`).

This eliminates duplicated RBAC, fail-closed secret scanning, PII redaction, proposal persistence, audit event insertion, and event stream publication in `internal/mcp/server.go`.

## Project Task Ensure `repo_id` Support

In `internal/api/project_tasks.go`, extend `ResolveProjectTaskInput.Body`:

```go
type ResolveProjectTaskInput struct {
	ProjectTaskPath
	Body struct {
		Title   string `json:"title" minLength:"1" maxLength:"500"`
		LocalID string `json:"local_id,omitempty" format:"uuid"`
		RepoID  string `json:"repo_id,omitempty" maxLength:"255"`
	}
}
```

Huma v2 schema validation now accepts optional `body.repo_id` without returning HTTP 422. Existing project task resolution via `deps.Repo.ResolveProjectTask` remains unchanged.
