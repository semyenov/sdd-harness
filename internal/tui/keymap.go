package tui

import "charm.land/bubbles/v2/key"

// KeyMap defines shared keyboard shortcuts across the Operator TUI.
type KeyMap struct {
	Tab1       key.Binding
	Tab2       key.Binding
	Tab3       key.Binding
	Tab4       key.Binding
	Tab5       key.Binding
	Tab6       key.Binding
	NextPane   key.Binding
	Zoom       key.Binding
	Up         key.Binding
	Down       key.Binding
	SubPrev    key.Binding
	SubNext    key.Binding
	Select     key.Binding
	Palette    key.Binding
	Refresh    key.Binding
	Help       key.Binding
	Quit       key.Binding
	Escape     key.Binding
	Agent      key.Binding
	Phase      key.Binding
	SyncDrift  key.Binding
	RunChecks  key.Binding
	Commit     key.Binding
	MergeCheck key.Binding
	NewItem    key.Binding
	Validate   key.Binding
	Archive    key.Binding
	Approve    key.Binding
	Reject     key.Binding
	Pin        key.Binding
	Filter     key.Binding
	ModeToggle key.Binding
	Delete     key.Binding
	Record     key.Binding
	SearchBar  key.Binding
	ZoneCycle  key.Binding
	SyncOne    key.Binding
	SyncAll    key.Binding
	Republish  key.Binding
	Space      key.Binding
}

// DefaultKeyMap returns the canonical keybindings specified in design.md.
func DefaultKeyMap() KeyMap {
	return KeyMap{
		Tab1:       key.NewBinding(key.WithKeys("1"), key.WithHelp("1", "workbench")),
		Tab2:       key.NewBinding(key.WithKeys("2"), key.WithHelp("2", "specs")),
		Tab3:       key.NewBinding(key.WithKeys("3"), key.WithHelp("3", "proposals")),
		Tab4:       key.NewBinding(key.WithKeys("4"), key.WithHelp("4", "verify")),
		Tab5:       key.NewBinding(key.WithKeys("5"), key.WithHelp("5", "search")),
		Tab6:       key.NewBinding(key.WithKeys("6"), key.WithHelp("6", "worktrees")),
		NextPane:   key.NewBinding(key.WithKeys("tab"), key.WithHelp("Tab", "pane")),
		Zoom:       key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "zoom")),
		Up:         key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("j/k", "move")),
		Down:       key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("j/k", "move")),
		SubPrev:    key.NewBinding(key.WithKeys("["), key.WithHelp("[/]", "subview")),
		SubNext:    key.NewBinding(key.WithKeys("]"), key.WithHelp("[/]", "subview")),
		Select:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("Enter", "open")),
		Palette:    key.NewBinding(key.WithKeys("ctrl+k"), key.WithHelp("Ctrl+K", "commands")),
		Refresh:    key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh")),
		Help:       key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Quit:       key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
		Escape:     key.NewBinding(key.WithKeys("esc"), key.WithHelp("Esc", "close")),
		Agent:      key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "agent")),
		Phase:      key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "phase")),
		SyncDrift:  key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "sync drift")),
		RunChecks:  key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "checks")),
		Commit:     key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "commit")),
		MergeCheck: key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "merge/mode")),
		NewItem:    key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new")),
		Validate:   key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "validate")),
		Archive:    key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "archive")),
		Approve:    key.NewBinding(key.WithKeys("A"), key.WithHelp("A", "approve")),
		Reject:     key.NewBinding(key.WithKeys("X"), key.WithHelp("X", "reject")),
		Pin:        key.NewBinding(key.WithKeys("P"), key.WithHelp("P", "pin spec")),
		Filter:     key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "filter")),
		ModeToggle: key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "mode")),
		Delete:     key.NewBinding(key.WithKeys("D"), key.WithHelp("D", "remove")),
		Record:     key.NewBinding(key.WithKeys("R"), key.WithHelp("R", "record/republish")),
		SearchBar:  key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
		ZoneCycle:  key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "zone")),
		SyncOne:    key.NewBinding(key.WithKeys("S"), key.WithHelp("S", "sync source")),
		SyncAll:    key.NewBinding(key.WithKeys("A"), key.WithHelp("A", "sync all")),
		Republish:  key.NewBinding(key.WithKeys("R"), key.WithHelp("R", "republish")),
		Space:      key.NewBinding(key.WithKeys("space", " "), key.WithHelp("Space", "toggle")),
	}
}
