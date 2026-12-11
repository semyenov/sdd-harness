# Design: ADR Traceability, Task Continuity Summary, and Verifiable Completion Facts (Wave 4)

## Architecture

### 1. Read-Time Task Continuity & Completion Facts Service (`internal/service/task_continuity_service.go`)

`TaskContinuityService` computes both `adea3ba4` (continuity/decision summary) and `0e838558` (three verifiable completion facts) strictly on read from existing `store.Repository` ports without introducing any database migrations or altering `internal/store/interface.go`.

#### 1.1 C3 Dependency Boundary & Data Ownership

- Package `internal/service` is constrained by `openspec/architecture.yaml` to import only `contracts`, `security`, `store`, and Go stdlib.
- Define a narrow `TaskContinuityStore` interface satisfied by `store.Repository` (`*store.PGStore` and `*store.MemoryStore`):
  - `GetTask`, `ListTaskMessages`, `ListActionPages`, `ListActors`, `ReadWorkflow`
  - `ListTaskRepositories`, `ListRepositories`, `ListSources`
  - `GetSpecBySlug`, `GetSpecByRepoSlug`, `ListAllSpecs`, `ListSpecRevisions`, `GetMaterial`
  - `ListAdmissions`, `ListAdmissionsBySpec`
  - `ListTaskHandoffs`, `ListAgentLeases`
  - `GetURIOwnership`, `ListURIOwnership`, `ListPendingPublicationIntents`
- Every read respects viewer ACL (`ViewerActorID`, `ViewerIsAdmin`, `EnforceACL: true`) on `ListActionPages` and `ListTaskMessages` so restricted pages/messages never leak into the continuity summary or CLI output.
- The service is strictly read-only: it NEVER mutates `tasks.assignee_actor_id`, `tasks.status`, `task_messages`, `action_pages`, or `viking://resources/`.

#### 1.2 Continuity Summary Model (`adea3ba4`)

```go
type TaskContinuitySummary struct {
    TaskID               string                 `json:"task_id"`
    TicketKey            string                 `json:"ticket_key,omitempty"`
    TaskStatus           contracts.TaskStatus   `json:"task_status"`
    State                string                 `json:"state"` // active_decision | review_required | awaiting_response | handoff_pending | completed | missing_evidence
    CurrentSnapshot      *ContinuitySnapshot    `json:"current_snapshot,omitempty"`
    ActiveDecision       *ContinuityDecision    `json:"active_decision,omitempty"`
    HistoricalDecision   *ContinuityDecision    `json:"historical_decision,omitempty"`
    Verification         *ContinuityCheckResult `json:"verification,omitempty"`
    NextStep             ContinuityNextStep     `json:"next_step"`
    EligibleActors       []ContinuityActor      `json:"eligible_actors,omitempty"`
    FinalCommit          *ContinuityCommitRef   `json:"final_commit,omitempty"`
    MissingConfirmations []MissingConfirmation  `json:"missing_confirmations,omitempty"`
    CompletionFacts      TaskCompletionFacts    `json:"completion_facts"`
}
```

**Deterministic Resolution Rules:**

1. **Snapshot Identification (`CurrentSnapshot`):**
   - Collect snapshot candidates in priority order of recency/authority:
     1) Active workflow draft or latest submission (`wf.Draft` / latest `Assignment.Version` / `wf.Pending.Version`),
     2) Latest review/checkpoint `ActionPage` (`kind` in `checkpoint`, `spec_approve`, `signoff`) with non-empty `VersionRef` or `TargetSHA256`,
     3) Latest `Admission` for the bound spec (`SpecSHA256`, `CommitSHA`),
     4) Bound `SpecRecord` (`CurrentSHA256`, `Revision`).
   - Normalize snapshot identifier (`SnapshotRef`: SHA-256 or workflow version hash, `ShortRef`, `Revision`, `Source`, `UpdatedAt`).
   - If a task has no snapshot evidence across workflow, action pages, admissions, or bound spec, `CurrentSnapshot` is `nil` and `missing_confirmations` includes `{Code: "snapshot_ref", Message: "..."}`.

