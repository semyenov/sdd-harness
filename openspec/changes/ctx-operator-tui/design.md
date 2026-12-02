# Design: Full-Lifecycle Interactive Operator TUI (`ctx tui`) on Charm v2

## 1. Architecture and Package Boundaries

The TUI lives under `internal/tui/` and shares an extracted `internal/ctxclient/` package covering `control-plane` REST/SSE, native `git` operations, local OpenSpec scaffolding/task tracking, `.harness/checks.json` execution, and agent session wiring so both one-shot `ctx` subcommands and `ctx tui` execute identical logic without duplication:

```
cmd/ctx/main.go
  |-- CLI commands (status, sync, search, spec, proposal, worktree, chat, tui)
  v
internal/ctxclient/
  |-- client.go             # Typed HTTP client for control-plane REST endpoints
  |-- sse.go                # Reconnecting SSE reader using github.com/tmaxmax/go-sse
  |-- worktree.go           # git worktree list/prepare/remove, .context/ phase switch & drift sync
  |-- git.go                # Native git status, diff, stage, commit, merge-tree conflict check
  |-- openspec_workflow.go  # Scaffold new OpenSpec change, parse/toggle tasks.md checklist
  |-- chat.go               # harnessd auto-start, git-excluded hook config writer, exec.Cmd builder
  v
internal/tui/
  |-- app.go                # Root tea.Model (v2), tab router, SSE loop, canvas/layer compositing
  |-- theme.go              # Crush/Glow-inspired adaptive Lip Gloss v2 palette (dark/light via BackgroundColorMsg)
  |-- markdown.go           # Glamour v2 deterministic Markdown renderer with theme sync and width caching
  |-- keymap.go             # Shared bubbles/v2 key.Binding definitions and contextual footer help bar
  |-- palette.go            # Floating Ctrl+K Command Palette over lipgloss.NewCanvas/NewLayer
  |-- modals.go             # Huh v2 wizards and Lip Gloss v2 composited SHA-256 confirm / form / toast overlays
  |-- tab_workbench.go      # [1] SDD Pipeline Stepper, tasks.md checklist, git status/diff/commit, quick actions
  |-- tab_specs.go          # [2] Local OpenSpec (scaffold/validate/archive) & Remote Specs (approve/pin)
  |-- tab_proposals.go      # [3] Proposal filter, Glamour preview, Create wizard, Admin SHA-256 approve/reject
  |-- tab_verify.go         # [4] Local .harness/checks.json runner, Admissions, live SSE Events, Redacted Audit
  |-- tab_search.go         # [5] Context search (query/zone/source + Glamour) & Sources sync/republish
  |-- tab_worktrees.go      # [6] Worktrees table, Prepare wizard, Phase switch, Agent ExecProcess, Cleanup
```

Strict isolation guarantees:
- `cmd/harness-hook`, `internal/hookwire`, and `internal/adapters/*` NEVER import `internal/tui`, `internal/ctxclient`, or any `charm.land/*` package. `cmd/harness-hook/stdlib_guard_test.go` remains unchanged and green.
- All Git operations in `internal/ctxclient/worktree.go` and `internal/ctxclient/git.go` invoke the native `git` binary via `os/exec.Command("git", ...)` with explicit argument slices (never shell interpolation and never `go-git`).
- OpenViking remains an external service behind `control-plane`; `ctx tui` never talks directly to OpenViking.

## 2. Charm v2 (`charm.land`) Dependencies and Visual Craft

