# Design: Rebuild the Operator TUI

## Architecture

Build a new Go Bubble Tea model behind the existing `tui.Run` entry point.
Own layout, input routing, commands, forms, and view state in `internal/tui`.
Use `ctxclient`, `openspec`, and `harness` for repository operations,
validation, agent execution, and checks. Use the existing control-plane client
for remote reads, mutations, and SSE. Scripted entry points keep their current
arguments, output formats, and workflow semantics.

## Task Workspace

Launching in a managed worktree opens its task. Launching in a repository
root focuses the task list. Highlight the focused row independently from the
active task. The task detail starts with the title, repository, branch, stage,
and one recommended action with its reason. Chat, Spec & Tasks, and Files &
Checks sit on the same level. On a wide terminal, show the list at the left
with a single divider. When the detail would have fewer than 48 columns,
show one pane at a time and provide a visible Tasks control in the detail.
Keep connection status and Commands on a single toolbar. Put New Task beside
the list heading. Show the Tasks switch in the single-pane detail. Mark the
selected view with brackets and the keyboard cursor with a separate pointer.
Use text as well as color to indicate the active view, focus, and errors.
Prefer the task title and action label when space is limited.

    ctx  Offline                                       [Commands Ctrl+K]
    Tasks (2)  [New Task] | Simplify TUI
    * Simplify TUI        | Spec / sdd-harness / feat/simplify-ux
      Spec - sdd-harness  | [Start implementation]
    Context assembly      | The specification passed validation.
      Implement - demo    | Chat  > [Spec & Tasks]  Files & Checks
                          | design.md  proposal.md  tasks.md
                          | Checklist - 0/1 complete
                          | [Add checklist item]
                          | [ ] Build task workspace

When opening a task for the first time, select Spec & Tasks for authoring,
Chat for implementation, or Files & Checks for verification. A worktree
without an active change can open its local files and Git status. With no
discovered tasks, focus New Task. Use one creation form with a required title,
a preselected repository, an optional ticket key, and a branch or destination
preview. Open Spec & Tasks after successful creation.

Tab and Shift+Tab move between controls. Arrow keys move within the focused
list or selector. Enter activates the focused control. Esc leaves a text field
or returns one level. A form owns its text input and submission. For chat,
Enter inserts a newline in the composer, and Tab followed by Enter activates
Send. Support keyboard and mouse through the same action dispatch. Display
key hints for the focused control in the footer.

## Lifecycle and Secondary Screens

Call `ctxclient.ComputeNextStep` with the selected task's snapshot. Give
context drift first priority. Use the action result to open the relevant view
and show its outcome. An invalid change opens the validation issues list.
An issue opens its affected document. Checks run in Files & Checks, where the
first failing step is focused only if the operator is still in that task and
view when the run finishes. Keep the output accessible when returning later.
Show Ready to archive when the lifecycle engine recommends archive. Show
Completed after a confirmed successful archive.

The visible Commands control and Ctrl+K open the same palette. The palette
finds named destinations and actions by label and keyword. Selecting a result
opens the requested section directly. Return to the originating task, view,
focus, and scroll position when leaving a secondary screen. Use state and
connection reasons to explain unavailable actions. Confirm commit, archive,
worktree removal, remote decisions, and confirmed-zone republish with the
exact target visible in the form. Keep editable fields after recoverable
errors.

## State and Operations

Key task view state by the repository, canonical work directory, and change
identity. Keep active task, row cursor, view, and focused control separate.
Carry target identity and request generation with asynchronous results.
Apply data to its originating snapshot, ignoring older responses for that
snapshot. A completion for another task updates its status without redirecting
focus. No key or pointer action obtains a new worktree target after dispatch.

Run local mutations and network operations asynchronously. Revalidate the
target and relevant inputs before writing. Disable duplicate submissions
while an operation is pending. Refresh the affected snapshot after success or
failure. After an unknown remote outcome, reload the record before enabling
retry. Associate check results with their input snapshot. Re-evaluate the
lifecycle action when files, HEAD, or pinned spec changes.

Use `ctxclient.StartAgentTurn` with a cancellable context from submission.
Route events by task, worktree, and turn. The task owns its scroll position,
transcript, and draft for the current TUI session. Show the agent and target
branch beside the composer. Retain received output after cancellation and
keep Send unavailable until the cancelled turn is cleaned up. Use the existing
worktree conversation ID only when it belongs to the selected task and agent.
When tasks share a directory, keep their active conversations separate and
resume a saved ID only when its ownership can be resolved. Exit cancels active
turns and subscriptions.

Use the existing control-plane client for authorized remote operations. Send
governed shared OpenViking writes through control-plane. Approval confirmation
captures the displayed SHA-256 and, for specs, revision. Report sanitized
errors and keep raw prompts, credentials, and PII out of ordinary logs and
audit events. With control-plane offline, keep local workflows available and
show the reason on actions that require a connection.

## Verification Strategy

Drive the Bubble Tea model with keyboard, mouse, resize, and asynchronous
messages. Use temporary Git worktrees for mutations, a fake agent stream for
turn lifecycle tests, and an HTTP test server for remote requests and errors.
Smoke test at 120x30 and 80x24, and check a compact layout at 60x18. Verify
the keyboard path from task selection through spec inspection, chat, diff,
and failure output. Verify the offline path in the same terminal layouts.