2. **Active vs. Historical Decision Classification:**
   - Extract review decisions from answered `ActionPage` records (`Status == answered`, `Response != nil`, `Kind` in `checkpoint`, `spec_approve`, `signoff`) and `Workflow.Events` (`Operation` in `approve`, `accept`, `return`), ordered newest-first.
   - Normalize each decision's snapshot reference (`TargetSHA256` or `VersionRef` for `ActionPage`; `Version` for `WorkflowEvent`) and canonical URL (`/pages/{page.ID}` or `/reviews/{task.ID}?snapshot=...`).
   - Compare the latest decision's snapshot (`decSnap`) against `CurrentSnapshot.SnapshotRef` (`curSnap`):
     - **Match (`decSnap != "" && curSnap != "" && strings.EqualFold(decSnap, curSnap)`):** populate `ActiveDecision` (`Status: "active"`, verdict, actor, timestamp, snapshot ref, `URLPath`).
     - **Supersession (`decSnap != "" && curSnap != "" && !strings.EqualFold(decSnap, curSnap)`):** snapshot A was approved/decided, then newer snapshot B became current. Populate `HistoricalDecision` with A's decision (`Status: "historical"`, link to A's page), leave `ActiveDecision = nil`, and require review for B (`State: "review_required"`).
     - **Open Review Page for Current Snapshot B:** check open `ActionPage` records (`Status == open`) whose `TargetSHA256`/`VersionRef` matches `curSnap` (or newest open review page created after A's decision), or `Workflow.Pending` matching `curSnap`. When found, set `NextStep.ActionURL` to `/pages/{pageB.ID}` (or `/reviews/{task.ID}?snapshot=...`) so web and CLI link directly to B's open page rather than A's historical page.
     - **Legacy Decision Without Snapshot (`decSnap == ""`):** surface as `HistoricalDecision` or unpinned decision and add `{Code: "decision_snapshot", ...}` to `MissingConfirmations`.

3. **Verification Check Summary (`Verification`):**
   - From `ListAdmissionsBySpec` (filtered to task's spec/repo when bound) or structured execution report checks (`ExecutionReport.ChecksPassed`), populate `SnapshotRef`, `CommitSHA`, `ChecksPassed`, `PassedCount`, `TotalCount`, `RecordedAt`.
   - If absent on a non-trivial task in review/done, record `{Code: "verification_admission", ...}` in `MissingConfirmations`.

4. **Allowed Next Step & Eligible Actors (`NextStep`, `EligibleActors`):**
   - **Completed task (`TaskStatusDone` or `TaskStatusArchived`):**
     - `State = "completed"`.
     - Populate `FinalCommit` from `CompletionFacts.GitCommit` (`RepoID`, `CommitSHA`, `ShortSHA`, `Branch`, `TaskURLPath`, `Source`, `ConfirmedAt`).
     - `NextStep` changes from review/implementation prompt to final commit summary (or, if `search_index` is pending/queued/failed, notes that work is accepted and index sync can be retried separately).
     - If final commit is missing on a legacy done task, add `{Code: "git_commit", ...}` to `MissingConfirmations`.
   - **Open handoff (`TaskHandoffStatusOpen`):**
     - `State = "handoff_pending"`, `NextStep.Code = "accept_handoff"`, eligible actors = `handoff.ToActorID` (and admins).
   - **Review required / open checkpoint page:**
     - If open page exists for current snapshot B: `State = "awaiting_response"`, `NextStep.Code = "review_current_snapshot"`, `NextStep.ActionURL = "/pages/" + pageB.ID`, eligible actors = page `RecipientActorID` (or workflow `Pending.Reviewer`, capability maintainer, or active `RoleAdmin` / non-author reviewer).
     - If snapshot B has no open page yet: `State = "review_required"`, `NextStep.Code = "open_review_for_snapshot"`, eligible actors = task assignee / active lease holder (to submit review) and designated reviewer.
   - **Active approval on current snapshot (not yet done):**
     - `State = "active_decision"`, `NextStep.Code = "complete_task"` (when in `in_review` or approved CHECKPOINT 2) or `"implement_approved_spec"` (when in `spec`/`in_progress`), eligible actors = task `AssigneeActorID` (plus active lease holder if distinct).
   - **Legacy / incomplete evidence:**
     - `State = "missing_evidence"` (or retains primary state with populated `MissingConfirmations` array listing every absent confirmation explicitly).

#### 1.3 Three Verifiable Completion Facts (`0e838558`)

```go
type TaskCompletionFacts struct {
    AcceptanceStatus   string                   `json:"acceptance_status"`   // accepted | in_review | in_progress | unknown
    SearchAvailability string                   `json:"search_availability"` // ready | queued | pending | failed | not_applicable
    Retryable          bool                     `json:"retryable"`
    RetrySourceName    string                   `json:"retry_source_name,omitempty"`
    GitCommit          GitCommitFact            `json:"git_commit"`
    HubSpecPublication HubSpecPublicationFact   `json:"hub_spec_publication"`
    SearchIndex        SearchIndexFact          `json:"search_index"`
}
```

1. **`GitCommitFact` (`status`: `confirmed` | `missing`):**
   - Primary repository resolved from `ListTaskRepositories(task.ID)` (`role == "primary"`, fallback first link, fallback bound spec's `RepoName`).
   - Commit SHA resolved from:
     1) Structured execution report message in `task_messages` (`### Execution Report` -> `- **Commit:** \`<sha>\``), tracking exact `message_id` and `created_at` (`source: "execution_report"`),
     2) Latest passing `Admission` matching the task's spec/repo (`source: "admission"`, also providing `branch_name`),
     3) Fallback commit reference in task decision/status notes (`source: "task_message"`).
   - When `commit_sha != ""`, `status = "confirmed"`; otherwise `status = "missing"`.

