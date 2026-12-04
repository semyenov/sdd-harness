# Design: Task Workspace on OpenTUI

## Visual and Interaction Model

The home screen centers the SDD Harness wordmark and a single focused composer. It identifies the current task and selected agent next to the input. Sending a prompt or selecting a task opens a session with its tab, transcript, and bottom composer. Agent responses, user messages, and tool activity have distinct treatments. A sidebar on wide terminals provides task context with links to Documents, Checklist, Changes, and Checks.

`Ctrl+P` opens a centered command palette. `Ctrl+O` opens a separate searchable task picker with repository, ticket, and phase per result. Slash commands expose the same actions directly in the composer. `Ctrl+X` is a leader for common actions such as `n` for New task, `l` for Tasks, and `b` for the sidebar. `Tab` cycles agents when the composer owns focus. The inspector occupies the right side at 100 columns or wider and temporarily takes the main area at narrower sizes. `Escape` closes the topmost view or cancels an active operation. Preserve focus, drafts, and transcript scroll positions when navigating.

All pickers use the same search field, panel background, and selection highlight. The command palette groups unfiltered actions by Workspace, Task, and Session. Each picker describes what it searches, and the task picker searches task metadata.

The inspector keeps four separate sections. `Documents` lists the proposal, design, capability specs, and the pinned spec when available. `Checklist` shows only actionable items parsed from `tasks.md`, grouped by heading and with completion counts. `Changes` shows tracked and untracked paths, with worktree and branch in view. `Checks` distinguishes individual runs, a complete run, a stale result, and a published admission. The active task stays visible while inspecting another section. Task switching restores that task's draft and transcript.

Open tasks occupy session tabs. `Ctrl+Tab` and `Ctrl+Shift+Tab` move between them. `Ctrl+X` then `W` closes the active tab and `Ctrl+Shift+T` restores the last closed tab with its draft and transcript. Closing a tab leaves any running operation attached to its task. The context sidebar exposes specific files and check results. Opening an item gives its document the main pane so spec prose and unified diffs have room to read. On a narrow terminal, Escape returns from the document to the inspector. Tool activity appears as compact expandable rows in the transcript. A completion updates the original row even when other messages have arrived.

## Operator journey

At first launch, an empty workspace offers Create task. With existing work, the home composer names its current task and Ctrl+O opens the portfolio. Creating a task collects its repository and title, with optional ticket and rationale. A single managed repository is preselected. With several repositories, Escape returns to the picker with the form draft intact. Closing and reopening the form restores its entries until creation succeeds or the process exits. Successful creation opens the resulting task in the conversation view. Returning to an open task restores its conversation and draft for this process.

The footer exposes one next action, available by mouse or Ctrl+R. During specification it opens validation issues or starts the existing transition to the code worktree. During implementation the operator uses the checklist, inspects changed files, and runs the full check plan. A failed result opens the first failing step's output. A stale or partial result leads to full verification. A verified task opens its results for review. Checks retains explicit rerun controls. Escape returns through the reading pane to the task. While an operation runs, its cancel control stays in the composer.

Background failures stay with their task. Its tab and picker entry flag an unseen failure until the operator visits it. The session keeps the error in its transcript. Discovery updates the inventory without overriding a newer navigation decision.

## Runtime and Ownership

OpenTUI and Solid own rendering, focus, selection, and drafts. The Go executable owns Git resolution, worktree and session metadata, spec validation and pinning, checks, the agent subprocess lifecycle, MCP/hook configuration, and control-plane requests. OpenViking remains an unmodified service accessed over HTTP or MCP at the existing boundary. Shared writes remain subject to control-plane governance.

`ctx tui --opentui` owns a local JSON Lines bridge on a Unix socket in a process-private directory. The Go launcher supplies the socket path and terminal environment to Bun. The socket supports reconnects while the launcher is alive. The same protocol is available over stdio for integration tests. The first request is `hello` with `params.version: 1`. A request contains `id`, `method`, and `params`. A reply contains that `id` and either `result` or `error` with a stable `code` and user-safe `message`. An asynchronous event contains `operation_id`, `task_id`, `seq`, `kind`, and `payload`. Authentication comes from existing Go configuration and stays in the Go process. Raw prompts and confidential output stay out of logs and audit records.

The workspace provides `tasks.list`, `task.read`, `task.create`, `task.advance`, `task.toggle`, `task.document`, `git.diff`, `agent.start`, `operation.cancel`, and `checks.run`. Expose the identifiers already used by task discovery where they are stable. Store conversation references by worktree, task, and agent in a Git-excluded local directory. Each operation captures its original task ID and snapshot at initiation. Results may update that task's state after navigation. A cancelled operation has one terminal outcome. A connection loss marks active operations unknown. On reconnect, reload the active task and refresh other tasks on selection. A mutation requires an explicit retry.

Agent launches in the preview wire the control-plane MCP endpoint. Pi Go requires the harness-patched binary and its project configuration in `.pi-go/config.json`. Its embedded turns use JSON mode so the adapter can capture the session ID, text deltas, and tool activity. The Go bridge scans prompts before starting any agent.

Only the selected, validated OpenSpec change can be bound when advancing a task. A single-step run remains diagnostic. Completion requires a full plan and a result bound to the task, plan digest, clean commit SHA, and pinned spec SHA. The bridge must recheck the inputs before exposing completion. The preview displays matching existing admission records, and admission creation remains with the established harness workflow.

## Rollout

Use the standalone prototype to review keyboard flow, density, and resize behavior with deterministic data. Build the production bridge only after approval. Keep the integrated client opt-in until task selection, spec and Git inspection, chat, cancel, and checks work with real CLI adapters and preserved stage semantics. Rollback during preview consists of selecting the existing `ctx tui` entry point.

Within Documents, / filters paths in the current task. Reading a match and returning keeps the filter and selection. Escape clears the filter before leaving the inspector.
