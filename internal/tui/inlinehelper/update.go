package inlinehelper

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// Update обрабатывает события клавиатуры, тему терминала, спиннер и завершенные фоновые операции.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
			m.help.SetWidth(msg.Width)
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		m.previewVP.SetWidth(max(40, m.effectiveWidth()-4))
		m.previewVP.SetHeight(m.previewViewportHeight())
		if m.mode == modeApproveDetail && m.selectedRev != nil {
			m.refreshPreviewViewport()
		}
		return m, nil

	case tea.BackgroundColorMsg:
		m.hasDark = msg.IsDark()
		m.theme = NewTheme(m.hasDark)
		m.spinner.Style = m.theme.Spinner
		if m.mode == modeApproveDetail && m.selectedRev != nil {
			m.refreshPreviewViewport()
		}
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		if m.busy {
			return m, cmd
		}
		return m, nil

	case snapshotMsg:
		m.busy = false
		m.busyText = ""
		if msg.err != nil {
			m.notice = fmt.Sprintf("Ошибка чтения состояния: %v", msg.err)
			m.noticeIsErr = true
			return m, nil
		}
		m.brief = msg.brief
		m.reviewItems = msg.reviewItems
		m.unresolvedMarkers = msg.unresolvedMarkers
		m.unlockNote = msg.unlockNote
		if m.mode == modeApproveList && len(m.reviewItems) == 0 {
			m.mode = modeMenu
			m.cursor = 0
		}
		if m.mode == modeUnlock && len(m.unresolvedMarkers) == 0 {
			m.mode = modeMenu
			m.cursor = 0
		}
		m.clampCursor()
		return m, nil

	case specBodyMsg:
		if m.selectedRev != nil && m.selectedRev.IsSpec && m.selectedRev.ID == msg.slug {
			if msg.err == nil && strings.TrimSpace(msg.body) != "" {
				m.selectedRev.Body = msg.body
			}
			m.refreshPreviewViewport()
		}
		return m, nil

	case actionDoneMsg:
		m.busy = false
		m.busyText = ""
		var cmds []tea.Cmd

		if msg.startRes != nil {
			m.createdFeat = msg.startRes
			m.mode = modeStartDone
			m.notice = fmt.Sprintf("Создана фича %s (%s)", msg.startRes.Branch, msg.startRes.WorktreeDir)
			m.noticeIsErr = false
			m.detailLines = nil
			cmds = append(cmds,
				tea.Println(m.formatScrollbackLine(false, m.notice, nil)),
				m.loadSnapshotCmd(),
			)
			return m, tea.Batch(cmds...)
		}

		if msg.hitsQuery != "" {
			m.searchHits = msg.hits
			m.searchQuery = msg.hitsQuery
			m.notice = fmt.Sprintf("Найдено совпадений по %q: %d", msg.hitsQuery, len(msg.hits))
			m.noticeIsErr = msg.isErr
			m.detailLines = nil
			var lines []string
			for i, h := range msg.hits {
				lines = append(lines, fmt.Sprintf("%d. [%s] %s (%s)", i+1, h.Zone, h.Title, h.VikingURI))
			}
			cmds = append(cmds, tea.Println(m.formatScrollbackLine(msg.isErr, m.notice, lines)))
			return m, tea.Batch(cmds...)
		}

		m.notice = msg.notice
		m.noticeIsErr = msg.isErr
		m.detailLines = msg.detail
		if msg.notice != "" {
			cmds = append(cmds, tea.Println(m.formatScrollbackLine(msg.isErr, msg.notice, msg.detail)))
		}
		if msg.handledReviewID != "" {
			remaining := make([]reviewItem, 0, len(m.reviewItems))
			for _, it := range m.reviewItems {
				if it.ID != msg.handledReviewID {
					remaining = append(remaining, it)
				}
			}
			m.reviewItems = remaining
			m.selectedRev = nil
			if len(m.reviewItems) > 0 {
				m.mode = modeApproveList
				m.clampCursor()
			} else {
				m.mode = modeMenu
				m.cursor = 0
			}
		} else if msg.goToMenu {
			m.mode = modeMenu
			m.cursor = 0
		}
		if msg.refresh {
			m.busy = true
			m.busyText = "Обновление состояния..."
			cmds = append(cmds, m.spinner.Tick, m.loadSnapshotCmd())
		}
		return m, tea.Batch(cmds...)

	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" {
			m.quitting = true
			return m, tea.Quit
		}
		if m.busy {
			return m, nil
		}
		switch m.mode {
		case modeMenu:
			return m.updateMenu(normalizeNavKey(key))
		case modeWorktrees:
			return m.updateWorktrees(normalizeNavKey(key))
		case modeStart:
			return m.updateStart(msg, key)
		case modeStartDone:
			return m.updateStartDone(normalizeNavKey(key))
		case modeApproveList:
			return m.updateApproveList(normalizeNavKey(key))
		case modeApproveDetail:
			return m.updateApproveDetail(msg, normalizeNavKey(key))
		case modeDone:
			return m.updateDone(normalizeNavKey(key))
		case modeSearch:
			return m.updateSearch(msg, key)
		case modeUnlock:
			return m.updateUnlock(normalizeNavKey(key))
		}
	}
	return m, nil
}