2. **`HubSpecPublicationFact` (`status`: `confirmed` | `pending` | `failed` | `missing`):**
   - Resolves the task's bound specification using `task.SpecSlug` + primary `repo_id` (`GetSpecByRepoSlug`, fallback `GetSpecBySlug`, fallback `ListAllSpecs` matching `task.SpecID`).
   - Records `repo_id`, `spec_slug`, `revision`, `sha256` (`spec.CurrentSHA256`), `approved_sha256`, `material_id` (`spec.SourceMaterialID`), `viking_uri` (from `GetMaterial(spec.SourceMaterialID)` or canonical `viking://resources/specs/...`), `source: "hub_specs_store"`, and `confirmed_at` (`spec.UpdatedAt`).
   - Status logic:
     - If task has no bound spec and no spec record exists: `status = "missing"`.
     - If spec record exists in Hub with non-empty `current_sha256` and active backing material (or no external material link needed): `status = "confirmed"` (verifying matching `spec_revisions` entry if present).
     - If spec's `SourceMaterialID` is missing or revoked, or the bound repo's Git source failed to sync the spec: `status = "pending"` or `"failed"` with sanitized reason.

3. **`SearchIndexFact` (`status`: `confirmed` | `queued` | `pending` | `failed` | `not_applicable`):**
   - Target identity: `(repo_id, viking_uri, target_sha256 = hub_spec_publication.sha256, material_id = hub_spec_publication.material_id)`.
   - If `hub_spec_publication.status == "missing"` (task has no bound spec): `status = "not_applicable"`, `search_availability = "not_applicable"`.
   - Otherwise, inspect `URIOwnership` for exact `viking_uri` (`GetURIOwnership(ctx, vikingURI)`), pending `PublicationIntent` entries for that exact `(viking_uri, material_id, blob_sha256)`, and the matching Git `Source` for `repo_id`:
     - **Exact version + repository verification (`0e838558` invariant):**
       - `confirmed` ONLY IF `ownership != nil` AND `ownership.MaterialID == targetMaterialID` (when `targetMaterialID != ""`) AND `ownership.PublicationStatus == store.PublicationConfirmed` AND `strings.EqualFold(ownership.ConfirmedSHA256, targetSHA256)`.
       - If `ownership.PublicationStatus == store.PublicationConfirmed` BUT `ownership.ConfirmedSHA256 != targetSHA256` (delayed confirmation from an older version!), `search_index` MUST remain `queued` (if a newer pending intent exists for `targetSHA256`) or `pending` (with `indexed_sha256 = ownership.ConfirmedSHA256` shown explicitly as stale).
       - A confirmed `URIOwnership` or successful `Source.LastSyncedAt` for a *different* repository or different `viking_uri` is ignored and NEVER transitions this task's `search_index` to `confirmed`.
       - If a matching pending `PublicationIntent` exists (or `ownership.PublicationStatus == store.PublicationPending`), status is `queued` (`search_availability = "queued"`): explicitly distinguishes "accepted into queue" from "ready for search".
       - If `ownership.PublicationStatus == store.PublicationDegraded` or `ownership.LastError != ""` or the matching repo's Git `Source.LastError != ""`, status is `failed` with sanitized error string (no tokens/PII).
       - Otherwise status is `pending` (`search_availability = "pending"`).
   - `AcceptanceStatus` is computed independently from `SearchIndex`: if the task is `done` (or has an accepted review + confirmed `git_commit`), `AcceptanceStatus = "accepted"` even when `SearchIndex.Status` is `pending`, `queued`, or `failed`.

