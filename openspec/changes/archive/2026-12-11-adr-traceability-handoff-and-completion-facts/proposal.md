---
wave: 4
owned_paths:
  - internal/service/task_continuity_service.go
  - internal/service/task_continuity_service_test.go
  - internal/api/routes_task_continuity.go
  - internal/api/routes_task_continuity_test.go
  - internal/api/routes_adrs.go
  - internal/api/adr_refs.go
  - internal/api/adr_refs_test.go
  - internal/api/ui_adrs.go
  - internal/api/views/adrs.templ
  - internal/api/views/adrs_templ.go
  - internal/api/thread_page_view.go
  - internal/api/views/thread.templ
  - internal/api/views/thread_templ.go
  - internal/api/specs_page.go
  - internal/api/views/spec_detail.templ
  - internal/api/views/spec_detail_templ.go
  - internal/api/architecture_page.go
  - internal/api/views/architecture.templ
  - internal/api/views/architecture_templ.go
  - internal/contextpack/pack.go
  - internal/contextpack/pack_test.go
  - cmd/ctx/agent_close.go
  - cmd/ctx/agent_close_test.go
  - cmd/ctx/agent_cmd.go
  - cmd/ctx/team_task.go
  - cmd/ctx/team_task_test.go
  - internal/ctxclient/agent_ops.go
  - api/openapi.json
  - internal/hubclient/client_gen.go
---
# Proposal: ADR Traceability, Task Continuity Summary, and Verifiable Completion Facts (Wave 4)

## Why

Three concrete operational and traceability gaps remain across CTX Hub, Web UI, ContextPack, and CLI:

1. **Task completion conflates Git commit, Hub spec publication, and OpenViking search indexing (`0e838558`).** When a task is closed after review, the commit may already exist in Git and the specification revision may already be saved in CTX Hub while OpenViking is temporarily degraded or still processing a queued job. Today neither `/tasks/{id}` nor the CLI distinguishes these three facts, making it hard to see what teammates can already read, what is not yet searchable, and which retry is safe without duplicating commits or close reports.
2. **Task handoff and continuity across sessions require manual timeline archaeology (`adea3ba4`).** When an engineer or agent resumes a task after a restart or handoff, the thread may contain an approved plan, verification admissions, and multiple review/checkpoint pages. From raw timestamps alone it is unclear which decision applies to the current snapshot, whether an older approval became historical after a newer snapshot appeared, which open review page belongs to the current snapshot, what next step is permitted, and who can perform it.
3. **ADRs are disconnected from C1-C4 architecture, specifications, tasks, and ContextPack selection.** Although `adrs` already store `affects_c4` and `ticket_key`, `/adrs/{id}` renders them as plain unlinked text, while `/tasks/{id}`, `/specs/{slug}`, and `/architecture` do not surface relevant ADRs, and `internal/contextpack/pack.go` does not pass `C4Ref` or `TicketKey` when selecting ADRs.

## What Changes

1. **Verifiable Completion Facts & Idempotent Index Retry (`0e838558`):**
   - Implement read-time computation of three explicit completion facts inside `internal/service/task_continuity_service.go` using existing `store.Repository` ports (no database migrations):
     1) `git_commit` (`confirmed` | `missing`, with `repo_id`, `branch`, `commit_sha`, `source`, `confirmed_at`);
     2) `hub_spec_publication` (`confirmed` | `pending` | `failed` | `missing`, with `repo_id`, `spec_slug`, `revision`, `sha256`, `source`, `confirmed_at`);
     3) `search_index` (`confirmed` | `queued` | `pending` | `failed` | `not_applicable`, with `repo_id`, `viking_uri`, `target_sha256`, `indexed_sha256`, `source`, `last_error`, `confirmed_at`).
   - Enforce strict version and repository matching for `search_index`: only a confirmed `URIOwnership` record whose `confirmed_sha256` equals the task's target spec `sha256` (and belongs to the target repository/URI) transitions `search_index` to `confirmed`. Queued intents remain `queued` (distinct from search readiness), and delayed events for older versions or syncs of unrelated repositories never close a pending state.
   - Keep work acceptance status (`acceptance_status`) strictly separate from search availability (`search_availability`).
   - Expose `POST /api/v1/tasks/{id}/sync-index` (Huma v2) to idempotently trigger existing source synchronization / OpenViking publication retry without creating additional commits, mutating task status/revision, or duplicating execution/close reports.
