package inlinehelper

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var (
	styleBrand   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	styleStrong  = lipgloss.NewStyle().Bold(true)
	styleMuted   = lipgloss.NewStyle().Faint(true)
	styleOK      = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	styleWarn    = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	styleErr     = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	styleCursor  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("14"))
	styleSection = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))
)

// View рендерит компактный inline-виджет без захвата экрана (AltScreen=false).
func (m *Model) View() tea.View {
	if m.quitting {
		var out string
		if m.result.LaunchAgent {
			out = fmt.Sprintf("Запуск %s в %s...\n", m.result.Agent, m.result.WorkDir)
		}
		v := tea.NewView(out)
		v.AltScreen = false
		return v
	}

	var b strings.Builder
	m.renderHeader(&b)
	m.renderNotice(&b)

	if m.busy {
		b.WriteString("  " + styleWarn.Render(m.busyText) + "\n")
	} else {
		switch m.mode {
		case modeMenu:
			m.renderMenu(&b)
		case modeWorktrees:
			m.renderWorktrees(&b)
		case modeStart:
			m.renderStart(&b)
		case modeStartDone:
			m.renderStartDone(&b)
		case modeApproveList:
			m.renderApproveList(&b)
		case modeApproveDetail:
			m.renderApproveDetail(&b)
		case modeDone:
			m.renderDone(&b)
		case modeSearch:
			m.renderSearch(&b)
		}
	}

	m.renderFooter(&b)
	v := tea.NewView(b.String())
	v.AltScreen = false
	return v
}

func (m *Model) renderHeader(b *strings.Builder) {
	repoName := filepath.Base(m.workDir)
	if m.brief == nil {
		b.WriteString(fmt.Sprintf("%s  %s\n", styleBrand.Render("ctx"), styleMuted.Render(repoName)))
		return
	}
	branch := m.brief.Branch
	phase := m.brief.Phase
	parts := []string{
		styleBrand.Render("ctx"),
		styleStrong.Render(repoName),
		fmt.Sprintf("%s", branch),
		fmt.Sprintf("phase=%s", phase),
	}
	if active := m.activeChangeName(); active != "" {
		changeTag := active
		for _, ch := range m.brief.ActiveChanges {
			if ch.Name == active && ch.TotalTasks > 0 {
				changeTag = fmt.Sprintf("%s (%d/%d)", active, ch.DoneTasks, ch.TotalTasks)
				break
			}
		}
		parts = append(parts, "change="+changeTag)
	}
	if m.brief.DirtyCount > 0 {
		parts = append(parts, styleWarn.Render(fmt.Sprintf("dirty=%d", m.brief.DirtyCount)))
	}
	b.WriteString(strings.Join(parts, "  ") + "\n")

	var sub []string
	if m.brief.ControlPlane.Reachable {
		sub = append(sub, styleOK.Render("control-plane: OK"))
		sub = append(sub, styleMuted.Render(m.portalURL()))
	} else {
		sub = append(sub, styleWarn.Render("control-plane: offline"))
	}
	if len(m.reviewItems) > 0 {
		sub = append(sub, styleWarn.Render(fmt.Sprintf("на утверждении: %d", len(m.reviewItems))))
	}
	b.WriteString("  " + strings.Join(sub, "  |  ") + "\n")
}

func (m *Model) renderNotice(b *strings.Builder) {
	if m.notice == "" && len(m.detailLines) == 0 {
		return
	}
	if m.notice != "" {
		st := styleOK
		if m.noticeIsErr {
			st = styleErr
		}
		b.WriteString("  " + st.Render(m.notice) + "\n")
	}
	for _, line := range m.detailLines {
		b.WriteString("    " + styleMuted.Render(truncateRunes(line, max(40, m.width-6))) + "\n")
	}
}

func (m *Model) renderMenu(b *strings.Builder) {
	actions := m.menuActions()
	for i, act := range actions {
		prefix := "  "
		label := fmt.Sprintf("%d. %s", i+1, act.Label)
		if i == m.cursor {
			prefix = styleCursor.Render("> ")
			label = styleCursor.Render(label)
		}
		hint := ""
		if act.Hint != "" {
			hint = "  " + styleMuted.Render(act.Hint)
		}
		b.WriteString(prefix + label + hint + "\n")
	}
}

func (m *Model) renderWorktrees(b *strings.Builder) {
	b.WriteString(styleSection.Render("Связанные задачи / worktree:") + "\n")
	if m.brief == nil {
		return
	}
	for i, wt := range m.brief.LinkedWorktrees {
		prefix := "  "
		meta := fmt.Sprintf("[phase=%s", wt.Phase)
		if wt.ChangeName != "" {
			meta += ", " + wt.ChangeName
			if wt.TotalTasks > 0 {
				meta += fmt.Sprintf(" %d/%d", wt.DoneTasks, wt.TotalTasks)
			}
		}
		if wt.DirtyCount > 0 {
			meta += fmt.Sprintf(", dirty=%d", wt.DirtyCount)
		}
		if wt.BehindMain > 0 {
			meta += fmt.Sprintf(", behind=%d", wt.BehindMain)
		}
		meta += "]"
		line := fmt.Sprintf("%s  %s", wt.Branch, styleMuted.Render(meta))
		if i == m.cursor {
			prefix = styleCursor.Render("> ")
			line = styleCursor.Render(wt.Branch) + "  " + styleMuted.Render(meta)
		}
		b.WriteString(prefix + line + "\n")
	}
}