Use the modern pure-Go **Charm v2** ecosystem hosted under `charm.land` in the root `go.mod`:
- `charm.land/bubbletea/v2` -- Elm-architecture runtime with Ultraviolet cell-diffing renderer, declarative `View() tea.View` (`AltScreen = true`, `MouseMode`), `tea.KeyPressMsg`, `tea.BackgroundColorMsg`, and `tea.ExecProcess` for native agent TTY handoff.
- `charm.land/lipgloss/v2` -- pure deterministic styling, rounded bordered panels, pill badges, `lipgloss.NewLayer` + `lipgloss.NewCanvas` for floating modal dialogs and the `Ctrl+K` Command Palette without clobbering underlying panes.
- `charm.land/bubbles/v2` -- `viewport`, `textinput`, `textarea`, `spinner`, `progress`, `help`, `key`.
- `charm.land/glamour/v2` -- deterministic Markdown rendering (`glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(w))` where `style` tracks `tea.BackgroundColorMsg` dark/light) for specs, proposals, `.context/brief.md`, and search snippets.
- `charm.land/huh/v2` -- rich interactive multi-field forms and confirmation wizards (Scaffold OpenSpec Change, Prepare Worktree, Create Proposal, Git Commit, Reject Proposal with Reason, SHA-256 Confirm).

Visual design principles (Crush/Glow-caliber terminal ergonomics):
- **Adaptive Dark/Light Theme (`theme.go`):** Reacts to `tea.BackgroundColorMsg` (`IsDark()`), choosing calibrated foreground/muted/accent/surface/border tokens and matching Glamour stylesheet (`"dark"` vs `"light"`).
- **Clear visual hierarchy:** Top status chrome with compact health dots (`CP`, `PG`, `OV`), SSE live counter badge, active worktree/branch/phase pill, and actor role pill; clean rounded bordered cards (`lipgloss.RoundedBorder()`) with active-pane border accent; structured empty states with actionable hints; compact contextual footer key hints + `Ctrl+K` Command Palette badge.
- **Composited overlays:** Modals, Huh v2 forms, Command Palette (`Ctrl+K`), and `?` Help Sheet render on top of the active workspace using `lipgloss.NewCanvas` / `lipgloss.NewLayer` with dimmed/framed borders instead of replacing the entire screen abruptly.

## 3. Control-Plane API and Store Additions

To support full Monitoring and Proposal governance in `ctx tui` without bypassing `control-plane`, add three Huma v2 operations and matching `store.Repository` methods (implemented in both `PGStore` and `MemoryStore`):

### 3.1 Reject Proposal (`POST /api/v1/proposals/{id}/reject`)
- **Auth / RBAC:** Requires authenticated `admin` actor (non-admin receives HTTP `403 Forbidden`; `viewer` blocked by existing mutating middleware).
- **Request body:**
  ```json
  {
    "expected_sha256": "<64-hex-sha256>",
    "reason": "Optional reviewer rationale"
  }
  ```
- **Behavior:**
  - Atomically updates `proposals` where `id = $1 AND status = 'pending' AND blob_sha256 = $2` setting `status = 'rejected'`, `reviewed_by = $actorID`, `reviewed_at = NOW()`.
  - Returns HTTP `404 Not Found` if missing, HTTP `409 Conflict` if already reviewed or SHA-256 mismatches.
  - Does NOT publish anything to `materials` or OpenViking `viking://resources/team/`.
  - Appends a `proposal.rejected` (`contracts.EventProposalRejected`) event to `events` (recording `proposal_id`, `sha256`, and optional truncated summary without secrets/PII).
- **Schema impact:** None required (`proposals.status` already allows `'rejected'` in `00001_initial.sql`). Add `contracts.EventProposalRejected = "proposal.rejected"`.

### 3.2 List Admissions (`GET /api/v1/admissions`)
- **Auth / RBAC:** Any authenticated actor (`admin`, `member`, `viewer`).
- **Query params:** `spec_id` (optional), `limit` (default `50`, max `200`).
- **Response:** `{"admissions": [contracts.Admission]}` ordered by `created_at DESC`.
- **Store method:** `ListAdmissions(ctx context.Context, specID string, limit int) ([]contracts.Admission, error)` (extending existing `ListAdmissionsBySpec` so empty `specID` returns latest admissions across all specs).

