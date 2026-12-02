# Tasks: Bubble Tea TUI CLI (`ctx tui`)

- [x] **1.1 Add OpenSpec change and validate strictly**
  - Author `proposal.md`, `design.md`, `tasks.md`, and `specs/tui-cli/spec.md`.
  - Verify: `./bin/ctx spec validate --change add-bubbletea-tui` passes.
- [x] **1.2 Implement `internal/tui` HTTP/SSE client and Bubble Tea model**
  - Built `internal/tui/client.go` and `internal/tui/model.go` using `bubbletea`, `bubbles/textinput`, `lipgloss`, and `tmaxmax/go-sse`.
- [x] **1.3 Wire `ctx tui` in `cmd/ctx/main.go` and `Makefile`**
  - Exposed `ctx tui` subcommand and `make tui` shortcut with seamless `tea.ExecProcess` handoff to `ctx chat`.
- [x] **1.4 Add Bubble Tea unit tests and verify full suite**
  - Tested tab switching, agent cycling, `tea.ExecProcess` handoff, proposal SHA-256 approval, and search in `internal/tui/tui_test.go`.
