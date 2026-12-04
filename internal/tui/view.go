package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

type control struct {
	id, label, group string
	run              func() tea.Cmd
	raw, selected    bool
}

func action(id, label, group string, run func() tea.Cmd) control {
	return control{id: id, label: label, group: group, run: run}
}

type row struct {
	toolbar  bool
	text     string
	style    string
	controls []control
}

func words(text string, style ...string) row {
	r := row{text: text}
	if len(style) > 0 {
		r.style = style[0]
	}
	return r
}

func actions(controls ...control) row { return row{controls: controls} }

type pane struct {
	x, width   int
	head, body []row
	tail       []row
	scroll     *int
	follow     bool
}

type layout struct {
	header []row
	panes  []pane
	footer []row
	height int
	width  int
}

func (l layout) bodyHeight() int { return max(0, l.height-len(l.header)-len(l.footer)) }

func (p pane) capacity(height int) int { return max(0, height-len(p.head)-len(p.tail)) }

func (p pane) top(height int) int {
	limit := max(0, len(p.body)-p.capacity(height))
	switch {
	case p.follow:
		return limit
	case p.scroll != nil:
		return min(max(0, *p.scroll), limit)
	default:
		return 0
	}
}

func (p pane) visible(height int) []row {
	top := p.top(height)
	rows := make([]row, 0, height)
	rows = append(rows, p.head...)
	rows = append(rows, p.body[top:min(len(p.body), top+p.capacity(height))]...)
	for len(rows) < height-len(p.tail) {
		rows = append(rows, row{})
	}
	rows = append(rows, p.tail...)
	return rows[:min(height, len(rows))]
}

func (l layout) controls() []control {
	var list []control
	for _, r := range l.header {
		list = append(list, r.controls...)
	}
	for _, p := range l.panes {
		for _, region := range [][]row{p.head, p.body, p.tail} {
			for _, r := range region {
				list = append(list, r.controls...)
			}
		}
	}
	return list
}

func (l layout) control(id string) (control, bool) {
	for _, c := range l.controls() {
		if c.id == id {
			return c, true
		}
	}
	return control{}, false
}

func (l layout) group(group string) []control {
	var list []control
	for _, c := range l.controls() {
		if c.group == group && c.run != nil {
			list = append(list, c)
		}
	}
	return list
}

func (l layout) inGroup(id, group string) bool {
	c, _ := l.control(id)
	return c.group == group
}

func (l layout) focusOrder() []control {
	var ordered []control
	groups := make(map[string]bool)
	for _, c := range l.controls() {
		if c.run == nil || c.group != "" && groups[c.group] {
			continue
		}
		ordered = append(ordered, c)
		if c.group != "" {
			groups[c.group] = true
		}
	}
	return ordered
}

func (a *App) wide() bool     { return a.width-a.railWidth()-1 >= 48 }
func (a *App) railWidth() int { return min(32, max(22, a.width/4)) }

func (a *App) detailWidth() int {
	if a.wide() {
		return a.width - a.railWidth() - 1
	}
	return a.width
}

func (a *App) scene() layout {
	l := layout{width: a.width, height: a.height}
	p := a.currentPage()
	commands := action("commands", "Commands Ctrl+K", "", a.openPalette)
	var notice string
	if p != nil {
		back := action("back", "Back", "", a.back)
		if p.palette != nil {
			l.header = []row{actions(back), words("Commands", "title")}
		} else {
			l.header = []row{actions(back, commands), words(p.title, "title")}
		}
		l.panes = []pane{a.pagePane(p)}
		notice = p.notice
	} else {
		bar := row{text: "ctx", toolbar: true, controls: []control{commands}}
		if !a.wide() && !a.listOnly {
			bar.controls = append([]control{action("tasks", "Tasks", "", a.showTasks)}, commands)
		}
		if status := a.connectionStatus(); status != "" {
			bar.text += "  " + status
		}
		l.header = []row{bar}
		if a.wide() || a.listOnly {
			rail := a.taskListPane()
			if a.wide() {
				rail.width = a.railWidth()
			}
			l.panes = append(l.panes, rail)
		}
		if a.wide() || !a.listOnly {
			x := 0
			if a.wide() {
				x = a.railWidth() + 1
			}
			l.panes = append(l.panes, a.taskPane(x))
		}
		notice = a.notice
		if s := a.activeTask(); s != nil && !a.listOnly && s.message != "" {
			notice = s.message
		}
	}
	if notice != "" {
		l.footer = append(l.footer, words(notice, "notice"))
	}
	l.footer = append(l.footer, words(a.footerHint(l), "secondary"))
	if len(l.header)+len(l.footer) > l.height {
		l.footer = l.footer[:min(len(l.footer), max(0, l.height-len(l.header)))]
	}
	return l
}