func (m *Model) formatScrollbackLine(isErr bool, headline string, details []string) string {
	tag := m.theme.OK.Render("[OK]")
	if isErr {
		tag = m.theme.Err.Render("[ERR]")
	}
	var b strings.Builder
	b.WriteString(tag + " " + headline)
	for _, d := range details {
		b.WriteString("\n     " + m.theme.Muted.Render(d))
	}
	return b.String()
}

func (m *Model) startBusy(text string, cmd tea.Cmd) tea.Cmd {
	m.busy = true
	m.busyText = text
	return tea.Batch(m.spinner.Tick, cmd)
}

func (m *Model) menuActions() []menuAction {
	var actions []menuAction
	if len(m.unresolvedMarkers) > 0 {
		actions = append(actions, menuAction{
			ID:    "unlock",
			Label: fmt.Sprintf("Снять блокировку аудита (%d)", len(m.unresolvedMarkers)),
			Hint:  "ctx unlock",
		})
	}
	if m.brief != nil {
		switch m.rolloutState().Stage {
		case rolloutNeedHub:
			actions = append(actions, menuAction{
				ID:    "rollout_hub",
				Label: "Подключить Hub (ctx setup / ctx doctor)",
				Hint:  "ctx setup --url ... --token-stdin",
			})
		case rolloutNeedInit:
			actions = append(actions, menuAction{
				ID:    "rollout_init",
				Label: "Инициализировать репозиторий (ctx init)",
				Hint:  "создать хуки .agents/.codex",
			})
		case rolloutNeedDiscovery:
			actions = append(actions, menuAction{
				ID:    "rollout_discover",
				Label: "Проанализировать репозиторий (ctx agent discover)",
				Hint:  "структурный отчет репозитория",
			})
		}
	}
	if m.brief != nil && strings.TrimSpace(m.brief.NextStep.Title) != "" {
		actions = append(actions, menuAction{
			ID:    "next",
			Label: "Следующий шаг: " + m.brief.NextStep.Title,
			Hint:  m.brief.NextStep.CLICommand,
		})
	}
	actions = append(actions, menuAction{
		ID:    "launch",
		Label: fmt.Sprintf("Запустить агента [%s]", m.agent),
		Hint:  "Tab: сменить агента",
	})
	if m.brief != nil && len(m.brief.LinkedWorktrees) > 0 {
		actions = append(actions, menuAction{
			ID:    "worktrees",
			Label: fmt.Sprintf("Переключиться на задачу / worktree (%d)", len(m.brief.LinkedWorktrees)),
			Hint:  "список веток",
		})
	}
	actions = append(actions,
		menuAction{ID: "start", Label: "Начать новую фичу", Hint: "ctx start (worktree + OpenSpec)"},
	)
	if len(m.reviewItems) > 0 {
		actions = append(actions, menuAction{
			ID:    "approve",
			Label: fmt.Sprintf("Утвердить / отклонить (%d)", len(m.reviewItems)),
			Hint:  "ctx approve (просмотр и решение)",
		})
	}
	if active := m.activeChangeName(); active != "" {
		actions = append(actions, menuAction{
			ID:    "done",
			Label: fmt.Sprintf("Завершить фичу (%s)", active),
			Hint:  "ctx done (архив / merge)",
		})
	}
	actions = append(actions,
		menuAction{ID: "doctor", Label: "Диагностика среды", Hint: "ctx doctor"},
		menuAction{ID: "search", Label: "Поиск по материалам", Hint: "ctx search"},
		menuAction{ID: "sync", Label: "Синхронизировать контекст", Hint: "ctx sync (Hub и .ctx/)"},
	)
	if len(actions) > 9 {
		actions = actions[:9]
	}
	return actions
}

