package main

import (
	tea "charm.land/bubbletea/v2"
	"strings"
	"testing"
)

func TestReview(t *testing.T) {
	m := model{width: 80, height: 24}
	press := func(code rune) {
		t.Helper()
		next, cmd := m.Update(tea.KeyPressMsg{Code: code})
		if cmd != nil {
			t.Fatal("unexpected command")
		}
		m = next.(model)
	}
	see := func(s string) {
		t.Helper()
		if !strings.Contains(m.View().Content, s) {
			t.Fatalf("missing %q in %q", s, m.View().Content)
		}
	}
	press(tea.KeyDown)
	press(tea.KeyEnter)
	see(samples[1].next)
	see(samples[1].spec)
	see(samples[1].checks)
	press('c')
	press('j')
	press(tea.KeyEsc)
	see("Local client: Codex")
	press('c')
	press(tea.KeyDown)
	press(tea.KeyEnter)
	see("Local client: Claude Code")
	press(tea.KeyEsc)
	see("> " + samples[1].title)
	press('k')
	press(tea.KeyEnter)
	see("Local client: Codex")
	small, _ := m.Update(tea.WindowSizeMsg{Width: 20, Height: 2})
	if len(small.View().Content) > 20 {
		t.Fatal("resize overflow")
	}
	large, _ := small.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if large.View().Content != m.View().Content {
		t.Fatal("resize lost detail")
	}
	if _, cmd := m.Update(tea.KeyPressMsg{Code: 'q'}); cmd == nil {
		t.Fatal("missing quit command")
	}
}