func (a *App) showTasks() tea.Cmd {
	a.listOnly = true
	return a.focusTaskList()
}

func (a *App) connectionStatus() string {
	if a.connecting && a.health == nil {
		return "Connecting to control-plane..."
	}
	if a.health == nil {
		return "Offline"
	}
	var alerts []string
	if !a.health.PostgresOK {
		alerts = append(alerts, "PostgreSQL unavailable")
	}
	if !a.health.OpenVikingOK {
		alerts = append(alerts, "OpenViking degraded")
	}
	if a.sseState == ctxclient.SSEReconnecting {
		alerts = append(alerts, "Live events reconnecting")
	}
	return strings.Join(alerts, " - ")
}

func (a *App) footerHint(l layout) string {
	switch p := a.currentPage(); {
	case p != nil && p.palette != nil:
		return "Up/Down choose   Enter open   Esc back"
	case a.editing() && p == nil:
		return "Enter new line   Tab to Send   Esc leave input"
	case a.editing():
		return "Tab next field   Esc back"
	}
	if c, _ := l.control(a.focusID()); strings.HasPrefix(c.id, "field:") {
		return "Up/Down choose   Tab next field   Esc back"
	} else if c.group == "views" {
		return "Left/Right choose view   Enter open   Tab next control"
	} else if c.group != "" {
		return "Tab focus   Up/Down choose   Enter open   Esc back"
	}
	return "Tab focus   Enter activate   Esc back"
}

func (a *App) taskListPane() pane {
	p := pane{width: a.width, scroll: &a.listTop, head: []row{
		{text: fmt.Sprintf("Tasks (%d)", len(a.tasks)), toolbar: true, controls: []control{action("new-task", "New Task", "", a.newTaskForm)}},
	}}
	if a.discovering && !a.discovered {
		p.body = []row{words("Loading tasks...", "secondary")}
	} else if len(a.tasks) == 0 {
		p.body = []row{words("No tasks yet.", "secondary")}
	}
	for _, item := range a.tasks {
		label := taskHeading(item)
		if item.ID == a.active {
			label = "* " + label
		}
		stage := (&taskState{item: item}).stage()
		var turn bool
		if s := a.states[item.ID]; s != nil {
			stage, turn = s.stage(), s.chat.turn != nil
			item.DoneTasks, item.TotalTasks = s.item.DoneTasks, s.item.TotalTasks
		}
		metadata := stage + " - " + item.RepoName
		if item.TotalTasks > 0 {
			metadata += fmt.Sprintf(" - %d/%d", item.DoneTasks, item.TotalTasks)
		}
		if turn {
			metadata += " - Agent running"
		}
		p.body = append(p.body,
			actions(action("task:"+item.ID, label, "tasks", func() tea.Cmd { return a.activate(item, nil) })),
			words("  "+metadata, "secondary"),
		)
	}
	return p
}

func viewID(view taskView) string {
	return [...]string{"view:spec", "view:chat", "view:files"}[view]
}