func (m *Model) updateMenu(key string) (tea.Model, tea.Cmd) {
	actions := m.menuActions()
	switch key {
	case "q", "esc":
		m.quitting = true
		return m, tea.Quit
	case "up", "k":
		if len(actions) > 0 {
			m.cursor = (m.cursor - 1 + len(actions)) % len(actions)
		}
		return m, nil
	case "down", "j":
		if len(actions) > 0 {
			m.cursor = (m.cursor + 1) % len(actions)
		}
		return m, nil
	case "tab":
		m.cycleAgent()
		return m, nil
	case "?":
		m.help.ShowAll = !m.help.ShowAll
		return m, nil
	case "r":
		return m, m.startBusy("Обновление состояния...", m.loadSnapshotCmd())
	case "enter":
		if m.cursor >= 0 && m.cursor < len(actions) {
			return m.executeMenuAction(actions[m.cursor].ID)
		}
		return m, nil
	}
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		idx := int(key[0] - '1')
		if idx < len(actions) {
			m.cursor = idx
			return m.executeMenuAction(actions[idx].ID)
		}
	}
	return m, nil
}

func (m *Model) executeMenuAction(id string) (tea.Model, tea.Cmd) {
	switch id {
	case "rollout_hub":
		return m, m.startBusy("Диагностика подключения к Hub...", m.doctorCmd())
	case "rollout_init":
		return m, m.startBusy("Инициализация репозитория (ctx init)...", m.initRepoCmd())
	case "rollout_discover":
		return m, m.startBusy("Анализ репозитория...", m.discoverRepoCmd())
	case "next":
		return m.runNextStep()
	case "launch":
		m.result = Result{LaunchAgent: true, Agent: m.agent, WorkDir: m.workDir}
		m.quitting = true
		return m, tea.Quit
	case "worktrees":
		m.mode = modeWorktrees
		m.cursor = 0
		return m, nil
	case "start":
		m.mode = modeStart
		m.startStep = 0
		m.slugInput.SetValue("")
		m.whyInput.SetValue("")
		m.whyInput.Blur()
		return m, m.slugInput.Focus()
	case "approve":
		m.mode = modeApproveList
		m.cursor = 0
		return m, nil
	case "done":
		m.doneChange = m.activeChangeName()
		m.mode = modeDone
		m.cursor = 0
		return m, nil
	case "doctor":
		return m, m.startBusy("Диагностика среды...", m.doctorCmd())
	case "search":
		m.mode = modeSearch
		m.searchHits = nil
		m.searchQuery = ""
		m.searchInput.SetValue("")
		return m, m.searchInput.Focus()
	case "sync":
		return m, m.startBusy("Синхронизация Hub и .ctx/...", m.syncCmd())
	case "unlock":
		m.mode = modeUnlock
		m.cursor = 0
		return m, nil
	}
	return m, nil
}

