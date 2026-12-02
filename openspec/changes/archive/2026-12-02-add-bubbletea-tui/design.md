# Design: Bubble Tea TUI CLI (`ctx tui`)

## Package Architecture

- `internal/tui/client.go`: thin HTTP + SSE (`tmaxmax/go-sse`) client for `control-plane` (`/health`, `/api/v1/me`, `/api/v1/specs`, `/api/v1/proposals`, `/api/v1/search`, `/api/v1/sources/sync`, `/api/v1/events`).
- `internal/tui/model.go`: Elm-architecture `tea.Model` managing 4 tabs (`Specs`, `Proposals`, `Search`, `Live`), adaptive 2-pane `lipgloss` layout (`WindowSizeMsg`), `bubbles/textinput` for search and new-proposal modal, status bar, toast notifications, and `tea.ExecProcess` handoff to `ctx chat`.
- `cmd/ctx/main.go`: adds `TuiCmd` (`ctx tui`) invoking `tui.Run(...)` and passing a callback that prepares/runs interactive agent chat (`ctx chat`).

## Keybindings

- `1`..`4` / `Tab`: switch tabs (`Specs`, `Proposals`, `Search`, `Live`)
- `j`/`k` or `Up`/`Down`: move list cursor
- `r`: refresh current data from `control-plane`
- `s`: trigger `POST /api/v1/sources/sync`
- `g`: cycle target agent (`agy` -> `codex` -> `pigo`)
- `a`: approve selected spec or pending proposal by exact SHA-256
- `n`: open inline modal to create a new team proposal (on `Proposals` tab)
- `w`: prepare a new `spec`-phase worktree (on `Specs` or `Live` tab)
- `c` / `Enter`: launch interactive agent chat via `tea.ExecProcess` inside selected worktree (or repo root)
- `/` (on `Search` tab): focus search input; `Enter` executes query; `Esc` returns to list navigation
- `q` / `Ctrl+C`: quit cleanly (closing SSE subscription)