func (a *App) taskPane(x int) pane {
	p := pane{x: x, width: a.width - x}
	s := a.activeTask()
	if s == nil {
		p.head = []row{words("Open a task", "title")}
		p.body = []row{words("Select a task or create one to get started.", "secondary")}
		return p
	}
	branch := s.snapshot.branch
	if branch == "" {
		branch = s.item.Branch
	}
	p.head = []row{words(taskHeading(s.item), "title"), words(strings.Join([]string{s.stage(), s.item.RepoName, branch}, " / "), "secondary")}
	if s.completed {
		p.head = append(p.head, words("OpenSpec change archived.", "notice"))
	} else if s.loaded {
		step := s.next()
		label := stepLabel(step.ID)
		if s.loading {
			label = "Refreshing task..."
		}
		if a.pending[s.item.WorkDir] {
			label = "Worktree operation in progress..."
		}
		var activate func() tea.Cmd
		if !s.loading && !a.pending[s.item.WorkDir] && (a.online() || step.ID != ctxclient.NextStepSyncDrift) {
			activate = func() tea.Cmd { return a.primary(s) }
		}
		if activate == nil && step.ID == ctxclient.NextStepSyncDrift && !a.online() {
			label = "Sync context - requires connection"
		}
		p.head = append(p.head, actions(action("primary", label, "", activate)), words(step.Reason, "secondary"))
	} else {
		p.head = append(p.head, words("Loading worktree...", "secondary"))
	}
	views := []control{
		action("view:chat", "Chat", "views", func() tea.Cmd { return a.viewTask(chatView, "view:chat") }),
		action("view:spec", "Spec & Tasks", "views", func() tea.Cmd { return a.viewTask(specView, "view:spec") }),
		action("view:files", "Files & Checks", "views", func() tea.Cmd { return a.viewTask(filesView, "view:files") }),
	}
	for i := range views {
		views[i].selected = views[i].id == viewID(s.view)
	}
	p.head = append(p.head, actions(views...))
	if s.chat.turn != nil && s.view != chatView {
		p.head = append(p.head, words(s.chat.status, "secondary"))
	}
	if s.snapshot.err != nil {
		p.head = append(p.head, words("Worktree: "+s.snapshot.err.Error(), "notice"))
	}
	p.scroll = &s.scroll[s.view]
	switch s.view {
	case specView:
		p.body = a.specRows(s)
	case filesView:
		p.body = a.fileRows(s)
	case chatView:
		p.body, p.tail = a.chatRows(s, p.width)
		p.follow = s.chat.follow
	}
	return p
}

func stepLabel(id ctxclient.NextStepID) string {
	switch id {
	case ctxclient.NextStepSyncDrift:
		return "Sync context"
	case ctxclient.NextStepStartFeature:
		return "Start task"
	case ctxclient.NextStepFixSpec:
		return "Open validation issues"
	case ctxclient.NextStepWriteSpec:
		return "Draft specification with agent"
	case ctxclient.NextStepAdvanceImpl:
		return "Start implementation"
	case ctxclient.NextStepLaunchAgent:
		return "Continue with agent"
	case ctxclient.NextStepRunChecks:
		return "Run checks"
	case ctxclient.NextStepCommitChanges:
		return "Review and commit"
	case ctxclient.NextStepArchiveChange:
		return "Archive change"
	default:
		return "Next action"
	}
}

func (a *App) specRows(s *taskState) []row {
	ch := s.snapshot.change
	if ch == nil || s.completed {
		return []row{words("No active OpenSpec change.", "secondary")}
	}
	root := s.item.WorkDir
	var documents []control
	var out []row
	for _, file := range ch.Files {
		path, err := filepath.Rel(root, filepath.Join(ch.Dir, filepath.FromSlash(file)))
		if err == nil {
			doc := action("document:"+path, file, "documents", func() tea.Cmd {
				return a.openLocalDocument(root, path)
			})
			switch file {
			case "proposal.md", "design.md", "tasks.md":
				documents = append(documents, doc)
			default:
				out = append(out, actions(doc))
			}
		}
	}
	if len(documents) > 0 {
		out = append([]row{actions(documents...)}, out...)
	}
	if len(ch.Issues) > 0 {
		out = append(out, actions(action("validation", fmt.Sprintf("Validation issues (%d)", len(ch.Issues)), "", func() tea.Cmd {
			a.showIssues(s, ch.Issues)
			return nil
		})))
	}
	out = append(out, words(fmt.Sprintf("Checklist - %d/%d complete", ch.DoneTasks, ch.TotalTasks), "title"))
	out = append(out, actions(action("add-item", "Add checklist item", "", func() tea.Cmd { return a.addItemForm(s) })))
	for i, item := range ch.Tasks {
		check := "[ ] "
		if item.Checked {
			check = "[x] "
		}
		out = append(out, actions(action(fmt.Sprintf("checklist:%d", i), check+item.Text, "checklist", func() tea.Cmd {
			return a.toggleItem(s, i, item)
		})))
	}
	return out
}

