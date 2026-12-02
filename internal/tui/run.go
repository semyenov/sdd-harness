package tui

import (
	"errors"
	"io"
	"os"

	tea "charm.land/bubbletea/v2"
)

// ErrNoTTY is returned when ctx tui is invoked outside an interactive terminal.
var ErrNoTTY = errors.New("ctx tui requires an interactive terminal (TTY); use scripted subcommands such as `ctx status`, `ctx spec`, `ctx proposal`, `ctx search`, or `ctx worktree` instead")

// IsTerminal reports whether f is attached to a character device (interactive TTY).
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

// Run launches the interactive Bubble Tea v2 Operator TUI, enforcing TTY safety unless headless is true.
func Run(cfg Config, in, out *os.File, headless bool) error {
	if !headless && (!IsTerminal(in) || !IsTerminal(out)) {
		return ErrNoTTY
	}
	app := NewApp(cfg)
	defer app.Close()

	var opts []tea.ProgramOption
	if headless {
		opts = append(opts, tea.WithInput(nil), tea.WithOutput(io.Discard))
	}
	p := tea.NewProgram(app, opts...)
	if headless {
		go p.Quit()
	}
	_, err := p.Run()
	return err
}