### 3.3 List Redacted Audit Events (`GET /api/v1/audit`)
- **Auth / RBAC:** Any authenticated actor (`admin`, `member`, `viewer`).
- **Query params:** `session_id` (optional), `decision` (optional: `allow`, `deny`, `block`, `warn`), `limit` (default `100`, max `500`).
- **Response:** `{"events": [contracts.AuditEvent]}` ordered by `occurred_at DESC`.
- **Security boundary:** Only returns columns stored in `audit_events` (`occurred_at`, `actor_id`, `agent_kind`, `session_id`, `phase`, `hook_event`, `tool_name`, `decision`, `reason`, `file_path`, `file_sha256`, `command_sha256`, `duration_ms`). Raw prompts, tool inputs, tokens, and PII are never stored or returned.
- **Store method:** `ListAuditEvents(ctx context.Context, filter AuditFilter) ([]contracts.AuditEvent, error)`.

## 4. End-to-End SDD Development Lifecycle in `ctx tui`

### 4.1 Screen Layout and Navigation Chrome

```
+------------------------------------------------------------------------------+
| sdd-harness  * CP OK  * PG OK  * OV OK | SSE live #42 | wt:feat [implement] |
+------------------------------------------------------------------------------+
| [1] Workbench  [2] Specs  [3] Proposals  [4] Verify  [5] Search  [6] Worktree|
+------------------------------------------------------------------------------+
| Pipeline: (ok) Spec -> (ok) Approve -> (*) Implement -> ( ) Verify -> ...    |
+-----------------------------------+------------------------------------------+
| Master List / Tasks / Git Files   | Detail / Glamour Markdown / Diff / Logs  |
| (rounded border, active accent)   | (scrollable viewport, contextual actions)|
+-----------------------------------+------------------------------------------+
| Toast / Status Banner (auto-clearing or inline error)                        |
| 1-6 tabs | Tab pane | Ctrl+K commands | c agent | r refresh | ? help | q quit|
+------------------------------------------------------------------------------+
```

Responsive sizing rules:
- Terminal width >= 108 cols: side-by-side split pane (38% master / 62% detail viewport).
- Terminal width < 108 cols: stacked vertical split (44% master / 56% detail) or zoomed detail pane toggled with `z` / `Tab`.
- Minimum graceful rendering down to `60x18` without panics or slice bounds errors.

### 4.2 Tab-by-Tab Full Lifecycle Design

1. **`[1] Workbench` (End-to-End SDD Pipeline Hub):**
   - Bound to the currently selected worktree (defaults to `--repo` / cwd if it is a worktree, switchable via `w` or tab `[6]`).
   - **Pipeline Stepper Bar:** Computes live stage status from local OpenSpec validation, pinned spec approval/drift state, `.context/session.json` phase, `tasks.md` completion ratio, `.harness/checks.json` / latest admission pass state, and git clean state:
     `Spec` -> `Approve` -> `Implement` -> `Verify` -> `Review` -> `Archive`.
   - **Contextual Next-Step Actions:**
     - `p`: **Switch Worktree SDD Phase** (`spec` / `implement` / `review`) via Huh v2 selector, updating `.context/session.json` and re-materializing `.context/brief.md` via `harness.MaterializeContext` (also exposed via `ctx worktree phase` helper in `ctxclient`).
     - `d`: **Sync Context / Resolve Drift** -- fetches latest pinned spec from `control-plane` (if online), updates `spec_sha256` / `spec_approved` / `spec_drifted = false`, and re-materializes `.context/{brief.md,spec.md}`.
     - `c`: **Launch Agent (`agy`, `codex`, `pigo`)** inside the active worktree via `tea.ExecProcess`.
     - `t`: **Run `.harness/checks.json`** verification steps asynchronously and show pass/fail summary.
     - `g`: **Git Commit Wizard** (Huh v2 form: stage-all toggle + commit message -> native `git add` + `git commit`).
     - `m`: **Merge Conflict Preview** via native `git merge-tree --write-tree <base> HEAD` (read-only, never mutates working tree).
   - **Sub-panels (`[` / `]`):**
     - **Tasks (`tasks.md`):** Auto-detects active OpenSpec change `tasks.md`, shows `bubbles/v2` progress bar (`done / total`), renders interactive checklist where `Space` toggles `- [ ]` / `- [x]` directly in `tasks.md` (when allowed by phase or local operator override confirmation) and right pane previews the change's `design.md` / `proposal.md` via Glamour v2.
     - **Git Status & Diff:** Left pane lists changed files from `git status --porcelain=v1`; right pane renders syntax-colored `git diff` (or untracked preview) for the selected file inside a scrollable viewport.