func (a *App) fileRows(s *taskState) []row {
	var out []row
	out = append(out, words(fmt.Sprintf("Changed files - %d", len(s.snapshot.files)), "title"))
	for _, file := range s.snapshot.files {
		out = append(out, actions(action("file:"+file.Path, file.Code+"  "+file.Path, "files", func() tea.Cmd {
			return a.openDiff(s, file.Path)
		})))
	}
	out = append(out, a.checkRows(s)...)
	return out
}

func (a *App) checkRows(s *taskState) []row {
	out := []row{words("Checks", "title")}
	if s.snapshot.plan == nil || len(s.snapshot.plan.Steps) == 0 {
		return append(out, words("No checks configured in .harness/checks.json.", "secondary"))
	}
	out = append(out, actions(action("run-checks", "Run all checks", "", func() tea.Cmd { return a.runChecks(s, -1) })))
	if s.checks != nil {
		if !s.validChecks() {
			out = append(out, words("Previous run - inputs have changed", "secondary"))
		}
		for i, result := range s.checks.results {
			out = append(out, actions(action(fmt.Sprintf("result:%d", i), checkLabel(result), "results", func() tea.Cmd {
				a.showDocument(result.Name, checkLabel(result)+"\n\n"+result.Output, "")
				return nil
			})))
		}
		if s.validChecks() && s.checks.full && a.roleAllowed(false) {
			out = append(out, actions(action("admission", "Record admission", "", func() tea.Cmd { return a.recordAdmission(s) })))
		}
	}
	for i, step := range s.snapshot.plan.Steps {
		out = append(out, actions(action(fmt.Sprintf("check:%d", i), "Run "+step.Name, "steps", func() tea.Cmd {
			return a.runChecks(s, i)
		})))
	}
	return out
}

func (a *App) chatRows(s *taskState, width int) ([]row, []row) {
	body := make([]row, 0)
	for _, entry := range s.chat.entries {
		body = append(body, words(entry.role, "title"))
		body = append(body, a.textRows(entry.text, "", width-2)...)
		body = append(body, row{})
	}
	if len(body) == 0 {
		body = append(body, words("No messages yet.", "secondary"))
	}
	agent := a.cfg.DefaultAgent
	if s.chat.turn != nil {
		agent = s.chat.turn.agent
	}
	tail := []row{words(agent+" - "+s.item.Branch, "secondary")}
	if s.chat.status != "" {
		tail = append(tail, words(s.chat.status, "notice"))
	}
	if s.chat.turn != nil {
		tail = append(tail, actions(action("stop-turn", "Stop", "", func() tea.Cmd { return a.stopTurn(s) })))
		return body, tail
	}
	for i, line := range strings.Split(s.chat.composer.View(), "\n") {
		if i == 0 {
			tail = append(tail, actions(control{id: "composer", label: line, raw: true, run: func() tea.Cmd { return a.focus("composer") }}))
		} else {
			tail = append(tail, words(line, "raw"))
		}
	}
	tail = append(tail, actions(
		action("send", "Send", "", func() tea.Cmd { return a.sendPrompt(s) }),
		action("export-chat", "Export chat", "", func() tea.Cmd { return a.exportChatForm(s) }),
	))
	return body, tail
}

func (a *App) pagePane(p *page) pane {
	list := pane{width: a.width, scroll: &p.scroll}
	switch {
	case p.form != nil:
		list.body = a.formRows(p.form)
	case p.doc != nil:
		for _, c := range p.doc.actions {
			list.body = append(list.body, actions(c))
		}
		if p.doc.loading {
			list.body = append(list.body, words("Loading...", "secondary"))
		} else {
			list.body = append(list.body, a.textRows(p.doc.content, p.doc.style, a.width-2)...)
		}
	case p.palette != nil:
		list.head = []row{words(p.palette.input.View(), "raw")}
		list.body = a.paletteRows(p.palette)
	default:
		list.body = a.sectionRows(p.section)
	}
	return list
}