2. **Computed Task Continuity & Decision Summary (`adea3ba4`):**
   - Compute a single read-time `TaskContinuitySummary` in `internal/service/task_continuity_service.go` from existing records (`tasks`, `action_pages`, `workflows`, `specs`/`spec_revisions`, `admissions`, `task_messages`, `task_handoffs`, `agent_leases`, `actors`) and expose it via `GET /api/v1/tasks/{id}/continuity`.
   - Identify the current snapshot vs. historical snapshots: if snapshot A was approved and a newer snapshot B exists, mark B as current, A's decision as historical with its page link, require review for B, and link directly to the open review/checkpoint page for B when one exists.
   - Report the allowed next step, eligible actors, latest verification admission (snapshot + result), final commit link for completed tasks, and explicit `missing_confirmations[]` for legacy tasks lacking snapshot metadata.
   - Render both the continuity summary and the 3 completion facts on `/tasks/{id}` (and `/<project>/tasks/<key>`) and in CLI commands (`ctx agent close`, `ctx agent finish`, `ctx agent team-task`).
3. **End-to-End ADR Traceability Across C1-C4, Specs, Tasks, and ContextPack:**
   - Add `internal/api/adr_refs.go` to parse and resolve structured `affects_c4` references (`repo:<repo_id>`, `c2:<repo_id>:<container_id>`, `c3:<repo_id>:<component_id>`, `spec:<repo_id>:<slug>`) with deterministic backward-compatible resolution for bare IDs, plus `ticket_key` resolution to canonical task URLs (`/tasks/{id}` or `/<project>/tasks/<key>`).
   - Make `affects_c4` and `ticket_key` badges clickable on `/adrs/{id}` (`internal/api/ui_adrs.go`, `internal/api/views/adrs.templ`), keeping unresolved references as safe plain badges.
   - Surface relevant ADRs with links to `/adrs/{id}` on `/tasks/{id}`, `/specs/{slug}` (and `/<project>/<repo>/specs/<slug>`), and `/architecture` (and `/<project>/<repo>/architecture`).
   - Extend `internal/contextpack/pack.go` to accept and derive `C4Ref`/`C4Refs` and `TicketKey` when querying `ADRStore.ListADRs`, supporting both structured `affects_c4` forms and bare legacy IDs.

## Boundaries & Constraints

- **Pure Go 1.26+ & Two Binaries:** All changes stay in pure Go (`cmd/ctx`, `cmd/ctx-serve`, `internal/...`) and `a-h/templ` SSR views; no Node.js, Bun, TypeScript, or Python runtimes.
- **Zero Store Schema / Interface / Architecture Manifest Churn:** Do NOT modify `openspec/architecture.yaml`, `internal/store/migrations/*`, `internal/store/schema/schema.sql`, `internal/store/interface.go`, or `internal/api/tasks.go`. All continuity and completion-fact queries operate strictly through existing `store.Repository` ports.
- **C3 Boundary Compliance:** `internal/service/task_continuity_service.go` imports only `contracts`, `store`, and Go stdlib (no `openviking` or `jobs`). `POST /api/v1/tasks/{id}/sync-index` lives in `internal/api/routes_task_continuity.go` (registered from `internal/api/routes_adrs.go`) where `deps.Enqueue`, `deps.OV`, `deps.Scanner`, and `jobs` are already allowed by `openspec/architecture.yaml`.
- **OpenViking AGPL-3.0 & Governance Boundary:** Agents never write directly to `viking://resources/`; any retry publication passes through `control-plane` governance and the fail-closed secret scanner.
- **Security, ACL, CSP, and Privacy:** Respect existing HTTP/Huma authentication, `action_pages`/`task_messages` ACL visibility, CSRF protection on browser POST actions, strict CSP with zero inline `style=""`, fail-closed URL validation (relative paths only), and zero raw secrets or PII in logs, errors, or API payloads.
- **Hermetic Tests:** All tests use `t.TempDir()`, `CTX_HOME`, `HOME`, and in-memory stores without touching host `~/.ctx` or active `.worktrees/`.

## Non-Goals

- Changing PostgreSQL schema, adding Goose migrations, or altering `store.Repository` method signatures.
- Introducing a new approval workflow, automatic assignee reassignment inside the read-only continuity summary, or automatic Git push/commit operations during index retry.
- Multi-repository / multi-spec batch completion tracking beyond the primary repository and bound specification scope of release 1 (`0e838558`).
- Redesigning the `/adrs` catalog list or modifying `openspec/architecture.yaml`.
