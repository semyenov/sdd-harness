package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// PaletteAction represents one executable command inside the Ctrl+K Command Palette.
type PaletteAction struct {
	ID          string
	Title       string
	Description string
	Shortcut    string
	Keywords    string
	Run         func(*App) tea.Cmd
}

// CommandPalette manages the floating Ctrl+K fuzzy action finder with right-aligned shortcut hints.
type CommandPalette struct {
	Open     bool
	Input    textinput.Model
	Actions  []PaletteAction
	Filtered []PaletteAction
	Cursor   int
}

// NewCommandPalette initializes the CommandPalette with lifecycle and admin actions.
func NewCommandPalette(actions []PaletteAction) CommandPalette {
	ti := textinput.New()
	ti.Placeholder = "Search actions (e.g. phase, checks, merge, archive, default agent)..."
	ti.CharLimit = 120
	cp := CommandPalette{
		Input:   ti,
		Actions: actions,
	}
	cp.applyFilter()
	return cp
}

// Show opens the palette, resets input, and focuses the query field.
func (p *CommandPalette) Show() tea.Cmd {
	p.Open = true
	p.Input.SetValue("")
	p.Cursor = 0
	p.applyFilter()
	return p.Input.Focus()
}

// Hide closes the palette and blurs the input.
func (p *CommandPalette) Hide() {
	p.Open = false
	p.Input.Blur()
}

func (p *CommandPalette) applyFilter() {
	q := strings.ToLower(strings.TrimSpace(p.Input.Value()))
	if q == "" {
		p.Filtered = append([]PaletteAction(nil), p.Actions...)
		if p.Cursor >= len(p.Filtered) {
			p.Cursor = max(0, len(p.Filtered)-1)
		}
		return
	}
	terms := strings.Fields(q)
	var exactMatches []PaletteAction
	var fuzzyMatches []PaletteAction
	for _, act := range p.Actions {
		haystack := strings.ToLower(act.Title + " " + act.Description + " " + act.Keywords + " " + act.Shortcut)
		allExact := true
		allFuzzy := true
		for _, term := range terms {
			if !strings.Contains(haystack, term) {
				allExact = false
				if !fuzzySubseq(term, haystack) {
					allFuzzy = false
					break
				}
			}
		}
		if allExact {
			exactMatches = append(exactMatches, act)
		} else if allFuzzy {
			fuzzyMatches = append(fuzzyMatches, act)
		}
	}
	p.Filtered = append(exactMatches, fuzzyMatches...)
	if p.Cursor >= len(p.Filtered) {
		p.Cursor = max(0, len(p.Filtered)-1)
	}
}

func fuzzySubseq(needle, haystack string) bool {
	ni := 0
	for i := 0; i < len(haystack) && ni < len(needle); i++ {
		if haystack[i] == needle[ni] {
			ni++
		}
	}
	return ni == len(needle)
}

// Update handles keyboard navigation and execution inside the open Command Palette.
func (p *CommandPalette) Update(msg tea.Msg, app *App) tea.Cmd {
	if !p.Open {
		return nil
	}
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "esc", "ctrl+k":
			p.Hide()
			return nil
		case "up", "ctrl+p":
			if p.Cursor > 0 {
				p.Cursor--
			}
			return nil
		case "down", "ctrl+n":
			if p.Cursor < len(p.Filtered)-1 {
				p.Cursor++
			}
			return nil
		case "enter":
			if len(p.Filtered) == 0 || p.Cursor < 0 || p.Cursor >= len(p.Filtered) {
				p.Hide()
				return nil
			}
			chosen := p.Filtered[p.Cursor]
			p.Hide()
			if chosen.Run != nil {
				return chosen.Run(app)
			}
			return nil
		}
	}
	var cmd tea.Cmd
	p.Input, cmd = p.Input.Update(msg)
	p.applyFilter()
	return cmd
}

// View renders the floating Command Palette box with right-aligned shortcut hints.
func (p *CommandPalette) View(theme Theme, maxWidth int) string {
	w := min(max(50, maxWidth-8), 78)
	innerW := w - 6
	var b strings.Builder
	b.WriteString(theme.ModalTitle.Render("Command Palette"))
	b.WriteString("  ")
	b.WriteString(theme.MutedText.Render("Ctrl+K"))
	b.WriteString("\n\n")
	p.Input.SetWidth(max(20, innerW-2))
	b.WriteString(p.Input.View())
	b.WriteString("\n\n")

	if len(p.Filtered) == 0 {
		b.WriteString(theme.MutedText.Render("No matching commands."))
	} else {
		limit := min(len(p.Filtered), 10)
		start := 0
		if p.Cursor >= limit {
			start = p.Cursor - limit + 1
		}
		end := min(len(p.Filtered), start+limit)
		for i := start; i < end; i++ {
			act := p.Filtered[i]
			shortcut := act.Shortcut
			shortcutW := len([]rune(shortcut))
			availLeft := max(16, innerW-shortcutW-4)
			titleCol := min(26, availLeft/2+4)
			descCol := max(0, availLeft-titleCol-1)

			leftText := truncateStr(act.Title, titleCol)
			if descCol > 6 && act.Description != "" {
				leftText = fmt.Sprintf("%-*s %s", titleCol, leftText, truncateStr(act.Description, descCol))
			}

			pad := max(1, innerW-2-len([]rune(leftText))-shortcutW)
			rowText := leftText + strings.Repeat(" ", pad) + shortcut

			if i == p.Cursor {
				b.WriteString(theme.SelectedRow.Width(innerW).Render("| " + rowText))
			} else {
				styledLeft := theme.Row.Render("  " + leftText)
				styledRight := theme.KeyHint.Render(shortcut)
				if shortcut == "" {
					b.WriteString(styledLeft)
				} else {
					b.WriteString(styledLeft + strings.Repeat(" ", pad) + styledRight)
				}
			}
			if i < end-1 {
				b.WriteByte('\n')
			}
		}
	}
	b.WriteString("\n\n")
	b.WriteString(theme.MutedText.Render("Enter run | Up/Down select | Esc close"))
	return theme.ModalBox.Width(w).Render(b.String())
}

