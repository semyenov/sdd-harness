# Design: Wire ProposalService into HTTP POST /api/v1/proposals

## Overview

`internal/api/routes_proposals.go` currently performs scanner checks, `SanitizeForIngestion`, `CreateProposalForRepo`, `InsertAuditEvents`, and `AppendEvent` directly inside the `create-proposal` Huma handler. `internal/service/proposal_service.go` already encapsulates this exact workflow in `ProposalService.CreateProposal`.

## Handler Flow

1. Extract actor (`actorFromCtx`), executor (`executorFromCtx`), and audit metadata (`auditAgentAndSession`) from `ctx`.
2. Resolve the target repository name via `resolveProposalRepoName(ctx, deps.Repo, in.Body.RepoID, in.Body.SpecID, in.Body.TaskUUID)`, preserving `validateRegisteredRepo`, `lookupSpecRepoName`, and conflict/not-found HTTP error responses.
3. Attach proposal executor metadata to the context via `store.WithProposalExecutor(ctx, exec.Kind, propAgent, exec.SessionID)`.
4. Invoke `service.NewProposalService(deps.Repo, deps.Repo, deps.Repo, deps.Scanner).CreateProposal(propCtx, service.CreateProposalInput{...})`.
5. Translate service errors into Huma HTTP errors:
   - `service.ErrScannerUnavailable` -> 503 Service Unavailable
   - `service.ErrForbidden` -> 403 Forbidden
   - `service.ErrSecretDetected` -> 422 Unprocessable Entity
   - `service.ErrInvalidInput` -> 422 Unprocessable Entity
   - `store.ErrNotFound` -> 404 Not Found
   - other errors -> 500 Internal Server Error