2. **`[2] Specs` (Local OpenSpec Authoring & Remote Specs):**
   - Sub-modes toggled with `m`: **Local OpenSpec** and **Remote Specs**.
   - **Local OpenSpec:**
     - Lists active changes under `<active-worktree>/openspec/changes/` with file counts and validation badge.
     - Right pane renders selected change's `proposal.md`, `design.md`, `tasks.md`, or delta `spec.md` with Glamour v2 (cycle document with `[` / `]`).
     - `n`: **Scaffold New OpenSpec Change** (Huh v2 wizard: change slug, capability name, title/why summary) creating a valid `openspec/changes/<slug>/{proposal.md,design.md,tasks.md,specs/<capability>/spec.md}` skeleton that passes `openspec.ValidateChange`.
     - `v`: Run `openspec.ValidateChange` / `openspec.ValidateAllActive` and display structured `[]openspec.Issue` diagnostics or green `OK`.
     - `x`: Confirm and run `openspec.ArchiveChange(worktreeRoot, changeName)` after passing validation, moving the change into `openspec/changes/archive/` and merging delta specs into `openspec/specs/`.
   - **Remote Specs (`control-plane`):**
     - Left pane: `GET /api/v1/specs` (`slug`, `status`, `rev`, short `current_sha256`, drift badge).
     - Right pane: Glamour v2 Markdown body (`GET /api/v1/specs/{slug}`) plus full SHA-256 and approval metadata.
     - `A`: **SHA-256 Approval Modal** (`admin` only) displaying `slug`, `revision`, and full `current_sha256`; calls `POST /api/v1/specs/{slug}/approve` with `409 Conflict` auto-reload.
     - `P`: **Pin Spec to Active Worktree** -- binds the selected remote spec into `.context/session.json` and re-materializes `.context/{brief.md,spec.md}`.

3. **`[3] Proposals` (Team Context Governance):**
   - `f` cycles status filter `pending` -> `approved` -> `rejected` -> `all`.
   - Left pane: proposals table (`kind`, `title`, `author_actor_id`, `status`, short `blob_sha256`, `created_at`).
   - Right pane: Glamour v2 rendered sanitized Markdown `body_text`, `spec_id`, full `blob_sha256`, review metadata.
   - `n`: **Create Proposal Wizard** (Huh v2 form for `member`/`admin`: kind `decision` / `note` / `spec_delta`, title, Markdown body, auto-linked `spec_id` from active worktree) calling `POST /api/v1/proposals`. Surfaces HTTP `422` secret-scan rejection cleanly without losing draft text.
   - `A` (`admin` + `pending`): **Approve Proposal Modal** displaying full `blob_sha256` and `viking://resources/team/decisions/<id>.md`; submits `POST /api/v1/proposals/{id}/approve`.
   - `X` (`admin` + `pending`): **Reject Proposal Modal** with optional reason input and full `blob_sha256`; submits `POST /api/v1/proposals/{id}/reject`.

