package tui

import "charm.land/bubbles/v2/key"

// KeyMap defines a minimal, conflict-free keyboard map shared across the three workspaces.
type KeyMap struct {
	// Core global bindings
	Tab1           key.Binding
	Tab2           key.Binding
	Tab3           key.Binding
	Up             key.Binding
	Down           key.Binding
	NextPane       key.Binding
	Select         key.Binding
	NewItem        key.Binding
	WorktreeSwitch key.Binding
	SyncDrift      key.Binding
	Palette        key.Binding
	Refresh        key.Binding
	Help           key.Binding
	Escape         key.Binding
	CancelTurn     key.Binding
	Quit           key.Binding

	// Tasks workspace explicit view & stage actions
	ViewChat  key.Binding
	ViewSpec  key.Binding
	ViewFiles key.Binding
	Transition key.Binding
	AddTask   key.Binding
	Repos     key.Binding

	// Secondary bindings for Team/System and Tasks-local actions
	SubPrev   key.Binding
	SubNext   key.Binding
	Space     key.Binding
	SearchBar key.Binding
	ZoneCycle key.Binding
	Filter    key.Binding
	Validate  key.Binding
	Commit    key.Binding
	Phase     key.Binding
	RunChecks key.Binding
	Approve   key.Binding
	Reject    key.Binding
	Pin       key.Binding
	Delete    key.Binding
	Record    key.Binding
	SyncOne   key.Binding
}

// DefaultKeyMap returns the minimal, predictable keymap for the task-centric TUI.
func DefaultKeyMap() KeyMap {
	return KeyMap{
		Tab1:           key.NewBinding(key.WithKeys("1"), key.WithHelp("1", "tasks")),
		Tab2:           key.NewBinding(key.WithKeys("2"), key.WithHelp("2", "team")),
		Tab3:           key.NewBinding(key.WithKeys("3"), key.WithHelp("3", "system")),
		Up:             key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("j/k", "move")),
		Down:           key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("j/k", "move")),
		NextPane:       key.NewBinding(key.WithKeys("tab"), key.WithHelp("Tab", "focus")),
		Select:         key.NewBinding(key.WithKeys("enter"), key.WithHelp("Enter", "activate")),
		NewItem:        key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new task")),
		WorktreeSwitch: key.NewBinding(key.WithKeys("w"), key.WithHelp("w", "worktrees")),
		SyncDrift:      key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "sync drift")),
		Palette:        key.NewBinding(key.WithKeys("ctrl+k"), key.WithHelp("Ctrl+K", "commands")),
		Refresh:        key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh")),
		Help:           key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Escape:         key.NewBinding(key.WithKeys("esc"), key.WithHelp("Esc", "back/cancel")),
		CancelTurn:     key.NewBinding(key.WithKeys("ctrl+x"), key.WithHelp("Ctrl+X", "cancel agent")),
		Quit:           key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),

		ViewChat:   key.NewBinding(key.WithKeys("a", "i"), key.WithHelp("i", "chat")),
		ViewSpec:   key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "spec & tasks")),
		ViewFiles:  key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "files & checks")),
		Transition: key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "move stage")),
		AddTask:    key.NewBinding(key.WithKeys("+"), key.WithHelp("+", "add task item")),
		Repos:      key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "repos")),

		SubPrev:   key.NewBinding(key.WithKeys("["), key.WithHelp("[/]", "section")),
		SubNext:   key.NewBinding(key.WithKeys("]"), key.WithHelp("[/]", "section")),
		Space:     key.NewBinding(key.WithKeys("space", " "), key.WithHelp("Space", "toggle")),
		SearchBar: key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
		ZoneCycle: key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "zone")),
		Filter:    key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "filter")),
		Validate:  key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "validate")),
		Commit:    key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "commit")),
		Phase:     key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "phase")),
		RunChecks: key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "checks")),
		Approve:   key.NewBinding(key.WithKeys("A"), key.WithHelp("A", "approve")),
		Reject:    key.NewBinding(key.WithKeys("X"), key.WithHelp("X", "reject")),
		Pin:       key.NewBinding(key.WithKeys("P"), key.WithHelp("P", "pin spec")),
		Delete:    key.NewBinding(key.WithKeys("D"), key.WithHelp("D", "remove")),
		Record:    key.NewBinding(key.WithKeys("R"), key.WithHelp("R", "record/republish")),
		SyncOne:   key.NewBinding(key.WithKeys("S"), key.WithHelp("S", "sync source")),
	}
}
