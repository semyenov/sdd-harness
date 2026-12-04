# Go TUI workflow compatibility and migration inventory

This inventory describes the current working tree, including other active changes; it is not evidence that those changes are approved or archived. Approval of this change is understood to have been given, but does not resolve the conflicts and migration gaps below. No production implementation should start until those gaps are resolved and the applicable specs reconciled.

## Baseline workflows and navigation

Sources: `internal/tui/{app,navigation,palette,local,local_actions,remote,sections,view,chat}.go`, `internal/ctxclient/{workflow,worktree,chat,chat_stream}.go`, and `openspec/specs/{operator-tui,tui-cli}/spec.md`.

- `ctx tui` starts the Go Bubble Tea client (TTY required outside headless mode); task/worktree discovery, managed repositories, creation, switching and refresh are available. Task detail offers Chat, Spec & Tasks, and Files & Checks. Task selection and operations target the chosen worktree.
- `Ctrl+K` opens searchable Commands; `Tab`/`Shift+Tab` move focus, arrows move within controls, Enter activates, Escape leaves editing or goes back, Page Up/Down and Home/End scroll, `Ctrl+C` quits, and `q` quits outside editing at root. Text inputs own their keystrokes; chat Enter inserts a newline, and Send is a separate control. Mouse actions use controls too. Preserve these paths or publish and expose an explicit mapping.
- Commands expose New Task, Switch Worktree, Refresh Workspace, Default Agent, Add Managed Repository, Prepare Worktree, and team/system sections: proposals, specs, search, worktrees, checks, admissions, events, audit and sources. With a task they also expose Open Chat, Spec & Tasks, Files & Checks, Open External Agent Terminal, scaffold/validate one or all changes, baseline specs, archive, phase switch, sync context, commit, merge-conflict preview, checks and admission. Contextual controls and recommended lifecycle actions provide additional routes. Preserve local discovery and switching among change documents, checklist and validation issues, Git diff/status, worktree safety, phase transitions and checks.
- Remote governance, search and diagnostics must retain existing authorization, explicit confirmations and exact revision/hash targeting; server authorization remains authoritative. Local operations remain available offline, with remote failures/unavailability visible. Keep asynchronous outcomes attached to the originating worktree and do not replay uncertain mutations.

## Embedded chat entry points and replacement mapping

| Existing Go TUI route | Current behavior | Required handoff mapping / gap |
| --- | --- | --- |
| Chat task view and composer, Send/stop controls; Commands → Open Chat | In-process per-task draft and streamed agent transcript; send starts a cancellable `StartAgentTurn`; status/tool activity and errors appear in the task | Replace with discoverable choose-client and launch action for that task. Client owns new interactive draft, transcript, turn cancellation and streaming; explain loss of inline visibility. Preserve current worktree concurrency guards. |
| Recommended “Draft specification with agent” and “Continue with agent” | `NextStepWriteSpec` and `NextStepLaunchAgent` open the composer | Route both to client selection with the exact selected task/change context; return to its lifecycle state after refresh. |
| Implementation transition | Successful transition can discover the destination with `chatView` selected | Open the destination task and offer client selection, not the source worktree or a removed composer. |
| Commands → Open External Agent Terminal; Default Agent | Existing external launch uses saved default, prepares environment in selected worktree and `tea.ExecProcess` | Extend to explicit selection among actually launchable supported clients; retain preference if useful, but do not assume installed. Refresh originating task after both successful and unsuccessful exits, restore terminal on launch errors and offer another choice. |

`BuildAgentCommand` launches with worktree as cwd and no explicit task/change argument; environment preparation reconciles the worktree session, but this alone does not demonstrate that a particular change is delivered when multiple tasks share a directory. The approved boundary snapshots task, absolute worktree and exact change, and requires the existing session to explicitly bind that same task and change. Discovery fallbacks based on branch/worktree or recency may guide browsing but never authorize launch. Missing, mismatched or ambiguous bindings block handoff with corrective guidance. Implement and test this boundary before removal. Existing external launch has no proven automatic conversation resume and is not equivalent to embedded chat. Do not copy prompts or secrets into logs, arguments or generated context; preserve permissions and confirmations.

