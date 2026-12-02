package tui

import (
	"fmt"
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
	Keywords    string
	Run         func(*App) tea.Cmd
}

// CommandPalette manages the floating Ctrl+K fuzzy action finder.
type CommandPalette struct {
	Open     bool
	Input    textinput.Model
	Actions  []PaletteAction
	Filtered []PaletteAction
	Cursor   int
}

// NewCommandPalette initializes the CommandPalette with default lifecycle actions.
func NewCommandPalette(actions []PaletteAction) CommandPalette {
	ti := textinput.New()
	ti.Placeholder = "Type a lifecycle action (e.g. phase, checks, scaffold, agent)..."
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
		haystack := strings.ToLower(act.Title + " " + act.Description + " " + act.Keywords)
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

// View renders the floating Command Palette box suitable for Lip Gloss v2 layer compositing.
func (p *CommandPalette) View(theme Theme, maxWidth int) string {
	w := min(max(46, maxWidth-8), 76)
	var b strings.Builder
	b.WriteString(theme.ModalTitle.Render("Command Palette (Ctrl+K)"))
	b.WriteString("\n\n")
	p.Input.SetWidth(w - 8)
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
			line := fmt.Sprintf("%-28s %s", truncateStr(act.Title, 28), truncateStr(act.Description, max(12, w-36)))
			if i == p.Cursor {
				b.WriteString(theme.SelectedRow.Width(w - 6).Render("> " + line))
			} else {
				b.WriteString(theme.Row.Render("  " + line))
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
