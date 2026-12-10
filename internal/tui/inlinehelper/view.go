package inlinehelper

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func countRenderedLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
}

func (m *Model) headerString() string {
	var b strings.Builder
	m.renderHeader(&b)
	return b.String()
}

func (m *Model) footerString() string {
	var b strings.Builder
	m.renderFooter(&b)
	return b.String()
}

func (m *Model) availBodyHeight(headerLines, footerLines int) int {
	avail := m.effectiveHeight() - headerLines - footerLines
	if avail < 3 {
		avail = 3
	}
	return avail
}

func (m *Model) previewViewportHeight() int {
	headerLines := countRenderedLines(m.headerString())
	footerLines := countRenderedLines(m.footerString())
	avail := m.availBodyHeight(headerLines, footerLines)
	// В renderApproveDetail 3 строки шапки: заголовок, метаданные, URL.
	h := avail - 3
	if h < 3 {
		h = 3
	}
	return h
}

// View рендерит полноэкранный TUI Charm v2 (AltScreen=true) с закрепленной шапкой сверху,
// динамической основной областью на всю оставшуюся высоту и закрепленным футером внизу.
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

	header := m.headerString()
	footer := m.footerString()
	headerLines := countRenderedLines(header)
	footerLines := countRenderedLines(footer)
	availHeight := m.availBodyHeight(headerLines, footerLines)

	var bodyBuf strings.Builder
	var activeCursor *tea.Cursor
	if m.busy {
		bodyBuf.WriteString("  " + m.spinner.View() + " " + m.theme.Warn.Render(m.busyText) + "\n")
	} else {
		switch m.mode {
		case modeMenu:
			m.renderMenu(&bodyBuf)
		case modeWorktrees:
			m.renderWorktrees(&bodyBuf)
		case modeStart:
			activeCursor = m.renderStart(&bodyBuf)
		case modeStartDone:
			m.renderStartDone(&bodyBuf)
		case modeApproveList:
			m.renderApproveList(&bodyBuf)
		case modeApproveDetail:
			m.renderApproveDetail(&bodyBuf)
		case modeDone:
			m.renderDone(&bodyBuf)
		case modeSearch:
			activeCursor = m.renderSearch(&bodyBuf)
		case modeUnlock:
			m.renderUnlock(&bodyBuf)
		}
	}

	if activeCursor != nil {
		activeCursor.Position.Y += headerLines
	}

	rawBody := strings.TrimSuffix(bodyBuf.String(), "\n")
	var bodyLines []string
	if rawBody != "" {
		bodyLines = strings.Split(rawBody, "\n")
	}
	if len(bodyLines) > availHeight {
		bodyLines = bodyLines[:availHeight]
	}
	for len(bodyLines) < availHeight {
		bodyLines = append(bodyLines, "")
	}

	var out strings.Builder
	out.WriteString(header)
	out.WriteString(strings.Join(bodyLines, "\n"))
	out.WriteString("\n")
	out.WriteString(strings.TrimSuffix(footer, "\n"))

	v := tea.NewView(out.String())
	v.AltScreen = true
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
	branch := m.brief.Branch
	if branch == "DETACHED" || branch == "HEAD" {
		branch = "detached"
	}
	parts := []string{
		m.theme.Brand.Render("ctx"),
		m.theme.Strong.Render(repoName),
		branch,
		"фаза: " + m.brief.Phase,
	}
	if active := m.activeChangeName(); active != "" {
		changeTag := active
		for _, ch := range m.brief.ActiveChanges {
			if ch.Name == active && ch.TotalTasks > 0 {
				changeTag = fmt.Sprintf("%s (%d/%d)", active, ch.DoneTasks, ch.TotalTasks)
				break
			}
		}
		parts = append(parts, "задача: "+changeTag)
	}
	if m.brief.DirtyCount > 0 {
		parts = append(parts, m.theme.Warn.Render(fmt.Sprintf("изменений: %d", m.brief.DirtyCount)))
	}
	b.WriteString(strings.Join(parts, "  ") + "\n")

	var sub []string
	if m.brief.ControlPlane.Reachable {
		sub = append(sub, m.theme.OK.Render("Hub: OK"))
	} else {
		sub = append(sub, m.theme.Warn.Render("Hub: недоступен"))
	}
	if len(m.reviewItems) > 0 {
		sub = append(sub, m.theme.Warn.Render(fmt.Sprintf("на утверждении: %d", len(m.reviewItems))))
	}
	if ds := m.brief.DiscoveryState; ds != nil {
		switch ds.Status {
		case openspec.DiscoveryStatusNeedsDiscovery:
			sub = append(sub, m.theme.Warn.Render("анализ репо: требуется"))
		case openspec.DiscoveryStatusPartial:
			sub = append(sub, m.theme.Warn.Render("анализ репо: частично"))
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
		stateParts := []string{"фаза: " + wt.Phase}
		if wt.DirtyCount > 0 {
			stateParts = append(stateParts, fmt.Sprintf("изменений: %d", wt.DirtyCount))
		}
		if wt.BehindMain > 0 {
			stateParts = append(stateParts, fmt.Sprintf("отстаёт: %d", wt.BehindMain))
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
			truncateRunes(it.Title, max(24, m.effectiveWidth()-44)),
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
	pct := int(math.Round(m.previewVP.ScrollPercent() * 100))
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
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
		if snip := truncateRunes(strings.TrimSpace(strings.ReplaceAll(h.Snippet, "\n", " ")), max(40, m.effectiveWidth()-8)); snip != "" {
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
		b.WriteString(fmt.Sprintf("  - %s  агент: %s  инструмент: %s  фаза: %s\n",
			shortID(mk.ActionID), mk.AgentKind, mk.ToolName, mk.Phase))
	}
	label := "Пояснение: "
	if m.unlockNote != nil && strings.TrimSpace(m.unlockNote.Explanation) != "" {
		label = "Пояснение агента: "
	}
	b.WriteString("  " + m.theme.Strong.Render(label) + truncateRunes(m.suggestedUnlockReason(), max(40, m.effectiveWidth()-24)) + "\n")
	b.WriteString("  " + m.theme.Cursor.Render("[Enter / u] Снять блокировку аудита") + "  " + m.theme.Muted.Render("[Esc] назад") + "\n")
}

func (m *Model) renderFooter(b *strings.Builder) {
	if strings.TrimSpace(m.notice) != "" {
		st := m.theme.OK
		if m.noticeIsErr {
			st = m.theme.Err
		}
		b.WriteString("  " + st.Render(truncateRunes(m.notice, max(40, m.effectiveWidth()-4))) + "\n")
	}
	canReject := false
	if m.mode == modeApproveDetail && m.selectedRev != nil {
		canReject = !m.selectedRev.IsSpec
	} else if m.mode == modeApproveList && m.cursor >= 0 && m.cursor < len(m.reviewItems) {
		canReject = !m.reviewItems[m.cursor].IsSpec
	}
	km := keyMapForMode(m.mode, m.agent, canReject)
	b.WriteString(m.help.View(km) + "\n")
}