### 2. Huma v2 HTTP Endpoints (`internal/api/routes_task_continuity.go`, `internal/api/routes_adrs.go`)

Registered via a single call `registerTaskContinuityRoutes(api, deps)` inside `registerADRRoutes` in `internal/api/routes_adrs.go` (avoiding merge conflicts with `internal/api/server.go`):

1. **`GET /api/v1/tasks/{id}/continuity`**
   - Auth: standard Huma v2 bearer/cookie auth (`401` unauthenticated); read-only access for `viewer`, `member`, `admin` with viewer ACL enforced on underlying action pages and messages.
   - Path `{id}`: accepts task UUID, ticket key, or change slug (resolved cleanly; `404` when task not found).
   - Response `200 OK`: `service.TaskContinuitySummary` JSON (`Cache-Control: no-store`).

2. **`POST /api/v1/tasks/{id}/sync-index`**
   - Auth: authenticated `member` or `admin` (`401` unauthenticated, `403` for `viewer`).
   - Also expose a CSRF-protected browser form handler `POST /tasks/{id}/sync-index` (or HTMX POST) for the `/tasks/{id}` UI button that invokes the exact same idempotent retry helper and redirects/returns updated completion facts.
   - Behavior (strictly idempotent per `0e838558`):
     - Loads current `TaskContinuitySummary` for the task (`404` if not found).
     - NEVER creates a Git commit, NEVER calls `UpdateTask`, NEVER posts a new execution/close report into `task_messages`.
     - If `search_index.status == "confirmed"` already for `target_sha256`, returns `200 OK` with `retry_triggered: false`, `already_indexed: true`, and current `continuity`.
     - Otherwise, resolves the matching enabled Git `Source` for the task's primary repository (`ListSources` matching `repo_name` / `repo_id` / `name`):
       - When a matching Git source exists: invokes `deps.Enqueue(ctx, source.Name)` (or synchronous `jobs.RunSourceSyncByName` when `deps.Enqueue == nil`, matching `POST /api/v1/sources/sync`).
       - When no Git source exists (e.g., Hub-only spec material) and `deps.OV != nil` and `deps.Scanner != nil`: runs fail-closed `deps.Scanner.SanitizeForIngestion` on the target material's title and body (`422` if secret detected; `503` if scanner unavailable), publishes the single target URI via `deps.OV.PutResource`, and updates `URIOwnership` / `PublicationIntent` ONLY when OpenViking confirms the exact `target_sha256`.
       - When OpenViking or source sync returns an error, returns `200 OK` (or structured status with `retry_triggered: true`, `retry_error` sanitized, `queued: false`) OR recomputes `TaskContinuitySummary` so the caller sees `search_index: failed|queued|pending` while `git_commit` and `hub_spec_publication` remain untouched and `acceptance_status` remains `accepted`.
     - Re-computes and returns `{queued, retry_triggered, already_indexed, source_name, retry_error, continuity}` so repeated retries from any session are completely idempotent.

