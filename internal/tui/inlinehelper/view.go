package inlinehelper

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// View рендерит компактный inline-виджет Charm v2 без захвата экрана (AltScreen=false),
// с нативным курсором, прогрессом и статусом вкладки терминала.
func (m *Model) View() tea.View {
	if m.quitting {
		var out string
		if m.result.LaunchAgent {
			out = fmt.Sprintf("Запуск %s в %s...\n", m.result.Agent, m.result.WorkDir)
		}
		v := tea.NewView(out)
		v.AltScreen = false
		v.ProgressBar = tea.NewProgressBar(tea.ProgressBarNone, 0)
		v.ProgramStatus = &tea.ProgramStatus{State: tea.ProgramStateDone}
		return v
	}

	var b strings.Builder
	m.renderHeader(&b)

	var activeCursor *tea.Cursor
	if m.busy {
		b.WriteString("  " + m.spinner.View() + " " + m.theme.Warn.Render(m.busyText) + "\n")
	} else {
		switch m.mode {
		case modeMenu:
			m.renderMenu(&b)
		case modeWorktrees:
			m.renderWorktrees(&b)
		case modeStart:
			activeCursor = m.renderStart(&b)
		case modeStartDone:
			m.renderStartDone(&b)
		case modeApproveList:
			m.renderApproveList(&b)
		case modeApproveDetail:
			m.renderApproveDetail(&b)
		case modeDone:
			m.renderDone(&b)
		case modeSearch:
			activeCursor = m.renderSearch(&b)
		case modeUnlock:
			m.renderUnlock(&b)
		}
	}

	m.renderFooter(&b)
	v := tea.NewView(b.String())
	v.AltScreen = false
	v.Cursor = activeCursor
	if m.busy {
		v.ProgressBar = tea.NewProgressBar(tea.ProgressBarIndeterminate, 0)
		v.ProgramStatus = &tea.ProgramStatus{State: tea.ProgramStateWorking, Message: m.busyText}
	} else {
		v.ProgressBar = tea.NewProgressBar(tea.ProgressBarNone, 0)
		v.ProgramStatus = &tea.ProgramStatus{State: tea.ProgramStateIdle}
	}
	return v
}

func (m *Model) renderHeader(b *strings.Builder) {
	repoName := filepath.Base(m.workDir)
	if m.brief == nil {
		b.WriteString(fmt.Sprintf("%s  %s\n", m.theme.Brand.Render("ctx"), m.theme.Muted.Render(repoName)))
		return
	}
	parts := []string{
		m.theme.Brand.Render("ctx"),
		m.theme.Strong.Render(repoName),
		m.brief.Branch,
		"phase=" + m.brief.Phase,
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
		parts = append(parts, m.theme.Warn.Render(fmt.Sprintf("dirty=%d", m.brief.DirtyCount)))
	}
	b.WriteString(strings.Join(parts, "  ") + "\n")

	var sub []string
	if m.brief.ControlPlane.Reachable {
		sub = append(sub, m.theme.OK.Render("control-plane: OK"))
	} else {
		sub = append(sub, m.theme.Warn.Render("control-plane: offline"))
	}
	if len(m.reviewItems) > 0 {
		sub = append(sub, m.theme.Warn.Render(fmt.Sprintf("на утверждении: %d", len(m.reviewItems))))
	}
	if ds := m.brief.DiscoveryState; ds != nil {
		switch ds.Status {
		case openspec.DiscoveryStatusNeedsDiscovery:
			sub = append(sub, m.theme.Warn.Render("discovery: требуется"))
		case openspec.DiscoveryStatusPartial:
			sub = append(sub, m.theme.Warn.Render("discovery: частично"))
		}
	}
	if len(m.brief.ActiveLeases) > 0 {
		sub = append(sub, m.theme.OK.Render(fmt.Sprintf("агентов: %d", len(m.brief.ActiveLeases))))
	}
	waitingPages := 0
	for _, l := range m.brief.ActiveLeases {
		if strings.TrimSpace(l.WaitingPageID) != "" {
			waitingPages++
		}
	}
	if checkpoints := max(waitingPages, m.brief.ControlPlane.OpenInboxCount); checkpoints > 0 {
		sub = append(sub, m.theme.Warn.Render(fmt.Sprintf("чекпоинтов: %d", checkpoints)))
	}
	if wp := m.brief.WavePlan; wp != nil && (len(wp.Waves) > 0 || len(wp.PathOverlaps) > 0 || len(wp.Cycles) > 0) {
		waveTag := fmt.Sprintf("волн: %d", len(wp.Waves))
		var warnings []string
		if len(wp.PathOverlaps) > 0 {
			warnings = append(warnings, fmt.Sprintf("конфликтов путей: %d", len(wp.PathOverlaps)))
		}
		if len(wp.Cycles) > 0 {
			warnings = append(warnings, fmt.Sprintf("циклов: %d", len(wp.Cycles)))
		}
		if len(warnings) > 0 {
			sub = append(sub, m.theme.Warn.Render(fmt.Sprintf("%s (%s)", waveTag, strings.Join(warnings, ", "))))
		} else {
			sub = append(sub, m.theme.Muted.Render(waveTag))
		}
	}
	if len(m.unresolvedMarkers) > 0 {
		sub = append(sub, m.theme.Err.Render(fmt.Sprintf("блокировка аудита: %d", len(m.unresolvedMarkers))))
	}
	b.WriteString("  " + strings.Join(sub, "  |  ") + "\n")
	if line := m.renderRolloutProgress(); line != "" {
		b.WriteString("  " + line + "\n")
	}
}

