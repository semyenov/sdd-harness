package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

type palette struct {
	input  textinput.Model
	cursor int
}

type command struct {
	label, keywords string
	run             func() tea.Cmd
}

func (a *App) openPalette() tea.Cmd {
	if p := a.currentPage(); p != nil {
		if p.palette != nil {
			return a.back()
		}
		if p.form != nil && p.form.pending {
			return nil
		}
	}
	input := textinput.New()
	input.Placeholder = "Search commands"
	input.CharLimit = 200
	input.SetWidth(max(8, a.width-6))
	p := &palette{input: input}
	a.push(&page{title: "Commands", palette: p, focus: "command:0"})
	return p.input.Focus()
}

func (a *App) commands() []command {
	out := []command{
		{"New Task", "create feature openspec", a.newTaskForm},
		{"Switch Worktree", "task branch select", func() tea.Cmd { return a.showSection(switchSection) }},
		{"Refresh Workspace", "reload reconnect connection health", a.refreshWorkspace},
		{"Default Agent", "agy codex pigo preference", a.selectAgent},
		{"Add Managed Repository", "portfolio code analytics architecture", a.repositoryForm},
		{"Prepare Worktree", "create branch advanced", a.prepareForm},
	}
	for _, s := range []section{proposalsSection, specsSection, searchSection, worktreesSection, checksSection, admissionsSection, eventsSection, auditSection, sourcesSection} {
		keywords := "system"
		switch s {
		case proposalsSection, specsSection, searchSection:
			keywords = "team governance context"
		case eventsSection:
			keywords = "system live sse"
		}
		out = append(out, command{string(s), keywords, func() tea.Cmd { return a.showSection(s) }})
	}
	if s := a.activeTask(); s != nil {
		openView := func(view taskView) tea.Cmd {
			a.pages = nil
			return a.viewTask(view, viewID(view))
		}
		out = append(out,
			command{"Open Chat", "agent prompt", func() tea.Cmd {
				a.pages = nil
				return a.viewTask(chatView, "composer")
			}},
			command{"Export Chat", "save draft transcript migration private", func() tea.Cmd { return a.exportChatForm(s) }},
			command{"Spec & Tasks", "open local specification checklist", func() tea.Cmd { return openView(specView) }},
			command{"Files & Checks", "open changes git diff verify", func() tea.Cmd { return openView(filesView) }},
			command{"Open External Agent Terminal", "agy codex pigo interactive", func() tea.Cmd {
				a.pages = nil
				return a.openExternal(s)
			}},
			command{"Scaffold OpenSpec Change", "create local specification", func() tea.Cmd { return a.scaffoldForm(s) }},
			command{"Validate OpenSpec", "validation local specification", func() tea.Cmd { return a.validation(s, false) }},
			command{"Validate All OpenSpec Changes", "validation local specification", func() tea.Cmd { return a.validation(s, true) }},
			command{"Browse Baseline Specs", "local specification", func() tea.Cmd { return a.allLocalSpecs(s) }},
			command{"Archive Change", "finish openspec", func() tea.Cmd { return a.archiveForm(s) }},
			command{"Switch Phase", "lifecycle spec implement review", func() tea.Cmd { return a.phaseForm(s) }},
			command{"Sync Context", "drift specification", func() tea.Cmd { return a.syncContext(s, "") }},
			command{"Commit Changes", "git stage", func() tea.Cmd { return a.commitForm(s) }},
			command{"Preview Merge Conflicts", "git merge tree", func() tea.Cmd { return a.mergePreview(s) }},
			command{"Run Checks", "verification test plan", func() tea.Cmd {
				a.pages = nil
				return a.runChecks(s, -1)
			}},
			command{"Record Admission", "verification checks", func() tea.Cmd { return a.recordAdmission(s) }},
		)
	}
	return out
}

func (a *App) matches(p *palette) []command {
	parts := strings.Fields(strings.ToLower(p.input.Value()))
	var matches []command
	for _, c := range a.commands() {
		label := strings.ToLower(c.label + " " + c.keywords)
		found := true
		for _, part := range parts {
			found = found && strings.Contains(label, part)
		}
		if found {
			matches = append(matches, c)
		}
	}
	return matches
}

func (a *App) paletteRows(p *palette) []row {
	var rows []row
	for i, command := range a.matches(p) {
		c := action(fmt.Sprintf("command:%d", i), command.label, "commands", func() tea.Cmd {
			a.back()
			return command.run()
		})
		c.selected = p.cursor == i
		rows = append(rows, actions(c))
	}
	if len(rows) == 0 {
		return []row{words("No matching commands.", "secondary")}
	}
	return rows
}

func (a *App) editPalette(p *palette, msg tea.Msg) tea.Cmd {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "enter":
			matches := a.matches(p)
			if p.cursor < len(matches) {
				a.back()
				return matches[p.cursor].run()
			}
			return nil
		case "up", "down":
			delta := 1
			if key.String() == "up" {
				delta = -1
			}
			p.cursor = min(max(0, p.cursor+delta), max(0, len(a.matches(p))-1))
			a.setFocus(fmt.Sprintf("command:%d", p.cursor))
			a.ensureFocusVisible()
			return nil
		}
	}
	old := p.input.Value()
	input, cmd := p.input.Update(msg)
	p.input = input
	if old != p.input.Value() {
		p.cursor = 0
		a.setFocus("command:0")
		a.ensureFocusVisible()
	}
	return cmd
}
