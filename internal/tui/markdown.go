package tui

import (
	"strings"
	"sync"

	"charm.land/glamour/v2"
)

// MarkdownRenderer wraps glamour/v2 with deterministic dark/light style sync and width caching.
type MarkdownRenderer struct {
	mu       sync.Mutex
	style    string
	width    int
	renderer *glamour.TermRenderer
}

// NewMarkdownRenderer constructs a MarkdownRenderer for the given theme style.
func NewMarkdownRenderer(isDark bool) *MarkdownRenderer {
	st := "light"
	if isDark {
		st = "dark"
	}
	return &MarkdownRenderer{style: st}
}

// SetDark updates the active dark/light stylesheet.
func (m *MarkdownRenderer) SetDark(isDark bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := "light"
	if isDark {
		next = "dark"
	}
	if m.style != next {
		m.style = next
		m.renderer = nil
	}
}

// Render renders Markdown text wrapped to width columns using Glamour v2.
func (m *MarkdownRenderer) Render(md string, width int) string {
	if strings.TrimSpace(md) == "" {
		return ""
	}
	if width < 24 {
		width = 24
	}
	if width > 140 {
		width = 140
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.renderer == nil || m.width != width {
		r, err := glamour.NewTermRenderer(
			glamour.WithStandardStyle(m.style),
			glamour.WithWordWrap(width),
		)
		if err != nil {
			return md
		}
		m.renderer = r
		m.width = width
	}
	out, err := m.renderer.Render(md)
	if err != nil {
		return md
	}
	return strings.TrimRight(out, "\n")
}