func (m *Model) renderRolloutProgress() string {
	if m.brief == nil {
		return ""
	}
	st := m.rolloutState()
	if st.Stage == rolloutReady {
		return ""
	}
	renderStep := func(done, active bool, label string) string {
		switch {
		case done:
			return m.theme.OK.Render("[✓] " + label)
		case active:
			return m.theme.Cursor.Render("[→] " + label)
		default:
			return m.theme.Muted.Render("[ ] " + label)
		}
	}
	sep := m.theme.Muted.Render(" · ")
	parts := []string{
		renderStep(st.Stage > rolloutNeedHub, st.Stage == rolloutNeedHub, "Hub"),
		renderStep(st.Stage > rolloutNeedInit, st.Stage == rolloutNeedInit, "Init"),
		renderStep(st.Stage > rolloutNeedDiscovery, st.Stage == rolloutNeedDiscovery, "Discovery"),
	}
	return m.theme.Section.Render("Внедрение:") + " " + strings.Join(parts, sep)
}

func (m *Model) renderMenu(b *strings.Builder) {
	actions := m.menuActions()
	for i, act := range actions {
		prefix := "  "
		var label string
		if i < 9 {
			label = fmt.Sprintf("%d. %s", i+1, act.Label)
		} else {
			label = "   " + act.Label
		}
		if i == m.cursor {
			prefix = m.theme.Cursor.Render("> ")
			label = m.theme.Cursor.Render(label)
		}
		hint := ""
		if act.Hint != "" {
			hint = "  " + m.theme.Muted.Render(act.Hint)
		}
		b.WriteString(prefix + label + hint + "\n")
	}
}

