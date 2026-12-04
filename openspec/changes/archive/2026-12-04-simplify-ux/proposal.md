# Proposal: Rebuild the Operator TUI

## Task Linkage

- Task Key: `simplify-ux`
- Source Repo: `sdd-harness` (`code`)
- Target Repo: `/Users/aleksandrsemenov/Alfa/work/sdd-harness`

## Why

An operator opening `ctx` needs to see the current task, its worktree, and
the next action. Today the task workspace, stage actions, and administration
share a navigation model with nested views and focus-dependent shortcuts.
The same workflow can start from several places, and switching tasks during
chat, validation, or checks makes it hard to see which worktree owns a result.

## What Changes

- Replace the `internal/tui` presentation layer with a new Bubble Tea
  application. Rebuild the state model, navigation, layout, forms, command
  palette, chat, and secondary screens.
- Open directly into a task workspace with the task list, one recommended
  action, and visible Chat, Spec & Tasks, and Files & Checks views.
- Give keyboard and mouse controls the same activation behavior. Use a
  responsive list and detail layout and restore the task view on back
  navigation.
- Use the command palette to reach team governance, context search, system
  diagnostics, and advanced local actions by name.
- Scope drafts, agent turns, local results, and mutations to their originating
  task and worktree.

The `operator-tui` and `tui-cli` deltas define the new interaction contract.

## Non-Goals

- Redesign of scripted CLI commands, control-plane APIs, or governance policy.
- Redesign of Git workflow operations, worktree sessions, or agent adapters.