func (a *App) formRows(f *form) []row {
	var rows []row
	for i, field := range f.fields {
		id := fmt.Sprintf("field:%d", i)
		selectField := func() tea.Cmd { return a.focus(id) }
		label := field.label
		switch {
		case len(field.options) > 0:
			label += ": " + field.options[field.index].label
			if len(field.options) > 1 {
				label += "  (Up/Down)"
			}
			rows = append(rows, actions(action(id, label, "", selectField)))
		case field.area != nil:
			rows = append(rows, words(label, "secondary"))
			for j, line := range strings.Split(field.area.View(), "\n") {
				if j == 0 {
					rows = append(rows, actions(control{id: id, label: line, raw: true, run: selectField}))
				} else {
					rows = append(rows, words(line, "raw"))
				}
			}
		default:
			rows = append(rows, words(label, "secondary"))
			rows = append(rows, actions(control{id: id, label: field.input.View(), raw: true, run: selectField}))
		}
	}
	if f.preview != nil {
		rows = append(rows, a.textRows(f.preview(f.values()), "", a.width-2)...)
	}
	if f.pending {
		return append(rows, words("Submitting...", "notice"))
	}
	return append(rows, actions(action("submit", f.confirm, "", func() tea.Cmd { return f.submit(f.values()) })))
}

func cleanText(value string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, ansi.Strip(value))
}

func (a *App) textRows(text, format string, width int) []row {
	if text == "" {
		return nil
	}
	text = strings.ReplaceAll(cleanText(a.safe(text)), "\t", "    ")
	width = max(1, width)
	if format == "markdown" && width >= 24 {
		text = strings.Trim(a.md.Render(text, width), "\n")
	} else if format != "diff" {
		text = ansi.Wrap(text, width, "")
	}
	var out []row
	for _, line := range strings.Split(text, "\n") {
		style := "raw"
		if format == "diff" {
			switch {
			case strings.HasPrefix(line, "+"):
				style = "added"
			case strings.HasPrefix(line, "-"):
				style = "removed"
			}
		}
		out = append(out, words(line, style))
	}
	return out
}

type location struct {
	control
	x, end, y int
}

func (a *App) View() tea.View {
	screen, _ := a.render(a.scene(), false)
	v := tea.NewView(screen)
	v.AltScreen, v.MouseMode = true, tea.MouseModeCellMotion
	return v
}

func (a *App) render(l layout, hitsOnly bool) (string, []location) {
	var lines []string
	var hits []location
	put := func(r row, width, x, y int) string {
		line, found := a.renderRow(r, width, x, y)
		hits = append(hits, found...)
		return line
	}
	for _, r := range l.header {
		lines = append(lines, put(r, l.width, 0, len(lines)))
	}
	bodyHeight := l.bodyHeight()
	sheets := make([][]row, len(l.panes))
	for i, p := range l.panes {
		sheets[i] = p.visible(bodyHeight)
	}
	for y := range bodyHeight {
		var line strings.Builder
		for i, p := range l.panes {
			text := put(sheets[i][y], p.width, p.x, len(lines))
			line.WriteString(text)
			if i+1 < len(l.panes) {
				line.WriteString(strings.Repeat(" ", max(0, p.width-ansi.StringWidth(text))))
				line.WriteString(a.style("secondary").Render("|"))
			}
		}
		lines = append(lines, line.String())
	}
	for _, r := range l.footer {
		lines = append(lines, put(r, l.width, 0, len(lines)))
	}
	if hitsOnly {
		return "", hits
	}
	return strings.Join(lines[:min(l.height, len(lines))], "\n"), hits
}

func (a *App) renderRow(r row, width, x, y int) (string, []location) {
	if len(r.controls) == 0 {
		text := r.text
		if r.style != "raw" {
			text = a.style(r.style).Render(cleanText(a.safe(text)))
		}
		return ansi.Truncate(text, width, "..."), nil
	}
	var line strings.Builder
	var hits []location
	left := x
	if r.toolbar {
		// Reserve the right edge for the actions, even on a compact terminal.
		reserved := len(r.controls) - 1
		for _, c := range r.controls {
			reserved += ansi.StringWidth(c.label) + 2 // brackets
			if c.id == a.focusID() {
				reserved += 2
			}
		}
		prefixWidth := max(0, width-reserved)
		prefix := ansi.Truncate(r.text, max(0, prefixWidth-1), "")
		line.WriteString(a.style("title").Render(prefix))
		line.WriteString(strings.Repeat(" ", prefixWidth-ansi.StringWidth(prefix)))
		left += prefixWidth
	}
	for i, c := range r.controls {
		space := width - (left - x)
		if space <= 0 {
			break
		}
		label := c.label
		if !c.raw {
			label = strings.ReplaceAll(cleanText(a.safe(label)), "\n", " ")
			if c.group == "" || c.selected {
				label = "[" + label + "]"
			}
		}
		if !c.raw && c.id == a.focusID() {
			label = "> " + label
		}
		remaining := len(r.controls) - i
		limit := space
		if remaining > 1 {
			limit = max(1, space/remaining)
		}
		label = ansi.Truncate(label, limit, "...")
		style := a.style("")
		switch {
		case c.run == nil:
			style = a.style("secondary")
		case c.id == a.focusID():
			style = a.style("focus")
		case c.selected:
			style = a.style("selected")
		case c.id == "primary":
			style = a.style("primary")
		}
		line.WriteString(style.Render(label))
		end := left + ansi.StringWidth(label)
		if len(r.controls) == 1 && (c.raw || c.group != "") {
			end = x + width
		}
		if c.run != nil {
			hits = append(hits, location{c, left, end, y})
		}
		left += ansi.StringWidth(label) + 1
		if i+1 < len(r.controls) && left < x+width {
			line.WriteByte(' ')
		}
	}
	return line.String(), hits
}