func (m *Model) renderWorktrees(b *strings.Builder) {
	b.WriteString(m.theme.Section.Render("Связанные задачи / worktree:") + "\n")
	if m.brief == nil {
		return
	}
	rows := make([][]string, 0, len(m.brief.LinkedWorktrees))
	for i, wt := range m.brief.LinkedWorktrees {
		mark := " "
		if i == m.cursor {
			mark = ">"
		}
		taskCol := "-"
		if wt.ChangeName != "" {
			taskCol = wt.ChangeName
			if wt.TotalTasks > 0 {
				taskCol = fmt.Sprintf("%s (%d/%d)", wt.ChangeName, wt.DoneTasks, wt.TotalTasks)
			}
		}
		stateParts := []string{"phase=" + wt.Phase}
		if wt.DirtyCount > 0 {
			stateParts = append(stateParts, fmt.Sprintf("dirty=%d", wt.DirtyCount))
		}
		if wt.BehindMain > 0 {
			stateParts = append(stateParts, fmt.Sprintf("behind=%d", wt.BehindMain))
		}
		rows = append(rows, []string{mark, wt.Branch, taskCol, strings.Join(stateParts, ", ")})
	}
	t := table.New().
		BorderTop(false).
		BorderBottom(false).
		BorderLeft(false).
		BorderRight(false).
		BorderHeader(false).
		BorderColumn(false).
		BorderRow(false).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			st := lipgloss.NewStyle().PaddingRight(2)
			if row == m.cursor {
				if col <= 1 {
					return st.Inherit(m.theme.Cursor)
				}
				return st.Inherit(m.theme.Strong)
			}
			if col == 3 {
				return st.Inherit(m.theme.Muted)
			}
			return st
		})
	b.WriteString(t.Render() + "\n")
}

func (m *Model) renderStart(b *strings.Builder) *tea.Cursor {
	b.WriteString(m.theme.Section.Render("Новая фича (worktree + OpenSpec):") + "\n")
	const slugPrefix = "  Название (slug): "
	slugLineY := strings.Count(b.String(), "\n")
	b.WriteString(slugPrefix + m.slugInput.View() + "\n")
	if m.startStep == 0 {
		if c := m.slugInput.Cursor(); c != nil {
			c.Position.X += lipgloss.Width(slugPrefix)
			c.Position.Y += slugLineY
			return c
		}
		return nil
	}
	const whyPrefix = "  Цель (why):      "
	whyLineY := strings.Count(b.String(), "\n")
	b.WriteString(whyPrefix + m.whyInput.View() + "\n")
	if c := m.whyInput.Cursor(); c != nil {
		c.Position.X += lipgloss.Width(whyPrefix)
		c.Position.Y += whyLineY
		return c
	}
	return nil
}

func (m *Model) renderStartDone(b *strings.Builder) {
	if m.createdFeat == nil {
		return
	}
	b.WriteString(fmt.Sprintf("  Worktree: %s\n", m.createdFeat.WorktreeDir))
	b.WriteString(fmt.Sprintf("  %s  %s\n",
		m.theme.Cursor.Render(fmt.Sprintf("[Enter] Запустить %s в новом worktree", m.agent)),
		m.theme.Muted.Render("[Tab] агент  [Esc] вернуться в меню"),
	))
}

func (m *Model) renderApproveList(b *strings.Builder) {
	b.WriteString(m.theme.Section.Render("Ожидают утверждения:") + "\n")
	rows := make([][]string, 0, len(m.reviewItems))
	for i, it := range m.reviewItems {
		mark := " "
		if i == m.cursor {
			mark = ">"
		}
		rows = append(rows, []string{
			mark,
			it.ShortID,
			truncateRunes(it.Title, 44),
			fmt.Sprintf("[%s, sha=%s]", it.Kind, shortHex(it.SHA)),
		})
	}
	t := table.New().
		BorderTop(false).
		BorderBottom(false).
		BorderLeft(false).
		BorderRight(false).
		BorderHeader(false).
		BorderColumn(false).
		BorderRow(false).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			st := lipgloss.NewStyle().PaddingRight(2)
			if row == m.cursor {
				if col <= 2 {
					return st.Inherit(m.theme.Cursor)
				}
				return st.Inherit(m.theme.Muted)
			}
			if col == 3 {
				return st.Inherit(m.theme.Muted)
			}
			return st
		})
	b.WriteString(t.Render() + "\n")
}