### 3. Standardized ADR Reference Resolver & Cross-Entity Traceability (`internal/api/adr_refs.go`)

#### 3.1 Grammar for `adrs.affects_c4`

Supported canonical structured forms (case-insensitive prefix, trimmed whitespace):
- `repo:<repo_id>` -> repository architecture URL via `CanonicalRepoArchitectureURLForRepo(repoID, repos)`
- `c2:<repo_id>:<container_id>` -> `<repoArchURL>?view=c3&container=<container_id>#c3-components`
- `c3:<repo_id>:<component_id>` -> `<repoArchURL>?view=c3[#c3-components]` (adding `&container=<cid>` when the manifest declares `container_id` for that component)
- `spec:<repo_id>:<slug>` -> `CanonicalSpecURLForRepo(repoID, slug, repos)` (if `<repo_id>` is empty, `CanonicalSpecURL("", "", slug)`)

**Backward Compatibility for Bare IDs:**
When an entry has no recognized `<kind>:` prefix, `ResolveADRC4Ref` resolves it deterministically against `adr.RepoName`, `adr.ProjectID`, registered `repos` (and their parsed `ArchitectureJSON`), and `specs`:
1. Exact match (case-insensitive) against a registered `repo.RepoID` or `repo.RepoSlug` in the ADR's project -> `kind = "repo"`, canonical repo architecture URL.
2. Exact match against a C2 `container.id` in the ADR's `repo_name` (or uniquely in the project's repositories) -> `kind = "c2"`, container-filtered C3 architecture URL.
3. Exact match against a C3 `component.id` in the ADR's `repo_name` (or uniquely in the project's repositories) -> `kind = "c3"`, C3 architecture URL.
4. Exact match against a spec `slug` in the ADR's `repo_name` (or uniquely in the project) -> `kind = "spec"`, canonical spec URL.
5. No safe match -> `Resolved = false`, `URL = ""`, rendered as a plain non-clickable badge (never broken links, never unescaped or external URLs).

**Security (Fail-Closed):**
- Reject any raw segment containing `://`, `javascript:`, `data:`, `..`, `\`, control characters, or leading `//` before URL formatting; always return site-relative paths starting with `/` escaped via `url.PathEscape` / `url.QueryEscape`.

#### 3.2 `adrs.ticket_key` Resolution

`ResolveADRTicketURL(ctx, repo, projectID, ticketKey)`:
1. Normalize `ticketKey = strings.TrimSpace(ticketKey)`. If empty or unsafe, return `""`.
2. Try `repo.GetTaskByProjectTicket(ctx, projectID, ticketKey)` when `projectID != ""`.
3. Fallback to `repo.ListTasks(ctx, store.TaskFilter{Query: ticketKey, Limit: 25})` selecting an exact `strings.EqualFold(t.TicketKey, ticketKey)` match (preferring same `ProjectKey`).
4. If task found: use `resolveCanonicalTaskURL(ctx, repo, task)` when unambiguous, else `"/tasks/" + url.PathEscape(task.ID)`.
5. If no task found: return `""` (plain non-clickable badge on `/adrs/{id}`).

#### 3.3 Cross-Page ADR Integration

- **`/adrs/{id}` (`internal/api/ui_adrs.go`, `internal/api/views/adrs.templ`):**
  - Replace raw `AffectsC4 []string` display with resolved `AffectsC4Links []views.ADRC4RefView{Raw, Kind, Label, URLPath, Resolved}` so resolved references render as clickable `<a>` badges and unresolved ones render as plain badges.
  - Populate `TicketURLPath` on `ADRDetailPageData` so the passport `Тикет` field renders as a clickable link to the resolved task URL when found.
