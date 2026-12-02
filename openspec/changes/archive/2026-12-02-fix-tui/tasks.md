# Tasks: fix-tui

## Phase 1: Task Linkage, Cyrillic Slug, and Multi-Repo Support

- [x] **1.1 Add task linkage fields and managed multi-repository registry config**
  - Extend `harness.SessionBinding` with `task_key`, `task_title`, `task_repo_name`, `task_repo_role`, `task_repo_path`, `task_doc_path`, `task_uri`, `target_repo_path`, and `agent_conversation_id`.
  - Extend `ctxclient.UserConfig` (and optional `.harness/workspace.json`) with non-secret `managed_repos` entries (`name`, `path`, `role`: `analytics`/`architecture`/`code`, `default_base_ref`).
- [x] **1.2 Implement Cyrillic transliteration, `AddTaskItem`, and multi-repo task creation/transition**
  - Update `ctxclient.NormalizeSlug` with deterministic Cyrillic-to-Latin transliteration.
  - Add `ctxclient.AddTaskItem` to append new `- [ ]` checklist entries to `tasks.md`.
  - Add `ctxclient.CreateRepoTask` (for `analytics`, `architecture`, and `code` repos) and `ctxclient.TransitionTaskToImplement` (creating/activating code worktree and materializing linked task docs into `.context/materials/`).

## Phase 2: Embedded In-TUI Agent Streaming Runner

- [x] **2.1 Implement streaming agent runner in `internal/ctxclient`**
  - Add `StartAgentTurn` supporting `agy` (`--print --output-format stream-json`), `codex` (`exec --json`), and `pigo` with explicit argument slices, hooks/MCP auto-wiring, NDJSON parsing, conversation ID capture, and `context.CancelFunc`.
- [x] **2.2 Build embedded `Chat` pane inside `internal/tui`**
  - Add per-task transcript buffer, live streaming viewport, prompt composer, cancel control, and automatic workspace refresh on turn completion without suspending the TUI.

## Phase 3: Task-Centric TUI Redesign and Navigation

- [x] **3.1 Redesign `internal/tui` home screen, stage pipeline, and mouse/keyboard controls**
  - Implement always-visible Left Rail (all active tasks/worktrees + analytics/architecture repo tasks with stage and ticket badges).
  - Implement Top Stage Pipeline bar (`Task -> Spec -> Implement -> Verify -> Done`) with explicit transition actions.
  - Replace hidden `[` / `]` sub-tabs with single-level `Chat`, `Spec & Tasks`, and `Files & Checks` views, predictable `Enter`, and `tea.MouseModeCellMotion` click/scroll handling.
  - Update New Task and Repo Settings modals to support task key linkage, target repository selection, and Cyrillic titles.

## Phase 4: Verification and Automated Tests

- [x] **4.1 Add automated unit and TUI tests for all OpenSpec scenarios**
  - Test Cyrillic slugging, multi-repo task creation/transition, `AddTaskItem`, streaming agent runner parsing/cancellation, and Bubble Tea v2 headless scenarios.
  - Run `go test -race ./...` and validate OpenSpec with `openspec.ValidateChange`.