func (m *Model) renderApproveDetail(b *strings.Builder) {
	if m.selectedRev == nil {
		return
	}
	it := m.selectedRev
	pct := int(m.previewVP.ScrollPercent() * 100)
	b.WriteString(m.theme.Section.Render(fmt.Sprintf("%s (%s)", it.Title, it.ShortID)) + "\n")
	b.WriteString(fmt.Sprintf("  Тип: %s | SHA-256: %s | %s\n",
		it.Kind,
		shortHex(it.SHA),
		m.theme.Muted.Render(fmt.Sprintf("прокрутка %d%%", pct)),
	))
	b.WriteString("  " + m.theme.Muted.Render("URL: "+m.canonicalReviewURL(*it)) + "\n")
	b.WriteString(m.previewVP.View() + "\n")
}

func (m *Model) renderDone(b *strings.Builder) {
	b.WriteString(m.theme.Section.Render(fmt.Sprintf("Завершить фичу %s:", m.doneChange)) + "\n")
	opts := []string{
		"1. Только архивировать и провалидировать OpenSpec",
		"2. Слить в main, синхронизировать контекст и удалить worktree",
		"3. Слить в main и синхронизировать (оставить worktree)",
	}
	for i, opt := range opts {
		prefix := "  "
		if i == m.cursor {
			prefix = m.theme.Cursor.Render("> ")
			opt = m.theme.Cursor.Render(opt)
		}
		b.WriteString(prefix + opt + "\n")
	}
}

func (m *Model) renderSearch(b *strings.Builder) *tea.Cursor {
	b.WriteString(m.theme.Section.Render("Поиск по командным материалам:") + "\n")
	const searchPrefix = "  Запрос: "
	lineY := strings.Count(b.String(), "\n")
	b.WriteString(searchPrefix + m.searchInput.View() + "\n")
	for i, h := range m.searchHits {
		b.WriteString(fmt.Sprintf("  %d. [%s] %s\n", i+1, h.Zone, m.theme.Strong.Render(h.Title)))
		if snip := truncateRunes(strings.TrimSpace(strings.ReplaceAll(h.Snippet, "\n", " ")), max(40, m.width-8)); snip != "" {
			b.WriteString("     " + m.theme.Muted.Render(snip) + "\n")
		}
	}
	if c := m.searchInput.Cursor(); c != nil {
		c.Position.X += lipgloss.Width(searchPrefix)
		c.Position.Y += lineY
		return c
	}
	return nil
}

func (m *Model) renderUnlock(b *strings.Builder) {
	b.WriteString(m.theme.Section.Render(fmt.Sprintf("Неразрешенные маркеры аудита (%d):", len(m.unresolvedMarkers))) + "\n")
	for _, mk := range m.unresolvedMarkers {
		b.WriteString(fmt.Sprintf("  - %s  agent=%s  tool=%s  phase=%s\n",
			shortID(mk.ActionID), mk.AgentKind, mk.ToolName, mk.Phase))
	}
	label := "Пояснение: "
	if m.unlockNote != nil && strings.TrimSpace(m.unlockNote.Explanation) != "" {
		label = "Пояснение агента: "
	}
	b.WriteString("  " + m.theme.Strong.Render(label) + truncateRunes(m.suggestedUnlockReason(), max(40, m.width-24)) + "\n")
	b.WriteString("  " + m.theme.Cursor.Render("[Enter / u] Снять блокировку аудита") + "  " + m.theme.Muted.Render("[Esc] назад") + "\n")
}

func (m *Model) renderFooter(b *strings.Builder) {
	canReject := false
	if m.mode == modeApproveDetail && m.selectedRev != nil {
		canReject = !m.selectedRev.IsSpec
	} else if m.mode == modeApproveList && m.cursor >= 0 && m.cursor < len(m.reviewItems) {
		canReject = !m.reviewItems[m.cursor].IsSpec
	}
	km := keyMapForMode(m.mode, m.agent, canReject)
	b.WriteString(m.help.View(km) + "\n")
}