- **`/tasks/{id}` & `/<project>/tasks/<key>` (`internal/api/thread_page_view.go`, `internal/api/views/thread.templ`):**
  - Compute `Continuity` via `service.NewTaskContinuityService(deps.Repo).BuildSummary(...)` and render:
    1) **Continuity Summary card** (`data-task-continuity="true"`): active vs. historical decision with snapshot refs and page link, latest verification check, allowed next step + direct action link (to B's open page when open), eligible actors, final commit card for done tasks, and explicit missing-confirmation callouts for legacy tasks.
    2) **Completion Facts card** (`data-completion-facts="true"`): separate Work Acceptance vs. Search Availability badges, the 3 verifiable facts (`git_commit`, `hub_spec_publication`, `search_index`) with repo, commit SHA, spec revision/SHA, confirmation source, error details, and an idempotent CSRF-protected retry form/button (`POST /tasks/{id}/sync-index`) when `retryable` is true and viewer is `member`/`admin`.
  - Load relevant ADRs matching `task.TicketKey` (case-insensitive), bound spec (`spec:<repo>:<slug>` / bare `<slug>`), or primary repo (`repo:<repo>`), deduplicated by `ADR.ID`, sorted deterministically, and rendered as clickable links to `/adrs/{id}` in the task sidebar/context card (`data-task-adrs="true"`).
- **`/specs/{slug}` & `/<project>/<repo>/specs/<slug>` (`internal/api/specs_page.go`, `internal/api/views/spec_detail.templ`):**
  - Query `deps.Repo.ListADRs` scoped to the spec's project/repo and match ADRs whose `affects_c4` references `spec:<repo>:<slug>`, bare `<slug>`, or any linked C2 container / C3 component from `buildSpecArchLinks`. Render a "Связанные ADR" section (`data-spec-adrs="true"`) linking to `/adrs/{id}` with ADR number, status badge, and title.
- **`/architecture` & `/<project>/<repo>/architecture` (`internal/api/architecture_page.go`, `internal/api/views/architecture.templ`):**
  - Load project/repo-scoped ADRs via `deps.Repo.ListADRs` and attach matching ADRs (`repo:<repo>`, `c2:<repo>:<cid>`, `c3:<repo>:<compID>`, bare IDs, or `adr.RepoName == repo_id`) to `ArchRepoCard.ADRs`, `ArchC3Component.ADRs`, and a focus-level `RelevantADRs` list (`data-arch-adrs="true"`), all linking to `/adrs/{id}`.

#### 3.4 ContextPack ADR Selection (`internal/contextpack/pack.go`)

- Extend `contextpack.Request` with optional fields:
  - `TicketKey string \`json:"ticket_key,omitempty"\``
  - `C4Ref string \`json:"c4_ref,omitempty"\``
  - `C4Refs []string \`json:"c4_refs,omitempty"\``
- In `resolveTaskAndSpec`, preserve resolved `task` (`TicketKey`, `ProjectKey`) so `Assemble` automatically derives:
  - `ticketKey`: explicit `req.TicketKey`, else `resolved.task.TicketKey`
  - `c4Refs`: explicit `req.C4Ref` + `req.C4Refs`, plus derived `spec:<repo>:<slug>`, bare `<slug>` (when `out.Spec != nil`), and `repo:<repo>` (when `repoName != ""`).
- In step 6 of `Assemble`, query `ADRStore.ListADRs` in priority order (strictly within `ProjectID` / `RepoName` scope, capped at 5 deduplicated ADRs):
  1. By `TicketKey` (when non-empty),
  2. By each normalized `C4Ref` candidate (both structured prefix form and bare ID for backward compatibility),
  3. By `Query` (remaining slots up to 5),
  4. Fallback to project/repo-level ADRs when no targeted or query hits were found.

### 4. CLI Output (`cmd/ctx/agent_close.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/team_task.go`, `internal/ctxclient/agent_ops.go`)

