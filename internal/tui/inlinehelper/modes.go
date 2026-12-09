package inlinehelper

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func (m *Model) updateWorktrees(key string) (tea.Model, tea.Cmd) {
	if m.brief == nil || len(m.brief.LinkedWorktrees) == 0 {
		m.mode = modeMenu
		m.cursor = 0
		return m, nil
	}
	wts := m.brief.LinkedWorktrees
	switch key {
	case "esc", "q":
		m.mode = modeMenu
		m.cursor = 0
		return m, nil
	case "up", "k":
		m.cursor = (m.cursor - 1 + len(wts)) % len(wts)
		return m, nil
	case "down", "j":
		m.cursor = (m.cursor + 1) % len(wts)
		return m, nil
	case "tab":
		m.cycleAgent()
		return m, nil
	case "enter":
		wt := wts[m.cursor]
		m.result = Result{LaunchAgent: true, Agent: m.agent, WorkDir: wt.Path}
		m.quitting = true
		return m, tea.Quit
	case "f":
		wt := wts[m.cursor]
		m.workDir = wt.Path
		m.mode = modeMenu
		m.cursor = 0
		m.notice = fmt.Sprintf("Фокус переключен на %s (%s)", wt.Branch, wt.Path)
		m.noticeIsErr = false
		return m, m.startBusy("Загрузка состояния worktree...", m.loadSnapshotCmd())
	}
	return m, nil
}

func (m *Model) updateStart(msg tea.KeyPressMsg, key string) (tea.Model, tea.Cmd) {
	if key == "esc" {
		m.slugInput.Blur()
		m.whyInput.Blur()
		m.mode = modeMenu
		m.cursor = 0
		return m, nil
	}
	if key == "enter" {
		if m.startStep == 0 {
			slug := strings.TrimSpace(m.slugInput.Value())
			if slug == "" {
				m.notice = "Введите название или slug фичи."
				m.noticeIsErr = true
				return m, nil
			}
			m.startStep = 1
			m.slugInput.Blur()
			return m, m.whyInput.Focus()
		}
		slug := strings.TrimSpace(m.slugInput.Value())
		why := strings.TrimSpace(m.whyInput.Value())
		m.slugInput.Blur()
		m.whyInput.Blur()
		return m, m.startBusy(fmt.Sprintf("Создание worktree feat/%s и OpenSpec...", slug), m.startFeatureCmd(slug, why))
	}
	var cmd tea.Cmd
	if m.startStep == 0 {
		m.slugInput, cmd = m.slugInput.Update(msg)
	} else {
		m.whyInput, cmd = m.whyInput.Update(msg)
	}
	return m, cmd
}

func (m *Model) updateStartDone(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "enter":
		if m.createdFeat != nil {
			m.result = Result{LaunchAgent: true, Agent: m.agent, WorkDir: m.createdFeat.WorktreeDir}
			m.quitting = true
			return m, tea.Quit
		}
		m.mode = modeMenu
		return m, nil
	case "tab":
		m.cycleAgent()
		return m, nil
	case "esc", "q":
		if m.createdFeat != nil {
			m.workDir = m.createdFeat.WorktreeDir
		}
		m.mode = modeMenu
		m.cursor = 0
		return m, m.loadSnapshotCmd()
	}
	return m, nil
}