func (m *Model) renderStart(b *strings.Builder) {
	b.WriteString(styleSection.Render("Новая фича (worktree + OpenSpec):") + "\n")
	b.WriteString("  Название (slug): " + m.slugInput.View() + "\n")
	if m.startStep >= 1 {
		b.WriteString("  Цель (why):      " + m.whyInput.View() + "\n")
	}
}

func (m *Model) renderStartDone(b *strings.Builder) {
	if m.createdFeat == nil {
		return
	}
	b.WriteString(fmt.Sprintf("  Worktree: %s\n", m.createdFeat.WorktreeDir))
	b.WriteString(fmt.Sprintf("  %s  %s\n",
		styleCursor.Render(fmt.Sprintf("[Enter] Запустить %s в новом worktree", m.agent)),
		styleMuted.Render("[Tab] агент  [Esc] вернуться в меню"),
	))
}

func (m *Model) renderApproveList(b *strings.Builder) {
	b.WriteString(styleSection.Render("Ожидают утверждения:") + "\n")
	for i, it := range m.reviewItems {
		prefix := "  "
		meta := fmt.Sprintf("[%s, sha=%s]", it.Kind, shortHex(it.SHA))
		line := fmt.Sprintf("%s  %s  %s", it.ShortID, it.Title, styleMuted.Render(meta))
		if i == m.cursor {
			prefix = styleCursor.Render("> ")
			line = styleCursor.Render(it.ShortID+"  "+it.Title) + "  " + styleMuted.Render(meta)
		}
		b.WriteString(prefix + line + "\n")
	}
}

func (m *Model) renderApproveDetail(b *strings.Builder) {
	if m.selectedRev == nil {
		return
	}
	it := m.selectedRev
	b.WriteString(styleSection.Render(fmt.Sprintf("%s (%s)", it.Title, it.ShortID)) + "\n")
	b.WriteString(fmt.Sprintf("  Тип: %s | SHA-256: %s\n", it.Kind, shortHex(it.SHA)))
	if body := strings.TrimSpace(it.Body); body != "" {
		for _, line := range strings.Split(truncateRunes(body, 320), "\n") {
			b.WriteString("  " + styleMuted.Render(truncateRunes(line, max(40, m.width-4))) + "\n")
		}
	}
}

func (m *Model) renderDone(b *strings.Builder) {
	b.WriteString(styleSection.Render(fmt.Sprintf("Завершить фичу %s:", m.doneChange)) + "\n")
	opts := []string{
		"1. Только архивировать и провалидировать OpenSpec",
		"2. Слить в main, синхронизировать контекст и удалить worktree",
		"3. Слить в main и синхронизировать (оставить worktree)",
	}
	for i, opt := range opts {
		prefix := "  "
		if i == m.cursor {
			prefix = styleCursor.Render("> ")
			opt = styleCursor.Render(opt)
		}
		b.WriteString(prefix + opt + "\n")
	}
}

func (m *Model) renderSearch(b *strings.Builder) {
	b.WriteString(styleSection.Render("Поиск по командным материалам:") + "\n")
	b.WriteString("  Запрос: " + m.searchInput.View() + "\n")
	for i, h := range m.searchHits {
		b.WriteString(fmt.Sprintf("  %d. [%s] %s\n", i+1, h.Zone, styleStrong.Render(h.Title)))
		if snip := truncateRunes(strings.TrimSpace(strings.ReplaceAll(h.Snippet, "\n", " ")), max(40, m.width-8)); snip != "" {
			b.WriteString("     " + styleMuted.Render(snip) + "\n")
		}
	}
}

func (m *Model) renderFooter(b *strings.Builder) {
	var hint string
	switch m.mode {
	case modeMenu:
		hint = "↑/↓ выбор  1-9 быстро  Enter выполнить  Tab агент  r обновить  q выход"
	case modeWorktrees:
		hint = fmt.Sprintf("↑/↓ выбор  Enter запустить %s  f фокус  Tab агент  Esc назад", m.agent)
	case modeStart:
		hint = "Enter далее  Esc отмена"
	case modeStartDone:
		hint = "Enter открыть агента  Tab агент  Esc в меню"
	case modeApproveList:
		hint = "↑/↓ выбор  Enter подробнее  Esc назад"
	case modeApproveDetail:
		if m.selectedRev != nil && !m.selectedRev.IsSpec {
			hint = "a утвердить  r отклонить  Esc назад"
		} else {
			hint = "a утвердить  Esc назад"
		}
	case modeDone:
		hint = "↑/↓ выбор  1-3 быстро  Enter выполнить  Esc назад"
	case modeSearch:
		hint = "Enter искать  Esc в меню"
	}
	b.WriteString(styleMuted.Render(hint) + "\n")
}