- `ctx agent close`: after `PATCH /api/v1/tasks/{id}`, fetch `GET /api/v1/tasks/{id}/continuity` (best-effort; never breaks close if endpoint unavailable) and display the 3 completion facts (`git_commit`, `hub_spec_publication`, `search_index`), work acceptance vs. search availability, and continuity final commit summary (and include `continuity` in `--json` output when fetched).
- `ctx agent finish`: in `FinishChangeResult` and `AgentFinishCmd` output, when bound to a task and Hub is reachable, fetch `GET /api/v1/tasks/{id}/continuity` and display the 3 completion facts + continuity summary (preserving existing JSON fields and adding optional `continuity`).
- `ctx agent team-task`:
  - `ctx agent team-task open`: enrich output (or support `--continuity` / include `continuity` block from `GET /api/v1/tasks/{id}/continuity`) so an engineer opening a task by project + ticket key in a fresh session immediately sees the exact same continuity summary and completion facts as Web UI (`adea3ba4`, `0e838558`).
  - Add `ctx agent team-task continuity --project <p> --ticket <t>` (or `--task <id>`) and `ctx agent team-task sync-index --project <p> --ticket <t>` (or `--task <id>`) calling `GET /api/v1/tasks/{id}/continuity` and `POST /api/v1/tasks/{id}/sync-index` with human-readable and `--json` output.

## Code Map

| Files | Responsibility |
| --- | --- |
| `internal/service/task_continuity_service.go` | Pure read-time computation of `TaskContinuitySummary` (`adea3ba4`) and `TaskCompletionFacts` (`0e838558`) over existing `store.Repository` ports |
| `internal/service/task_continuity_service_test.go` | Unit tests for snapshot A->B supersession, open B page link, completed commit summary, legacy missing confirmations, 3 completion facts, stale-version/other-repo rejection, queued vs confirmed |
| `internal/api/routes_task_continuity.go` | Huma v2 `GET /api/v1/tasks/{id}/continuity`, `POST /api/v1/tasks/{id}/sync-index`, and CSRF-protected browser `POST /tasks/{id}/sync-index` |
| `internal/api/routes_task_continuity_test.go` | HTTP API tests for auth, ACL, continuity JSON, idempotent repeated sync-index retries, single commit & single close report preservation, fail-closed secret scan |
| `internal/api/routes_adrs.go` | Single-line wiring call `registerTaskContinuityRoutes(api, deps)` inside `registerADRRoutes` |
| `internal/api/adr_refs.go`, `internal/api/adr_refs_test.go` | Standardized `affects_c4` (`repo:`, `c2:`, `c3:`, `spec:`, bare fallback) and `ticket_key` canonical URL resolver, plus fail-closed safety & matching helpers |
| `internal/api/ui_adrs.go`, `internal/api/views/adrs.templ`, `internal/api/views/adrs_templ.go` | Clickable `affects_c4` and `ticket_key` badges on `/adrs/{id}` |
| `internal/api/thread_page_view.go`, `internal/api/views/thread.templ`, `internal/api/views/thread_templ.go` | Continuity summary, 3 completion facts + retry button, and relevant ADRs on `/tasks/{id}` |
| `internal/api/specs_page.go`, `internal/api/views/spec_detail.templ`, `internal/api/views/spec_detail_templ.go` | Relevant ADRs section on `/specs/{slug}` and `/<project>/<repo>/specs/<slug>` |
| `internal/api/architecture_page.go`, `internal/api/views/architecture.templ`, `internal/api/views/architecture_templ.go` | Relevant ADRs on `/architecture` and `/<project>/<repo>/architecture` |
| `internal/contextpack/pack.go`, `internal/contextpack/pack_test.go` | `TicketKey` and `C4Ref`/`C4Refs` ADR selection with structured + bare fallback |
| `cmd/ctx/agent_close.go`, `cmd/ctx/agent_close_test.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/team_task.go`, `cmd/ctx/team_task_test.go`, `internal/ctxclient/agent_ops.go` | CLI rendering of completion facts, continuity summary, and `team-task continuity` / `sync-index` |
| `api/openapi.json`, `internal/hubclient/client_gen.go` | Regenerated OpenAPI 3.0/3.1 spec and typed client via `make gen-hubclient` |

## Verification Strategy

