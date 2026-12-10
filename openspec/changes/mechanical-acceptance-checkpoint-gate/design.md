# Design: Mechanical Acceptance Checkpoint Gate

## API Behavior (`PATCH /api/v1/tasks/{id}`)
1. Extend `PatchTaskInput.Body` with `Force bool` (`json:"force,omitempty"`).
2. Before calling `deps.Repo.UpdateTask`, when `in.Body.Status != nil && *in.Body.Status == contracts.TaskStatusDone`:
   - Fetch the current task via `deps.Repo.GetTask(ctx, in.ID)`. If not found, return `404 Not Found`.
   - If `current.Status != contracts.TaskStatusDone`:
     - If `!(in.Body.Force && actor.Role == contracts.RoleAdmin)`:
       - Query `deps.Repo.ListActionPages(ctx, store.ActionPageFilter{TaskID: current.ID, Status: store.ActionPageStatusAnswered, Limit: 1})`.
       - If `len(pages) == 0`, return `409 Conflict` with message:
         `"Нельзя перевести задачу в done без утверждённого CHECKPOINT 2 (/pages/{id}). Опубликуйте checkpoint --stage review и дождитесь утверждения."`
3. If the task is already in `done` status, or the transition is not to `done`, or an answered action page exists, or `force: true` is sent by an `admin` actor, proceed with `UpdateTask`.

## CLI Behavior (`ctx agent close`)
- Add `Force bool` flag (`--force`) to `AgentCloseCmd`.
- When `c.Force` is true, include `"force": true` in the `PATCH /api/v1/tasks/{id}` request payload.