4. **`[4] Verify & Live` (Checks, Admissions, SSE, Redacted Audit):**
   - Sub-views cycled with `[` / `]`:
     - **Checks (`.harness/checks.json`):** Loads `harness.LoadChecksPlan(activeWorktree)`, lists steps (`name`, `command`, `timeout`), runs all steps (`t`) or selected step (`Enter`) via `harness.RunChecks` in a background goroutine with spinner, displays pass/fail badges, durations, exit codes, and scrollable output, plus optional `Record Admission` (`R`, online non-viewer) sending `POST /api/v1/admissions` bound to current git `HEAD` SHA and pinned spec SHA.
     - **Admissions:** Table from `GET /api/v1/admissions` showing `created_at`, `repo@branch`, short `commit_sha`, `spec_sha256`, `PASS`/`FAIL` badge; detail pane lists each `CheckResult`.
     - **Live Events (SSE):** Ring buffer (max 500 events) hydrated from `GET /api/v1/events?since=0` and updated live via `go-sse` with `Last-Event-ID` and exponential backoff (1s -> 2s -> 4s -> 15s). Triggers targeted refreshes (`spec.updated` -> Specs + worktree drift; `proposal.created`/`proposal.rejected` -> Proposals; `context.updated` -> Proposals + Sources; `admission.recorded` -> Admissions).
     - **Redacted Audit:** Table from `GET /api/v1/audit` with decision filter (`a`: all / deny / block / allow) showing hashes, paths, hook events, tool names, decisions, reasons only.

5. **`[5] Search & Sync` (Context Search & Sources):**
   - Search bar focused with `/`, zone cycle `z` (`all`, `confirmed`, `team`), `Enter` executes `GET /api/v1/search`; right pane renders Glamour snippet + provenance (`viking_uri`, `source_version`, `blob_sha256`).
   - Sources sub-view (`s`): lists `GET /api/v1/sources` (`name`, `kind`, `enabled`, `last_synced_at`, `last_error`); actions `S` sync selected source, `Shift+A` sync all enabled sources, `R` confirmed OpenViking republish (`republish_openviking: true`). Disabled for `viewer`.

6. **`[6] Worktrees` (Worktree Lifecycle & Agent Handoff):**
   - Discovers worktrees via `git -C <repo> worktree list --porcelain`, enriched with `.context/session.json`, `.context/brief.md` drift detection, `git status` dirty count, and `harnessd` Unix socket health.
   - `Enter`: sets selected worktree as the active Workbench context and jumps to `[1] Workbench`.
   - `n`: **Prepare Worktree Wizard** (Huh v2 form: branch name, base ref defaulting to `HEAD`, phase `spec`/`implement`/`review`, optional remote spec slug, target parent dir) running `ctxclient.PrepareWorktree`.
   - `p`: **Switch Phase** (`spec` / `implement` / `review`) on selected worktree.
   - `c`: **Launch Agent Modal** (`agy`, `codex`, `pigo`, defaulting to `--agent`): ensures `harnessd` is running, writes git-excluded worktree hook config, hands terminal control via `tea.ExecProcess(cmd, onAgentExitMsg)`, and restores + refreshes TUI state on exit.
   - `D`: **Safe Worktree Remove** (`git worktree remove <path>`): checks `git status --porcelain` first; blocks removal of the main worktree or dirty worktrees unless the user explicitly confirms, preventing accidental data loss.

### 4.3 Global Command Palette (`Ctrl+K`)

Pressing `Ctrl+K` from any tab opens a floating Lip Gloss v2 composited fuzzy command palette listing lifecycle actions (e.g., `Scaffold OpenSpec Change`, `Validate OpenSpec`, `Archive OpenSpec Change`, `Switch Worktree Phase`, `Sync Spec Drift (.context)`, `Launch Agent (agy/codex/pigo)`, `Run Verification Checks`, `Git Commit Changes`, `Preview Merge Conflicts`, `Create Team Proposal`, `Approve Selected Spec`, `Prepare New Worktree`, `Sync Sources`, `Reconnect Control-Plane`), filtered live as the operator types and executed on `Enter`.

