package main

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"os"
	"strings"
)

type task struct{ title, next, spec, checks string }

var samples = [...]task{
	{"01  Export report", "Review acceptance criteria", "Export rows in stable order", "Schema OK / review pending"},
	{"02  Retry delivery", "Inspect failing retry check", "Stop after three attempts", "Budget OK / backoff failed"},
}
var clients = [...]string{"Codex", "Claude Code"}

type page int

const (
	queue page = iota
	detail
	picker
)

type model struct {
	page                          page
	row, candidate, width, height int
	client                        [len(samples)]int
}

func (model) Init() tea.Cmd { return nil }
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch k := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = k.Width, k.Height
	case tea.KeyPressMsg:
		switch k.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "esc", "backspace":
			if m.page > queue {
				m.page--
			}
		case "enter":
			switch m.page {
			case queue:
				m.page = detail
			case picker:
				m.client[m.row] = m.candidate
				m.page = detail
			}
		case "c":
			if m.page == detail {
				m.page = picker
				m.candidate = m.client[m.row]
			}
		case "up", "down", "k", "j":
			d := 1
			if k.String() == "up" || k.String() == "k" {
				d = -1
			}
			switch m.page {
			case queue:
				m.row = min(len(samples)-1, max(0, m.row+d))
			case picker:
				m.candidate = min(len(clients)-1, max(0, m.candidate+d))
			}
		}
	}
	return m, nil
}
func marker(active bool) string {
	if active {
		return "> "
	}
	return "  "
}
func (m model) View() tea.View {
	lines := []string{"SAMPLE DATA  /  READ ONLY", strings.Repeat("-", max(0, min(m.width, 60)))}
	t := samples[m.row]
	switch m.page {
	case queue:
		lines = append(lines, "TASK QUEUE")
		for i, s := range samples {
			lines = append(lines, marker(i == m.row)+s.title)
		}
		lines = append(lines, "Up/Down: move   Enter: open   q: quit")
	case detail:
		lines = append(lines, t.title, "Next action: "+t.next, "Spec: "+t.spec, "Checks: "+t.checks, "Local client: "+clients[m.client[m.row]], "c: choose client   Esc: back   q: quit")
	case picker:
		lines = append(lines, "LOCAL CLIENT  /  preview only")
		for i, c := range clients {
			lines = append(lines, marker(i == m.candidate)+c)
		}
		lines = append(lines, "Up/Down: move   Enter: select   Esc: back   q: quit")
	}
	if m.width < 52 || m.height < len(lines) {
		lines = []string{"Sample preview: resize to 52x8 | q: quit"}
	}
	for i, s := range lines {
		lines[i] = s[:min(len(s), max(0, m.width))]
	}
	v := tea.NewView(strings.Join(lines[:min(len(lines), max(0, m.height))], "\n"))
	v.AltScreen = true
	return v
}
func main() {
	if _, err := tea.NewProgram(model{width: 80, height: 24}).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