// WorktreeSwitcher manages the floating Quick Worktree Switcher (w) overlay.
type WorktreeSwitcher struct {
	Open   bool
	Cursor int
}

// Show opens the Quick Worktree Switcher positioned on the currently active worktree.
func (s *WorktreeSwitcher) Show(app *App) {
	s.Open = true
	s.Cursor = 0
	for i, wt := range app.worktrees {
		if samePath(wt.Path, app.activeWorktree) {
			s.Cursor = i
			break
		}
	}
}

// Hide closes the Quick Worktree Switcher.
func (s *WorktreeSwitcher) Hide() {
	s.Open = false
}

// Update handles navigation and worktree activation inside the floating switcher.
func (s *WorktreeSwitcher) Update(msg tea.Msg, app *App) tea.Cmd {
	if !s.Open {
		return nil
	}
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch km.String() {
	case "esc", "w":
		s.Hide()
		return nil
	case "up", "k":
		if s.Cursor > 0 {
			s.Cursor--
		}
		return nil
	case "down", "j":
		if s.Cursor < len(app.worktrees)-1 {
			s.Cursor++
		}
		return nil
	case "enter":
		s.Hide()
		if len(app.worktrees) == 0 {
			return nil
		}
		wt := app.worktrees[clampIdx(s.Cursor, len(app.worktrees))]
		return app.activateWorktree(wt.Path)
	}
	return nil
}

// View renders the floating Quick Worktree Switcher box.
func (s *WorktreeSwitcher) View(app *App, maxWidth int) string {
	w := min(max(48, maxWidth-10), 74)
	innerW := w - 6
	var b strings.Builder
	b.WriteString(app.theme.ModalTitle.Render("Switch Worktree"))
	b.WriteString("  ")
	b.WriteString(app.theme.MutedText.Render("w"))
	b.WriteString("\n\n")

	if len(app.worktrees) == 0 {
		b.WriteString(app.theme.MutedText.Render("No git worktrees discovered."))
	} else {
		limit := min(len(app.worktrees), 10)
		start := 0
		if s.Cursor >= limit {
			start = s.Cursor - limit + 1
		}
		end := min(len(app.worktrees), start+limit)
		for i := start; i < end; i++ {
			wt := app.worktrees[i]
			activeMark := " "
			if samePath(wt.Path, app.activeWorktree) {
				activeMark = "*"
			}
			label := wt.Branch
			if label == "" {
				label = filepath.Base(wt.Path)
			}
			phase := "-"
			if wt.Session != nil && wt.Session.Phase != "" {
				phase = string(wt.Session.Phase)
			}
			meta := ""
			if wt.IsMain {
				meta += " main"
			}
			if wt.DirtyCount > 0 {
				meta += fmt.Sprintf(" %d mod", wt.DirtyCount)
			}
			if wt.Drifted {
				meta += " DRIFT"
			}
			line := fmt.Sprintf("%s %-22s [%-9s]%s", activeMark, truncateStr(label, 22), phase, meta)
			line = truncateStr(line, innerW-2)
			if i == s.Cursor {
				b.WriteString(app.theme.SelectedRow.Width(innerW).Render("| " + line))
			} else {
				b.WriteString(app.theme.Row.Render("  " + line))
			}
			if i < end-1 {
				b.WriteByte('\n')
			}
		}
	}
	b.WriteString("\n\n")
	b.WriteString(app.theme.MutedText.Render("Enter activate | j/k select | Esc close"))
	return app.theme.ModalBox.Width(w).Render(b.String())
}

// CompositeOverlay places a floating modal box centered above base using Lip Gloss v2 NewLayer/NewCanvas.
func CompositeOverlay(base, overlay string, width, height int) string {
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	baseLayer := lipgloss.NewLayer(base).X(0).Y(0).Z(0)
	ow := lipgloss.Width(overlay)
	oh := lipgloss.Height(overlay)
	x := max(0, (width-ow)/2)
	y := max(1, (height-oh)/2)
	overlayLayer := lipgloss.NewLayer(overlay).X(x).Y(y).Z(1)

	canvas := lipgloss.NewCanvas(width, height)
	comp := lipgloss.NewCompositor(baseLayer, overlayLayer)
	canvas.Compose(comp)
	return canvas.Render()
}
