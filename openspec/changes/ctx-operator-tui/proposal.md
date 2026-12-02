# Proposal: Full-Lifecycle Interactive Operator TUI (`ctx tui`) on Charm v2

## Why

Developers and team leads operating `sdd-harness` currently rely on raw JSON responses from one-shot `ctx` CLI commands (`ctx status`, `ctx spec list`, `ctx proposal list`, `ctx search`, `ctx sync`, `ctx worktree prepare`, `ctx chat`) plus manual `git` and shell steps. This fragments the Spec-Driven Development (SDD) workflow:

1. **Fragmented SDD lifecycle across tools:** Moving a change end-to-end from OpenSpec scaffolding (`phase=spec`), validation, remote SHA-256 spec approval, worktree phase transition (`spec -> implement -> review`), `tasks.md` tracking, git diff/commit inspection, `.harness/checks.json` verification, team proposal submission/review, OpenSpec archiving, and worktree cleanup requires stitching together a dozen separate CLI commands.
2. **Low visual clarity and observability:** Operators have no cohesive, high-craft terminal workbench rendering Markdown specifications cleanly, showing real-time `control-plane` / PostgreSQL / OpenViking health, SSE events (`spec.updated`, `context.updated`, `proposal.created`, `proposal.rejected`, `admission.recorded`), Stop-gate admissions, and redacted hook audit telemetry.
3. **High friction around agent sessions and governance:** Reviewing specifications or team proposals requires copying UUIDs, revisions, and 64-character SHA-256 hashes between commands, proposals cannot yet be rejected via API/CLI, and switching a worktree between SDD phases or refreshing `.context/` after spec drift requires manual re-preparation.

## What Changes

Introduce a pure-Go, full-lifecycle interactive terminal workbench (`ctx tui`) built on the modern **Charm v2 (`charm.land`)** stack (`charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`, `charm.land/glamour/v2`, `charm.land/huh/v2`) inside the existing `cmd/ctx` binary, backed by targeted read/governance endpoints on `control-plane`:

1. **New Capability `operator-tui` (`cmd/ctx` + `internal/ctxclient` + `internal/tui`):**
   - **Charm v2 High-Craft Terminal UI:** Built on `charm.land/bubbletea/v2` (Ultraviolet cell-diffing renderer, `tea.BackgroundColorMsg` dark/light detection, `tea.ExecProcess` agent handoff), `charm.land/lipgloss/v2` (deterministic Crush/Glow-inspired theme, rounded panels, status pills, `lipgloss.NewLayer`/`lipgloss.NewCanvas` floating modal overlays and fuzzy `Ctrl+K` Command Palette), `charm.land/glamour/v2` (syntax-aware Markdown rendering for specs, proposals, briefs, and snippets), and `charm.land/huh/v2` (structured multi-field wizards and SHA-256 confirmation forms).
   - **`[1] Workbench` (End-to-End SDD Pipeline):** Visual lifecycle stepper (`Spec -> Approve -> Implement -> Verify -> Review -> Archive`) for the active worktree/change with contextual next-step actions, interactive `tasks.md` checklist and progress bar, native `git status` / `git diff` / stage-and-commit wizard / `git merge-tree` conflict preview, worktree SDD phase switching (`spec` / `implement` / `review`), one-key `.context/` refresh to resolve spec drift, and direct agent launch (`agy`, `codex`, `pigo`).
   - **`[2] Specs` (Local OpenSpec Authoring & Remote Specs):** Local mode to scaffold a new OpenSpec change (`proposal.md`, `design.md`, `tasks.md`, `specs/<capability>/spec.md`), preview Markdown via Glamour v2, validate via `openspec.ValidateAllActive` / `ValidateChange`, and archive via `openspec.ArchiveChange`; Remote mode to inspect `GET /api/v1/specs`, approve with exact SHA-256 + revision modal (`admin`), and pin/refresh the spec in the active worktree.
   - **`[3] Proposals` (Create, Review, Approve, Reject):** Status-filtered (`pending`, `approved`, `rejected`, `all`) proposals queue with Glamour-rendered Markdown preview, interactive **Create Proposal** wizard (`POST /api/v1/proposals` with fail-closed secret scan feedback), and `admin` SHA-256 approve (`POST /api/v1/proposals/{id}/approve`) and reject (`POST /api/v1/proposals/{id}/reject`) modals.
   - **`[4] Verify & Live` (Checks, Admissions, SSE, Audit):** Interactive runner for `.harness/checks.json` steps in the active worktree with live progress and scrollable output, Stop-gate admissions table (`GET /api/v1/admissions`) with per-step check details, reconnectable SSE stream (`Last-Event-ID` via `go-sse`), and redacted hook audit telemetry (`GET /api/v1/audit`) with decision filters.
   - **`[5] Search & Sync` (Team Context & Sources):** Interactive query bar over `GET /api/v1/search` with zone (`all`, `confirmed`, `team`) and source filters plus Glamour snippet preview, alongside registered Git/Confluence sources (`GET /api/v1/sources`) with per-source sync, sync-all, and confirmed OpenViking republish (`POST /api/v1/sources/sync`).
   - **`[6] Worktrees` (Isolation, Handoff & Cleanup):** Native `git worktree list --porcelain` discovery enriched with `.context/session.json`, `.context/brief.md` drift status, and `harnessd` socket status; Huh v2 wizard to prepare new SDD worktrees; phase switcher; full-screen agent launch (`agy`, `codex`, `pigo`) via `tea.ExecProcess` (auto-starting `harnessd` and writing git-excluded hooks, cleanly suspending and resuming the TUI); and safe worktree removal (`git worktree remove`) with dirty-tree guard.
   - **Degraded/Offline Resilience:** When `control-plane` is unreachable or unauthenticated, `ctx tui` stays fully functional for local OpenSpec authoring/validation/archiving, `tasks.md` tracking, git status/diff/commit, `.harness/checks.json`, worktree management, and agent launch while showing a clear offline indicator and retry action.

2. **Delta Additions to `team-context-hub` (`internal/store` + `internal/api`):**
   - Add `POST /api/v1/proposals/{id}/reject` (admin only, exact `expected_sha256` optimistic concurrency check, optional `reason`, emits `proposal.rejected` event).
   - Add `GET /api/v1/admissions` (filterable by `spec_id` and `limit`) for viewing recent deterministic Stop-gate verification admissions.
   - Add `GET /api/v1/audit` (filterable by `session_id`, `decision`, and `limit`) returning redacted hook audit telemetry only.

## Non-Goals (Explicitly Excluded)

- No desktop GUI, Electron/React SPA, or web dashboard; the workbench stays strictly terminal-native inside `ctx`.
- No embedded PTY multiplexer inside TUI panes; interactive agents (`agy`, `codex`, `pigo`) run via full-screen `tea.ExecProcess` handoff so they retain native terminal fidelity and mouse/keyboard handling.
- No Node.js, TypeScript, or Python dependencies; all code remains 100% Go in the single `go.mod`.
- No changes to `cmd/harness-hook` dependencies (it stays strictly Go stdlib-only).
- No direct writes to OpenViking `viking://resources/` from `ctx tui`; all shared knowledge mutations continue to pass through `control-plane` governance.
- Existing non-interactive `ctx` subcommands (`status`, `sync`, `search`, `spec`, `proposal`, `worktree`, `chat`) remain backward-compatible and continue printing machine-readable output for scripts and CI.