## Supported clients and hook boundary

`internal/ctxclient/chat.go` accepts `agy`, `codex`, and `pigo` (the latter executes `pi-go`, preferring a sibling binary); configured names are not proof that binaries exist or work. Both streaming and interactive preparation share daemon startup, `WriteWorktreeHooks`, `WriteWorktreeMCP`, session reconciliation and child environment. The daemon socket defaults to `/tmp/sdd-harnessd.sock`; startup can be disabled. MCP configuration is agent-specific and the environment can include control-plane and OpenViking credentials: protect secrets and preserve existing configuration rules rather than displaying them.

| Client | Generated hook configuration and events |
| --- | --- |
| agy | `.agents/hooks.json`: SessionStart, PreInvocation/before_turn, PreToolUse, PostToolUse, Stop. |
| codex | `.codex/hooks.json`: SessionStart, UserPromptSubmit/before_turn, PreToolUse, PostToolUse, Stop. |
| pigo / pi-go | `.pi-go/config.json`: before_tool, after_tool, turn_complete; do not assume identical SessionStart or BeforeTurn callbacks. |

These files are worktree scoped and git-excluded; MCP paths are `.agents/mcp_config.json`, `.codex/config.toml` and `.pi-go/config.json`. Hook configuration alone is not proof the installed client invokes or enforces every callback. Verify installed-client integration and actual hook outcomes, particularly the pigo callback asymmetry, before declaring a client supported for the proposed handoff. Preserve harness phase gates, stop/check/admission behavior and materialized context rather than replacing them with UI-only checks.

## Conversation and data disposition

- Go TUI `chatState` holds composer, transcript entries, per-agent conversation IDs and active turn in memory. The reviewed Go TUI code does not persist the transcript or unsubmitted draft; exiting already loses these in-memory items. Deliver a separate migration release retaining embedded chat and offering explicit export to a user-selected private file with a secret warning. Verify and communicate it and give operators an opportunity to export while their session remains running before shipping a later removal release. Export and removal in the same release is insufficient; content already lost cannot be recovered.
- `StartAgentTurn` saves a captured `agent_conversation_id` and `agent_conversation_owner` in the worktree's git-excluded `.context/session.json` (mode 0600 on creation). The owner is task ID plus agent; Go TUI reloads only when ownership matches. Legacy ownerless IDs are not automatically resumed by this path. This is a reference, not a stored transcript; persistence errors are ignored by the stream. Preserve the file and fields, including ownerless references, and do not overwrite or delete them during migration.
- Give operators a documented, local, access-controlled way to inspect their worktree's session reference and identify its owner; warn that IDs can be sensitive. Actual history storage, retention, access and interactive resume syntax are client-specific and were not established by this review. Do not promise conversion, history recovery, or that an ID can be used interactively; verify per-client resume with ownership checks and document a supported manual path, or explicitly retain references and document the limitation without promising recovery. Never resume an ambiguous/ownerless ID into a different task or agent automatically.
- OpenTUI is out of scope: its bridge uses its own task/agent reference files under `.context/opentui-conversations` and `SkipConversationPersistence`, while reusing streaming client infrastructure. Do not delete shared `ctxclient` streaming APIs, bridge data, OpenTUI chat, or session fields merely because Go TUI stops using them.

## Active spec overlap and conflict-resolution checklist