func (m *Model) runNextStep() (tea.Model, tea.Cmd) {
	if m.brief == nil {
		return m, nil
	}
	step := m.brief.NextStep
	switch step.ID {
	case ctxclient.NextStepStartFeature:
		return m.executeMenuAction("start")
	case ctxclient.NextStepWriteSpec, ctxclient.NextStepLaunchAgent:
		m.result = Result{LaunchAgent: true, Agent: m.agent, WorkDir: m.workDir}
		m.quitting = true
		return m, tea.Quit
	case ctxclient.NextStepArchiveChange:
		m.doneChange = step.ChangeName
		if m.doneChange == "" {
			m.doneChange = m.activeChangeName()
		}
		m.mode = modeDone
		m.cursor = 0
		return m, nil
	case ctxclient.NextStepSyncDrift:
		return m, m.startBusy("Синхронизация .ctx/...", m.syncCmd())
	case ctxclient.NextStepRepinSpec:
		workDir := m.workDir
		change := step.ChangeName
		return m, m.startBusy("Переприкрепление спецификации...", func() tea.Msg {
			b, _, err := ctxclient.RepinLocalSpec(workDir, change)
			if err != nil {
				return actionDoneMsg{notice: err.Error(), isErr: true}
			}
			return actionDoneMsg{
				notice:  fmt.Sprintf("Спецификация %s переприкреплена (sha256=%s).", b.SpecSlug, shortHex(b.SpecSHA256)),
				refresh: true,
			}
		})
	case ctxclient.NextStepAdvanceImpl:
		workDir := m.workDir
		change := step.ChangeName
		return m, m.startBusy("Проверка OpenSpec и переход в implement...", func() tea.Msg {
			if change != "" {
				if issues := openspec.ValidateChange(workDir, change); len(issues) > 0 {
					return actionDoneMsg{notice: fmt.Sprintf("Ошибки валидации OpenSpec (%d): %s", len(issues), issues[0].String()), isErr: true}
				}
			}
			b, err := ctxclient.UpdateWorktreePhaseWithSpec(workDir, contracts.PhaseImplement, change)
			if err != nil {
				return actionDoneMsg{notice: err.Error(), isErr: true}
			}
			return actionDoneMsg{
				notice:  fmt.Sprintf("Фаза переключена на %s (spec=%s).", b.Phase, b.SpecSlug),
				refresh: true,
			}
		})
	case ctxclient.NextStepRunChecks:
		workDir := m.workDir
		return m, m.startBusy("Запуск проверок .harness/checks.json...", func() tea.Msg {
			plan, err := harness.LoadChecksPlan(workDir)
			if err != nil {
				return actionDoneMsg{notice: err.Error(), isErr: true}
			}
			results, passed := harness.RunChecks(context.Background(), workDir, plan)
			lines := make([]string, 0, len(results))
			for _, r := range results {
				st := "PASS"
				if !r.Passed {
					st = "FAIL"
				}
				lines = append(lines, fmt.Sprintf("[%s] %s (%d мс)", st, r.Name, r.DurationMS))
			}
			if !passed {
				return actionDoneMsg{notice: "Проверки верификации не пройдены.", detail: lines, isErr: true, refresh: true}
			}
			if len(lines) == 0 {
				return actionDoneMsg{notice: "Проверки пройдены (.harness/checks.json пуст).", refresh: true}
			}
			return actionDoneMsg{notice: "Все проверки пройдены.", detail: lines, refresh: true}
		})
	case ctxclient.NextStepFixSpec:
		workDir := m.workDir
		change := step.ChangeName
		return m, m.startBusy("Валидация OpenSpec...", func() tea.Msg {
			issues := openspec.ValidateChange(workDir, change)
			if len(issues) == 0 {
				return actionDoneMsg{notice: "OpenSpec валидация пройдена.", refresh: true}
			}
			lines := make([]string, 0, min(5, len(issues)))
			for i := 0; i < len(issues) && i < 5; i++ {
				lines = append(lines, issues[i].String())
			}
			return actionDoneMsg{notice: fmt.Sprintf("Ошибки OpenSpec (%d):", len(issues)), detail: lines, isErr: true, refresh: true}
		})
	default:
		m.notice = fmt.Sprintf("Рекомендуемый шаг: %s (%s)", step.Title, step.CLICommand)
		m.noticeIsErr = false
		return m, nil
	}
}