| Scenario | Task | Verification |
| --- | --- | --- |
| Snapshot A approved -> snapshot B current (`adea3ba4` acceptance), open B page link, eligible actors | 1, 2, 4, 6 | `go test -race -run TestTaskContinuity ./internal/service ./internal/api ./cmd/ctx` |
| Completed task switches summary to final commit; legacy task reports missing confirmations | 1, 2, 4 | `go test -race -run TestTaskContinuity ./internal/service ./internal/api` |
| 3 completion facts (`0e838558` acceptance): Git + Hub ok, index down -> queued/pending; 2x retry idempotent (1 commit, 1 close report); stale version & other repo do not close pending | 1, 2, 4, 6 | `go test -race -run TestCompletionFacts\|TestTaskSyncIndex ./internal/service ./internal/api ./cmd/ctx` |
| Structured `affects_c4` (`repo:`, `c2:`, `c3:`, `spec:`), bare ID fallback, `ticket_key` resolution, fail-closed unsafe ref rejection | 3 | `go test -race -run TestResolveADR ./internal/api` |
| Clickable badges on `/adrs/{id}`; relevant ADRs on `/tasks/{id}`, `/specs/{slug}`, `/architecture`; zero inline `style=""` & strict CSP | 4 | `go test -race -run TestADR\|TestThread\|TestSpec\|TestArchitecture ./internal/api` |
| ContextPack selects ADRs by `TicketKey` and `C4Ref` (structured + bare) within project scope | 5 | `go test -race -run TestAssemble.*ADR ./internal/contextpack` |
| Full project gates, OpenAPI parity, and C3 architecture fitness | 7 | `make templ && make gen-hubclient && make check && ctx agent arch check --dir .` |

## Spec Change Log

- 2026-12-11. Placed client-side continuity DTOs (`TaskContinuityView`, `TaskSyncIndexResult`) in `internal/ctxclient/agent_ops.go` instead of importing `internal/service` from `cmd/ctx`, preserving C3 boundaries in `openspec/architecture.yaml` (`violations=0`). Wired browser `POST /tasks/{task_id}/sync-index` from `registerADRUIRoutes` in `internal/api/ui_adrs.go` and passed thread continuity/ADR extras via a bounded `sync.RWMutex` map inside `internal/api/thread_page_view.go` to keep `internal/api/page_templates.go`, `internal/api/server.go`, and `internal/api/tasks.go` untouched.

## Review Triage Log

- 2026-12-11. Blind Hunter self-review. `intent_gap=0`, `bad_spec=0`, `patch=3` (2 medium, 1 low), `defer=1` (pre-existing untouched test), `reject=0`.
  - Patched `internal/api/routes_task_continuity.go`: hardened `sanitizeRetryError` to strip URL userinfo and redact bearer/token/password/secret fragments before surfacing retry errors; modernized `errors.As` to `errors.AsType[huma.StatusError]`.
  - Patched `internal/api/adr_refs.go` & `internal/api/adr_refs_test.go`: tightened bare short-name matching in `adrMatchesRepo` so bare refs do not cross project boundaries (`beta/api` vs `acme/api`), with regression test `TestADRMatchesRepo_BareShortNameRespectsProjectIsolation`.
  - Patched `internal/service/task_continuity_service.go` & `internal/ctxclient/agent_ops.go`: resolved `gofmt`, `modernize` (`strings.CutPrefix`, `slices.Backward`), and `perfsprint` warnings so `golangci-lint` reports 0 issues across all modified and new files.
  - Deferred (pre-existing on base commit `8cc0fb92`, outside `owned_paths`): untouched `internal/contextpack/layered_wiring_test.go:191` (`TestAssemblePhasePathScopeLayeredBudgetAndADRs`) fails because Wave 1 `UpsertRepository` backfills `project_id = "org"` from `"org/payments"` while the test queries `ProjectID: "proj-pay"`; also untouched `internal/api/wave_graph_svg.go:309` and `internal/ctxclient/daemon_health_test.go:207` have pre-existing repo-wide linter findings (`--new-from-rev=HEAD` reports 0 issues).