func (m *Model) updateApproveList(key string) (tea.Model, tea.Cmd) {
	if len(m.reviewItems) == 0 {
		m.mode = modeMenu
		m.cursor = 0
		return m, nil
	}
	switch key {
	case "esc", "q":
		m.mode = modeMenu
		m.cursor = 0
		return m, nil
	case "up", "k":
		m.cursor = (m.cursor - 1 + len(m.reviewItems)) % len(m.reviewItems)
		return m, nil
	case "down", "j":
		m.cursor = (m.cursor + 1) % len(m.reviewItems)
		return m, nil
	case "a", "y":
		item := m.reviewItems[m.cursor]
		return m, m.startBusy("Отправка утверждения...", m.approveItemCmd(item))
	case "r", "x":
		item := m.reviewItems[m.cursor]
		if item.IsSpec {
			m.notice = "Черновики спецификаций нельзя отклонить через reject (обновите спецификацию или утвердите ее)."
			m.noticeIsErr = true
			return m, nil
		}
		return m, m.startBusy("Отклонение предложения...", m.rejectProposalCmd(item))
	case "enter":
		item := m.reviewItems[m.cursor]
		m.selectedRev = &item
		m.mode = modeApproveDetail
		m.refreshPreviewViewport()
		if item.IsSpec && strings.TrimSpace(item.Body) == "" && m.cfg.Client != nil {
			cl := m.cfg.Client
			slug := item.ID
			return m, func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				sp, err := cl.GetSpec(ctx, slug)
				if err != nil {
					return specBodyMsg{slug: slug, err: err}
				}
				return specBodyMsg{slug: slug, body: sp.BodyText}
			}
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) refreshPreviewViewport() {
	if m.selectedRev == nil {
		return
	}
	w := max(40, m.width-4)
	m.previewVP.SetWidth(w)
	body := strings.TrimSpace(m.selectedRev.Body)
	if body == "" {
		m.previewVP.SetHeight(2)
		m.previewVP.SetContent(m.theme.Muted.Render("(текст пуст или загружается...)"))
		return
	}
	rendered := RenderMarkdown(body, w, m.hasDark)
	lines := strings.Split(strings.TrimRight(rendered, "\n"), "\n")
	h := min(10, max(3, len(lines)))
	m.previewVP.SetHeight(h)
	m.previewVP.SetContent(strings.TrimRight(rendered, "\n"))
	m.previewVP.SetYOffset(0)
}

func (m *Model) updateApproveDetail(msg tea.KeyPressMsg, key string) (tea.Model, tea.Cmd) {
	if m.selectedRev == nil {
		m.mode = modeApproveList
		return m, nil
	}
	item := *m.selectedRev
	switch key {
	case "esc", "q":
		m.selectedRev = nil
		m.mode = modeApproveList
		return m, nil
	case "a", "y":
		return m, m.startBusy("Отправка утверждения...", m.approveItemCmd(item))
	case "r", "x":
		if item.IsSpec {
			m.notice = "Черновики спецификаций нельзя отклонить через reject (обновите спецификацию или утвердите ее)."
			m.noticeIsErr = true
			return m, nil
		}
		return m, m.startBusy("Отклонение предложения...", m.rejectProposalCmd(item))
	case "up", "k":
		m.previewVP.ScrollUp(1)
		return m, nil
	case "down", "j":
		m.previewVP.ScrollDown(1)
		return m, nil
	case "pgup":
		m.previewVP.ScrollUp(5)
		return m, nil
	case "pgdown":
		m.previewVP.ScrollDown(5)
		return m, nil
	}
	var cmd tea.Cmd
	m.previewVP, cmd = m.previewVP.Update(msg)
	return m, cmd
}

func (m *Model) updateDone(key string) (tea.Model, tea.Cmd) {
	const numOptions = 3
	switch key {
	case "esc", "q":
		m.mode = modeMenu
		m.cursor = 0
		return m, nil
	case "up", "k":
		m.cursor = (m.cursor - 1 + numOptions) % numOptions
		return m, nil
	case "down", "j":
		m.cursor = (m.cursor + 1) % numOptions
		return m, nil
	case "1":
		m.cursor = 0
		return m.runDoneOption(0)
	case "2":
		m.cursor = 1
		return m.runDoneOption(1)
	case "3":
		m.cursor = 2
		return m.runDoneOption(2)
	case "enter":
		return m.runDoneOption(m.cursor)
	}
	return m, nil
}

func (m *Model) runDoneOption(idx int) (tea.Model, tea.Cmd) {
	merge := idx == 1 || idx == 2
	cleanup := idx == 1
	workDir := m.workDir
	change := m.doneChange
	cl := m.cfg.Client
	return m, m.startBusy(fmt.Sprintf("Финализация %s...", m.doneChange), func() tea.Msg {
		res, err := ctxclient.FinishChange(context.Background(), cl, ctxclient.FinishChangeOptions{
			WorktreeDir: workDir,
			ChangeName:  change,
			Merge:       merge,
			Cleanup:     cleanup,
		})
		if err != nil {
			return actionDoneMsg{notice: err.Error(), isErr: true, goToMenu: true}
		}
		parts := []string{}
		if res.ArchiveDir != "" {
			parts = append(parts, "архивировано")
		}
		if res.Merged {
			parts = append(parts, "слито в "+res.MergedInto)
		}
		if res.SyncTriggered {
			parts = append(parts, "sync запущен")
		}
		if res.CleanedUp {
			parts = append(parts, "worktree удален")
		}
		if len(parts) == 0 {
			parts = append(parts, "готово")
		}
		return actionDoneMsg{
			notice:   fmt.Sprintf("Фича %s завершена: %s.", change, strings.Join(parts, ", ")),
			refresh:  !res.CleanedUp,
			goToMenu: true,
		}
	})
}

func (m *Model) updateSearch(msg tea.KeyPressMsg, key string) (tea.Model, tea.Cmd) {
	if key == "esc" {
		m.searchInput.Blur()
		m.mode = modeMenu
		m.cursor = 0
		return m, nil
	}
	if key == "enter" {
		q := strings.TrimSpace(m.searchInput.Value())
		if q == "" {
			return m, nil
		}
		cl := m.cfg.Client
		return m, m.startBusy(fmt.Sprintf("Поиск %q...", q), func() tea.Msg {
			if cl == nil {
				return actionDoneMsg{notice: "control-plane не настроен.", isErr: true}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			hits, err := cl.Search(ctx, q, "", "", 5)
			if err != nil {
				return actionDoneMsg{notice: fmt.Sprintf("Ошибка поиска: %v", err), isErr: true}
			}
			return actionDoneMsg{hits: hits, hitsQuery: q}
		})
	}
	var cmd tea.Cmd
	m.searchInput, cmd = m.searchInput.Update(msg)
	return m, cmd
}

func (m *Model) updateUnlock(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "q":
		m.mode = modeMenu
		m.cursor = 0
		return m, nil
	case "enter", "u", "y":
		stateDir := m.effectiveStateDir()
		reason := m.suggestedUnlockReason()
		return m, m.startBusy("Снятие блокировки аудита...", func() tea.Msg {
			spool, err := harness.OpenAuditSpool(stateDir, "")
			if err != nil {
				return actionDoneMsg{notice: fmt.Sprintf("Ошибка буфера аудита: %v", err), isErr: true, goToMenu: true}
			}
			actor := strings.TrimSpace(os.Getenv("SDD_ACTOR_ID"))
			if actor == "" {
				actor = "dev"
			}
			if err := spool.ReconcileAuditGap("", actor, reason); err != nil {
				return actionDoneMsg{notice: err.Error(), isErr: true, goToMenu: true}
			}
			return actionDoneMsg{
				notice:   "Блокировка аудита снята (" + reason + ").",
				refresh:  true,
				goToMenu: true,
			}
		})
	}
	return m, nil
}
