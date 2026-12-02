# Proposal: Bubble Tea TUI CLI (`ctx tui`)

## Why

Developers working inside `sdd-harness` need a fast, keyboard-driven terminal cockpit to inspect team specs, approve proposals by SHA-256, search PostgreSQL/OpenViking context, watch live SSE team events, and jump directly into interactive agent chats (`agy`, `codex`, `pi-go`) without manually assembling CLI flags or switching to a web browser.

## What Changes

Add a pure-Go terminal UI built with `github.com/charmbracelet/bubbletea`, `bubbles`, and `lipgloss` under `internal/tui/`, exposed via `ctx tui` (and `make tui`):

- **Four keyboard-driven views (`1`-`4` / `Tab`):**
  1. `Specs` -- lists specifications from `control-plane`, displays local pure-Go `openspec` validation status and Markdown body preview, supports admin SHA-256 approval (`a`), worktree preparation (`w`), and direct agent chat launch (`c`).
  2. `Proposals` -- lists pending/approved proposals with `blob_sha256` and author, supports admin SHA-256 approval (`a`) and inline creation of a new proposal (`n`).
  3. `Search` -- interactive search bar querying `GET /api/v1/search` (Russian FTS + exact IDs) with split-pane hit list and snippet/URI preview.
  4. `Live` -- live SSE feed from `GET /api/v1/events` + active worktree list (`.worktrees/*`) showing SDD phase, pinned spec, drift status, and one-key jump (`c` / `Enter`) into interactive agent chat via `tea.ExecProcess`.
- **Seamless agent handoff:** Pressing `c` suspends Bubble Tea via `tea.ExecProcess`, auto-starts `harnessd` if needed, wires git-excluded hook config for the selected agent (`g` toggles `agy` / `codex` / `pigo`), opens the interactive agent TUI, and resumes Bubble Tea on exit.

## Non-Goals

- No web UI, Electron wrapper, or custom PTY multiplexer inside Bubble Tea (`tea.ExecProcess` delegates TTY ownership cleanly to the native agent CLI).
- No extra dependencies in `cmd/harness-hook` (remains 100% Go stdlib).
