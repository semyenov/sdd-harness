# Rebuild the default Go task workbench

Status: approved. Supersedes the incremental implementation strategy in `improve-go-tui-experience`; carries forward its behavioral parity, migration export release, and verified handoff safety contracts. `simplify-ux`, `task-context-assembly`, `task-team-workspace`, and `reading-windows` were reconciled and archived first.

## Why
The operator needs one place to choose a task, inspect its evidence and take the next SDD action. A visual refresh of the current model leaves two competing owners of the terminal: the workbench and an embedded conversation. The replacement owns task navigation; an explicitly selected local client owns interactive agent work.

## What changes
Build a new Go/Charm v2 presentation from scratch, not a reskin, fork, or OpenTUI port. Keep the existing workflow services, CLI contracts, hook adapters and on-disk state. Change only the default Go presentation; the optional OpenTUI preview retains its own behavior.

## Precedence
Target the reconciled post-improve-go-tui-experience baseline, not a competing removal of the same chat requirement. That approved change owns behavioral parity, the chat migration and its tui-cli delta. This proposal replaces its incremental implementation strategy only upon separate approval; do not build two production workbenches. Before implementation record owner agreement to reconcile simplify-ux first, carry forward the improve change contracts and use this rebuild to deliver the final UI. Archive improve only once its gates and scenarios are satisfied, then rebase and archive this delta last. If owners cannot agree or baseline changes, stop for spec review. Neither proposal substitutes for evidence of a shipped migration release.