- [ ] **`rebuild-go-tui`** proposes a replacement presentation against the post-improve baseline. Its proposed order (reconcile simplify-ux first, satisfy improve gates, then rebase/archive rebuild last) is not owner agreement or approval to build a second UI. `reading-windows` targets OpenTUI only; its reading panes are not a Go workflow replacement.
- [ ] **`simplify-ux`** changes the same `operator-tui` and `tui-cli` Go presentation and explicitly requires embedded chat, composer, task-owned transcript and streaming turns. This directly conflicts with removal here. This change is approved to replace Go embedded chat, but approval does not amend the conflicting delta. Owners must agree integration and archive order before implementation or archive, and reconcile the accepted baseline without silently archiving conflicts. Reconcile shared palette, keyboard/mouse, responsive layout, task identity and safety requirements as well.
- [ ] **`redesign-task-workspace`** introduces opt-in OpenTUI and its own chat/bridge and parity plan. Keep it separate, preserve shared Go agent/hook APIs, and agree how parity/default-client evaluation accounts for removed Go embedded chat. No change to OpenTUI chat is authorized here.
- [ ] **`task-team-workspace`** adds team/context workflows to OpenTUI and bridge. Preserve its team governance and task pin behavior and avoid treating those UI controls as Go-TUI replacements. Coordinate any shared client changes.
- [ ] **`task-context-assembly`** extends context packs, materialization, MCP and SessionStart/BeforeTurn delivery. Coordinate supported client callback differences and prove the selected task/change reaches the same context machinery; preserve offline degradation and secret boundaries.
- [ ] **`reliable-context-delivery`** changes harness audit durability, event cursor and recovery semantics. Do not bypass these with a new launcher or claim audit guarantees before its protocol is implemented; coordinate unavailable/unknown-outcome feedback and hook compatibility.
- [ ] Review living `operator-tui`, `tui-cli`, `remote-sdd-harness` and `team-context-hub` requirements and the final approved deltas together; record decisions, adjust conflicting requirements in their owning changes and retain the recorded approval and resolve coordination gates before production work. Do not treat this checklist itself as resolution.
- [ ] Implement and verify the specified explicit task/change binding, client callback eligibility and conversation access boundaries above; coordinate required callbacks and record verified supported clients, missing binaries and legacy-data limitations before removal.

## Regression checklist

- [ ] Automated model tests cover the existing local/team/system action inventory and shortcut mapping, offline and role/hash/revision guards, task-scoped drafts, resize, cancellation and asynchronous result ownership.
- [ ] Exercise each supported installed client in a selected linked worktree, including actual hook execution, selected change/context, daemon/MCP setup, unavailable executable, failed start, normal/nonzero exit, terminal restoration and refresh of the originating worktree. Include task switches and unknown outcomes.
- [ ] Test the separately delivered export release and its communication/opportunity gate, preserved session references, owner mismatch and legacy ownerless data; prove OpenTUI streaming and its separate reference store remain intact. Record client-specific operator access and any accepted limitation without exposing secrets.
- [ ] Run `go test ./internal/tui/... ./internal/ctxclient/...`, relevant bridge/harness tests and `go test ./...`; run `go run ./cmd/ctx spec validate --dir .`. Perform narrow/wide and light/dark terminal and suspend/resume smoke checks before archive.

## Verification record (current working tree)

- Reviewed the workflow inventory and design boundaries. Task 1.4 was already marked approved; this review grants no approval or archive-order agreement.
- The current Go palette offers **Export Chat** while embedded chat is still present. `TestChatExportOptInAndPrivate` checks the warning, explicit destination, mode 0600, draft/transcript contents and unchanged session reference. For reference inspection, use a private local viewer on the selected worktree’s `.context/session.json`; inspect the owner alongside the ID, without posting either. This file is not conversation history.
- `go test -count=1 ./internal/tui/... ./internal/ctxclient/...` and `go test ./...` passed. This verifies the existing tests, not coverage of every delta scenario. `go run ./cmd/ctx spec validate --dir .` passed; repeat validation and review against the final reconciled baseline before archive.
- No installed-client callback or interactive terminal smoke result is claimed. No migration release, operator communication or export opportunity was verified; leave removal blocked.

### Manual smoke checks (not executed)

- [ ] In both light and dark terminals, open Commands by keyboard, narrow a wide terminal while editing a task draft, then widen it. Verify the selected task, draft, focus cue and available actions survive; repeat without relying on color.
- [ ] In a linked worktree with a verified client and explicit task/change binding, launch and inspect the client context and actual callback evidence. Exit normally and with failure; verify terminal input, originating task refresh and failure feedback. Try an unavailable executable and verify another choice remains possible.