func (a *App) style(kind string) lipgloss.Style {
	theme := lipgloss.LightDark(a.dark)
	switch kind {
	case "title":
		return lipgloss.NewStyle().Bold(true)
	case "secondary":
		return lipgloss.NewStyle().Foreground(theme(lipgloss.Color("#555F65"), lipgloss.Color("#ADB8C0")))
	case "focus":
		return lipgloss.NewStyle().Reverse(true)
	case "selected":
		return lipgloss.NewStyle().Underline(true).Bold(true)
	case "primary":
		return lipgloss.NewStyle().Bold(true).Foreground(theme(lipgloss.Color("#004E59"), lipgloss.Color("#84DDDF")))
	case "notice":
		return lipgloss.NewStyle().Foreground(theme(lipgloss.Color("#794500"), lipgloss.Color("#F4C17F")))
	case "added":
		return lipgloss.NewStyle().Foreground(theme(lipgloss.Color("#176A35"), lipgloss.Color("#A4DDAF")))
	case "removed":
		return lipgloss.NewStyle().Foreground(theme(lipgloss.Color("#992921"), lipgloss.Color("#FFABA4")))
	default:
		return lipgloss.NewStyle()
	}
}

func (a *App) ensureFocusVisible() {
	l := a.scene()
	for _, p := range l.panes {
		if p.scroll == nil {
			continue
		}
		capacity := p.capacity(l.bodyHeight())
		top := p.top(l.bodyHeight())
		for i, r := range p.body {
			for _, c := range r.controls {
				if c.id == a.focusID() {
					if c.group == "tasks" {
						a.cursor = strings.TrimPrefix(c.id, "task:")
					}
					*p.scroll = min(max(top, i-capacity+1), i)
					return
				}
			}
		}
	}
}

func (a *App) click(x, y int) tea.Cmd {
	_, hits := a.render(a.scene(), true)
	for _, target := range hits {
		if target.y == y && target.x <= x && x < target.end {
			focus := a.focus(target.id)
			return tea.Batch(focus, target.run())
		}
	}
	return nil
}

func (a *App) wheel(x int, up bool) {
	l := a.scene()
	for _, p := range l.panes {
		if p.scroll != nil && p.x <= x && x < p.x+p.width {
			delta := 3
			if up {
				delta = -delta
			}
			a.scrollPane(l, p, delta)
			return
		}
	}
}

func (a *App) scrollKey(key string) {
	l := a.scene()
	if len(l.panes) == 0 {
		return
	}
	p := l.panes[len(l.panes)-1]
	if a.currentPage() == nil && (a.listOnly || strings.HasPrefix(a.focusID(), "task:") || a.focusID() == "new-task") {
		p = l.panes[0]
	}
	size := max(1, p.capacity(l.bodyHeight())-1)
	delta := map[string]int{"up": -1, "down": 1, "pgup": -size, "pgdown": size, "home": -len(p.body), "end": len(p.body)}[key]
	a.scrollPane(l, p, delta)
}

func (a *App) scrollPane(l layout, p pane, delta int) {
	if p.scroll == nil {
		return
	}
	limit := max(0, len(p.body)-p.capacity(l.bodyHeight()))
	*p.scroll = min(max(0, p.top(l.bodyHeight())+delta), limit)
	if s := a.activeTask(); s != nil && p.scroll == &s.scroll[chatView] {
		s.chat.follow = *p.scroll == limit
	}
}