### 4.4 Security, RBAC, and Failure Handling

- **No secret leakage:** Bearer token is held in memory only for HTTP headers and child env for `ctx chat`/`harnessd`, never printed in the TUI header, modals, logs, or error banners.
- **RBAC awareness:** Calls `GET /api/v1/me` on startup. Governance actions (`approve`/`reject`) require `admin`; mutating context actions (`create proposal`, `sync`, `republish`, `record admission`) require `admin` or `member` (disabled for `viewer`). Server-side RBAC remains authoritative and HTTP `401`/`403`/`409`/`422` errors surface as clean dismissible banners.
- **Conflict handling (HTTP 409):** On stale SHA-256 or revision conflict during spec/proposal approval or rejection, the modal closes with an explicit conflict toast and automatically reloads the latest server revision and SHA-256.
- **Offline/degraded mode:** If `/health` or `/api/v1/me` fails at startup, `ctx tui` opens cleanly with `CP: offline` in the header. All local lifecycle operations (Workbench, local OpenSpec scaffold/validate/archive, `tasks.md`, git status/diff/commit/merge-tree, `.harness/checks.json`, worktree management, agent `tea.ExecProcess` handoff) remain fully usable, with `r` retrying control-plane connectivity.
- **Non-TTY safety:** If `ctx tui` is invoked without an interactive TTY (outside headless test mode), it returns a clear non-zero error directing the caller to scripted `ctx` subcommands instead of hanging.

## 5. Verification Strategy

- **API & Store tests:** Unit and HTTP integration tests in `internal/store/` and `internal/api/server_test.go` covering `POST /api/v1/proposals/{id}/reject` (admin success, viewer/member 403, stale SHA 409, no OpenViking publish), `GET /api/v1/admissions`, and `GET /api/v1/audit` (filters, ordering, redacted fields only).
- **`ctxclient` tests (`internal/ctxclient/*_test.go`):**
  - Mock HTTP + SSE server tests (including `Last-Event-ID` reconnect replay and proposal create/reject).
  - Real temporary git repository tests covering `ListWorktrees`, `PrepareWorktree`, `UpdateWorktreePhase`, `SyncWorktreeContext`, `RemoveWorktree` (including dirty guard), `GitStatus`/`GitDiff`/`GitCommit`/`GitMergeTreeCheck`, `ScaffoldOpenSpecChange`, `ParseTasks`/`ToggleTask`, and `BuildAgentCommand`.
- **TUI Model tests (`internal/tui/*_test.go`):** Pure deterministic Bubble Tea v2 `Update` + `View` tests (no real TTY needed) exercising:
  - Charm v2 `tea.View` rendering, `tea.BackgroundColorMsg` dark/light theme adaptation, Glamour Markdown rendering, responsive resize (`60x18` and `140x40`), tab switching (`1`-`6`), and `Ctrl+K` Command Palette filtering/execution.
  - Full SDD lifecycle on `[1] Workbench`: pipeline stage calculation, `tasks.md` toggle, git diff preview, phase switching, drift resolution, and local `.harness/checks.json` execution.
  - Local OpenSpec scaffold/validate/archive and remote SHA-256 approval (happy path, 409 conflict reload, non-admin RBAC block).
  - Proposal creation (including 422 secret-scan error display) + admin SHA-256 approve/reject.
  - SSE event ingestion, `Last-Event-ID` reconnect indicator, admissions/audit inspection without secrets.
  - Search + zone filtering + source sync/republish confirmation.
  - Worktree prepare, phase switch, `tea.ExecProcess` command construction for `agy`/`codex`/`pigo`, safe remove, and offline degraded mode.
- **Architecture guard:** `go test -race ./...` including `cmd/harness-hook/stdlib_guard_test.go`.
