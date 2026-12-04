# Proposal: Task Workspace on OpenTUI

## Why

The operator TUI asks developers to track selection, agent output, specification, Git status, and verification across several views. A workspace centered on the current task should answer three questions at a glance: which task and worktree are active, what the agent is doing, and what needs attention before implementation can move forward. The current path-based chat state and global check results also break down when switching between tasks.

## What Changes

- Design a new terminal client on OpenTUI with Solid and TypeScript, the presentation stack used by OpenCode. Start with a separately runnable prototype using fixture data.
- Put the transcript and composer in the main pane. Provide an on-demand task picker and a task inspector for OpenSpec, Git changes, and checks.
- Route task operations and agent streaming through a Go-owned local interface. Associate responses with the task and operation that started them.
- Roll out the integrated client as an opt-in preview. Revisit the default `ctx tui` after parity and verification against the existing workflow.

## Approved Scope

The frontend-only exception covers `ui/opentui/` and its build tooling. The local Go CLI, agent orchestration, hooks, and services retain their Go build and deployment.

## Non-Goals

- Recreation of OpenCode's visual identity or adoption of its agent runtime.
- Reimplementation of Git, OpenSpec validation, hook dispatch, or control-plane authorization in the terminal client.
- Moving team governance and system administration into the first preview. These operations remain accessible through the existing tools during rollout.
