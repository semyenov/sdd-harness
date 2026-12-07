package inlinehelper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"github.com/charmbracelet/x/term"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// ErrNoTTY возвращается при запуске inline-помощника вне интерактивного терминала.
var ErrNoTTY = errors.New("для inline-помощника ctx требуется интерактивный терминал (TTY)")

// IsTerminal сообщает, подключен ли файловый дескриптор к интерактивному терминалу (TTY).
func IsTerminal(f *os.File) bool {
	return f != nil && term.IsTerminal(f.Fd())
}

// Config задает параметры inline terminal helper.
type Config struct {
	WorkDir           string
	DefaultAgent      string
	WorktreeParentDir string
	ControlPlaneURL   string
	ExplicitToken     string
	SockPath          string
	StateDir          string
	Client            *ctxclient.Client
}

// Result описывает итог завершения inline-помощника (например, передачу TTY агенту).
type Result struct {
	LaunchAgent bool
	Agent       string
	WorkDir     string
}

type helperMode int

const (
	modeMenu helperMode = iota
	modeWorktrees
	modeStart
	modeStartDone
	modeApproveList
	modeApproveDetail
	modeDone
	modeSearch
	modeUnlock
)

type menuAction struct {
	ID    string
	Label string
	Hint  string
}

type reviewItem struct {
	IsSpec   bool
	ID       string // proposal ID или spec slug
	ShortID  string
	Kind     string
	Title    string
	SHA      string
	Revision int64
	Body     string
}

type snapshotMsg struct {
	brief             *ctxclient.BriefSummary
	reviewItems       []reviewItem
	unresolvedMarkers []harness.PendingActionMarker
	unlockNote        *harness.UnlockNote
	err               error
}

type specBodyMsg struct {
	slug string
	body string
	err  error
}

type actionDoneMsg struct {
	notice    string
	detail    []string
	isErr     bool
	refresh   bool
	goToMenu  bool
	startRes  *ctxclient.StartFeatureResult
	hits      []store.SearchHit
	hitsQuery string
}

var agentCycle = []string{"pigo", "codex", "agy"}

// Model реализует компактный inline terminal helper поверх Charm v2 (AltScreen=false).
type Model struct {
	cfg      Config
	workDir  string
	agent    string
	mode     helperMode
	cursor   int
	width    int
	hasDark  bool
	theme    Theme
	busy     bool
	busyText string
	quitting bool
	result   Result

	spinner   spinner.Model
	help      help.Model
	previewVP viewport.Model

	brief             *ctxclient.BriefSummary
	reviewItems       []reviewItem
	selectedRev       *reviewItem
	unresolvedMarkers []harness.PendingActionMarker
	unlockNote        *harness.UnlockNote

	notice      string
	noticeIsErr bool
	detailLines []string

	// Состояние inline-форм (создание фичи и поиск).
	startStep   int // 0 = slug, 1 = why
	slugInput   textinput.Model
	whyInput    textinput.Model
	createdFeat *ctxclient.StartFeatureResult
	searchInput textinput.Model
	searchHits  []store.SearchHit
	searchQuery string
	doneChange  string
}

// New создает модель inline terminal helper для указанного каталога и конфигурации.
func New(cfg Config) *Model {
	wd := strings.TrimSpace(cfg.WorkDir)
	if wd == "" {
		wd = "."
	}
	if abs, err := filepath.Abs(wd); err == nil {
		wd = abs
	}
	agent := normalizeAgent(cfg.DefaultAgent)
	theme := NewTheme(true)

	slugIn := textinput.New()
	slugIn.Placeholder = "например, simplify-cli"
	slugIn.CharLimit = 80
	slugIn.SetWidth(42)
	slugIn.SetVirtualCursor(false)

	whyIn := textinput.New()
	whyIn.Placeholder = "необязательно: краткая цель (Enter пропустить)"
	whyIn.CharLimit = 200
	whyIn.SetWidth(54)
	whyIn.SetVirtualCursor(false)

	searchIn := textinput.New()
	searchIn.Placeholder = "запрос для поиска по материалам и спецификациям"
	searchIn.CharLimit = 160
	searchIn.SetWidth(54)
	searchIn.SetVirtualCursor(false)

	sp := spinner.New(
		spinner.WithSpinner(spinner.Line),
		spinner.WithStyle(theme.Spinner),
	)

	h := help.New()
	h.SetWidth(88)
	h.ShortSeparator = "  "

	vp := viewport.New(viewport.WithWidth(84), viewport.WithHeight(10))

	return &Model{
		cfg:         cfg,
		workDir:     wd,
		agent:       agent,
		mode:        modeMenu,
		width:       88,
		hasDark:     true,
		theme:       theme,
		busy:        true,
		busyText:    "Загрузка состояния...",
		spinner:     sp,
		help:        h,
		previewVP:   vp,
		slugInput:   slugIn,
		whyInput:    whyIn,
		searchInput: searchIn,
	}
}

// Run запускает inline terminal helper на интерактивных потоках in/out.
func Run(cfg Config, in, out *os.File) (Result, error) {
	if in == nil || out == nil || !term.IsTerminal(in.Fd()) || !term.IsTerminal(out.Fd()) {
		return Result{}, ErrNoTTY
	}
	m := New(cfg)
	p := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out))
	finalModel, err := p.Run()
	if err != nil {
		return Result{}, err
	}
	if fm, ok := finalModel.(*Model); ok && fm != nil {
		return fm.Result(), nil
	}
	return m.Result(), nil
}

// Result возвращает итоговое решение после выхода из inline-помощника.
func (m *Model) Result() Result {
	return m.result
}

// Init запрашивает тему терминала, запускает тик спиннера и первоначальную загрузку состояния.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(
		tea.RequestBackgroundColor,
		m.spinner.Tick,
		m.loadSnapshotCmd(),
	)
}

// Update обрабатывает события клавиатуры, тему терминала, спиннер и завершенные фоновые операции.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
			m.help.SetWidth(msg.Width)
			m.previewVP.SetWidth(max(40, msg.Width-4))
			if m.mode == modeApproveDetail && m.selectedRev != nil {
				m.refreshPreviewViewport()
			}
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
		if msg.goToMenu {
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
			return m.updateMenu(key)
		case modeWorktrees:
			return m.updateWorktrees(key)
		case modeStart:
			return m.updateStart(msg, key)
		case modeStartDone:
			return m.updateStartDone(key)
		case modeApproveList:
			return m.updateApproveList(key)
		case modeApproveDetail:
			return m.updateApproveDetail(msg, key)
		case modeDone:
			return m.updateDone(key)
		case modeSearch:
			return m.updateSearch(msg, key)
		case modeUnlock:
			return m.updateUnlock(key)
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
			Hint:  "ctx approve (Markdown, без SHA)",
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
		menuAction{ID: "sync", Label: "Синхронизировать контекст", Hint: "ctx sync (control-plane + .ctx/)"},
	)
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
		return m, m.startBusy("Синхронизация control-plane и .ctx/...", m.syncCmd())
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

func (m *Model) effectiveStateDir() string {
	if s := strings.TrimSpace(m.cfg.StateDir); s != "" {
		return s
	}
	if s := strings.TrimSpace(os.Getenv("SDD_HARNESS_STATE_DIR")); s != "" {
		return s
	}
	return "/tmp"
}

func (m *Model) loadSnapshotCmd() tea.Cmd {
	workDir := m.workDir
	stateDir := m.effectiveStateDir()
	cl := m.cfg.Client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		brief, err := ctxclient.BuildBrief(ctx, cl, workDir)
		if err != nil {
			return snapshotMsg{err: err}
		}
		markers, note := inspectAuditSpoolReadOnly(stateDir)
		var items []reviewItem
		if cl != nil && brief.ControlPlane.Reachable {
			if props, pErr := cl.ListProposals(ctx, contracts.ProposalPending); pErr == nil {
				for _, p := range props {
					items = append(items, reviewItem{
						IsSpec:  false,
						ID:      p.ID,
						ShortID: shortID(p.ID),
						Kind:    string(p.Kind),
						Title:   p.Title,
						SHA:     p.BlobSHA256,
						Body:    p.BodyText,
					})
				}
			}
			if specs, sErr := cl.ListSpecs(ctx); sErr == nil {
				for _, sp := range specs {
					if sp.Status != contracts.SpecApproved {
						items = append(items, reviewItem{
							IsSpec:   true,
							ID:       sp.Slug,
							ShortID:  sp.Slug,
							Kind:     "spec/" + string(sp.Status),
							Title:    sp.Title,
							SHA:      sp.CurrentSHA256,
							Revision: sp.Revision,
							Body:     sp.BodyText,
						})
					}
				}
			}
		}
		return snapshotMsg{brief: brief, reviewItems: items, unresolvedMarkers: markers, unlockNote: note}
	}
}

func (m *Model) startFeatureCmd(slug, why string) tea.Cmd {
	workDir := m.workDir
	parentDir := m.cfg.WorktreeParentDir
	cl := m.cfg.Client
	return func() tea.Msg {
		res, err := ctxclient.StartFeature(context.Background(), cl, ctxclient.StartFeatureOptions{
			Repo:      workDir,
			Name:      slug,
			Why:       why,
			BaseRef:   "HEAD",
			ParentDir: parentDir,
		})
		if err != nil {
			return actionDoneMsg{notice: err.Error(), isErr: true, goToMenu: true}
		}
		return actionDoneMsg{startRes: res}
	}
}

func inspectAuditSpoolReadOnly(stateDir string) ([]harness.PendingActionMarker, *harness.UnlockNote) {
	spoolRoot := filepath.Join(strings.TrimSpace(stateDir), "audit_spool")
	info, err := os.Stat(spoolRoot)
	if err != nil || !info.IsDir() {
		return nil, nil
	}
	markersDir := filepath.Join(spoolRoot, "markers")
	entries, err := os.ReadDir(markersDir)
	if err != nil {
		return nil, nil
	}
	var markers []harness.PendingActionMarker
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(markersDir, entry.Name()))
		if rErr != nil {
			continue
		}
		var mk harness.PendingActionMarker
		if err := json.Unmarshal(raw, &mk); err != nil {
			continue
		}
		if strings.TrimSpace(mk.ActionID) == "" {
			mk.ActionID = strings.TrimSuffix(entry.Name(), ".json")
		}
		markers = append(markers, mk)
	}
	sort.Slice(markers, func(i, j int) bool {
		if !markers[i].CreatedAt.Equal(markers[j].CreatedAt) {
			return markers[i].CreatedAt.Before(markers[j].CreatedAt)
		}
		return markers[i].ActionID < markers[j].ActionID
	})
	if len(markers) == 0 {
		return nil, nil
	}
	rawNote, err := os.ReadFile(filepath.Join(spoolRoot, "unlock_note.json"))
	if err != nil {
		return markers, nil
	}
	var note harness.UnlockNote
	if err := json.Unmarshal(rawNote, &note); err != nil || strings.TrimSpace(note.Explanation) == "" {
		return markers, nil
	}
	if len(note.MarkerIDs) > 0 {
		active := make(map[string]bool, len(markers))
		for _, m := range markers {
			active[m.ActionID] = true
		}
		matched := false
		for _, id := range note.MarkerIDs {
			if active[id] {
				matched = true
				break
			}
		}
		if !matched {
			return markers, nil
		}
	}
	return markers, &note
}

func (m *Model) effectiveSockPath() string {
	if s := strings.TrimSpace(m.cfg.SockPath); s != "" {
		return s
	}
	if s := strings.TrimSpace(os.Getenv("SDD_HARNESS_SOCK")); s != "" {
		return s
	}
	return "/tmp/sdd-harnessd.sock"
}

func (m *Model) doctorCmd() tea.Cmd {
	workDir := m.workDir
	baseURL := strings.TrimSpace(m.cfg.ControlPlaneURL)
	if baseURL == "" && m.cfg.Client != nil {
		baseURL = strings.TrimSpace(m.cfg.Client.BaseURL)
	}
	sockPath := m.effectiveSockPath()
	stateDir := m.effectiveStateDir()
	explicitToken := strings.TrimSpace(m.cfg.ExplicitToken)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		rep := ctxclient.RunDoctor(ctx, ctxclient.DoctorOptions{
			Dir:           workDir,
			BaseURL:       baseURL,
			ExplicitToken: explicitToken,
			ExecutorKind:  contracts.ExecutorHuman,
			SockPath:      sockPath,
			StateDir:      stateDir,
		})
		var details []string
		if rep.TokenSource != "" {
			details = append(details, "источник токена: "+rep.TokenSource)
		}
		var failCount, warnCount int
		for _, ch := range rep.Checks {
			tag := "OK  "
			switch ch.Status {
			case ctxclient.DoctorStatusWarn:
				tag = "WARN"
				warnCount++
			case ctxclient.DoctorStatusFail:
				tag = "FAIL"
				failCount++
			}
			line := fmt.Sprintf("[%s] %s: %s", tag, ch.Name, ch.Summary)
			if strings.TrimSpace(ch.Hint) != "" {
				line += " (" + ch.Hint + ")"
			}
			details = append(details, line)
		}
		if failCount > 0 {
			return actionDoneMsg{
				notice:  fmt.Sprintf("Диагностика среды: ошибок %d, предупреждений %d.", failCount, warnCount),
				detail:  details,
				isErr:   true,
				refresh: true,
			}
		}
		if warnCount > 0 {
			return actionDoneMsg{
				notice:  fmt.Sprintf("Диагностика среды: OK (предупреждений: %d).", warnCount),
				detail:  details,
				refresh: true,
			}
		}
		return actionDoneMsg{
			notice:  "Диагностика среды: все проверки пройдены.",
			detail:  details,
			refresh: true,
		}
	}
}

func (m *Model) syncCmd() tea.Cmd {
	workDir := m.workDir
	cl := m.cfg.Client
	return func() tea.Msg {
		if cl == nil {
			return actionDoneMsg{notice: "control-plane не настроен.", isErr: true}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if _, err := cl.SyncSources(ctx, ctxclient.SyncSourcesRequest{}); err != nil {
			return actionDoneMsg{notice: fmt.Sprintf("Ошибка sync control-plane: %v", err), isErr: true}
		}
		if _, err := ctxclient.SyncWorktreeContext(ctx, cl, workDir, ""); err != nil {
			return actionDoneMsg{notice: fmt.Sprintf("control-plane поставлен в очередь, но .ctx/ не обновлен: %v", err), refresh: true}
		}
		return actionDoneMsg{notice: "Синхронизация control-plane запущена, локальный .ctx/ обновлен.", refresh: true}
	}
}

func (m *Model) approveItemCmd(item reviewItem) tea.Cmd {
	cl := m.cfg.Client
	return func() tea.Msg {
		if cl == nil {
			return actionDoneMsg{notice: "control-plane не настроен.", isErr: true, goToMenu: true}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if item.IsSpec {
			sp, err := cl.GetSpec(ctx, item.ID)
			if err != nil {
				return actionDoneMsg{notice: err.Error(), isErr: true}
			}
			approved, err := cl.ApproveSpec(ctx, sp.Slug, sp.CurrentSHA256, sp.Revision)
			if err != nil {
				return actionDoneMsg{notice: err.Error(), isErr: true}
			}
			return actionDoneMsg{
				notice:   fmt.Sprintf("Утверждена спецификация %s (rev=%d).", approved.Slug, approved.Revision),
				refresh:  true,
				goToMenu: true,
			}
		}
		approved, err := cl.ApproveProposal(ctx, item.ID, item.SHA)
		if err != nil {
			return actionDoneMsg{notice: err.Error(), isErr: true}
		}
		return actionDoneMsg{
			notice:   fmt.Sprintf("Утверждено предложение %s (%s).", shortID(approved.ID), approved.Title),
			refresh:  true,
			goToMenu: true,
		}
	}
}

func (m *Model) rejectProposalCmd(item reviewItem) tea.Cmd {
	cl := m.cfg.Client
	return func() tea.Msg {
		if cl == nil {
			return actionDoneMsg{notice: "control-plane не настроен.", isErr: true, goToMenu: true}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		rejected, err := cl.RejectProposal(ctx, item.ID, item.SHA, "")
		if err != nil {
			return actionDoneMsg{notice: err.Error(), isErr: true}
		}
		return actionDoneMsg{
			notice:   fmt.Sprintf("Отклонено предложение %s (%s).", shortID(rejected.ID), rejected.Title),
			refresh:  true,
			goToMenu: true,
		}
	}
}

// RenderMarkdown форматирует Markdown через glamour/v2 под светлую или темную тему терминала.
func RenderMarkdown(md string, width int, hasDark bool) string {
	style := "light"
	if hasDark {
		style = "dark"
	}
	r, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle(style),
		glamour.WithWordWrap(max(40, width)),
	)
	if err != nil {
		return md
	}
	out, err := r.Render(md)
	if err != nil {
		return md
	}
	return strings.Trim(out, "\n")
}

func (m *Model) suggestedUnlockReason() string {
	if m.unlockNote != nil && strings.TrimSpace(m.unlockNote.Explanation) != "" {
		return strings.TrimSpace(m.unlockNote.Explanation)
	}
	return harness.BuildDefaultUnlockReason(m.unresolvedMarkers)
}

func (m *Model) activeChangeName() string {
	if m.brief == nil {
		return ""
	}
	if strings.TrimSpace(m.brief.NextStep.ChangeName) != "" {
		return strings.TrimSpace(m.brief.NextStep.ChangeName)
	}
	if len(m.brief.ActiveChanges) == 1 {
		return m.brief.ActiveChanges[0].Name
	}
	return ""
}

func (m *Model) cycleAgent() {
	for i, a := range agentCycle {
		if a == m.agent {
			m.agent = agentCycle[(i+1)%len(agentCycle)]
			return
		}
	}
	m.agent = agentCycle[0]
}

func (m *Model) clampCursor() {
	maxIdx := 0
	switch m.mode {
	case modeMenu:
		maxIdx = len(m.menuActions()) - 1
	case modeWorktrees:
		if m.brief != nil {
			maxIdx = len(m.brief.LinkedWorktrees) - 1
		}
	case modeApproveList:
		maxIdx = len(m.reviewItems) - 1
	case modeDone:
		maxIdx = 2
	}
	if maxIdx < 0 {
		m.cursor = 0
		return
	}
	if m.cursor > maxIdx {
		m.cursor = maxIdx
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func normalizeAgent(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "agy", "codex", "pigo":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "pigo"
	}
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func shortHex(s string) string {
	if len(s) <= 12 {
		if s == "" {
			return "none"
		}
		return s
	}
	return s[:12]
}

func truncateRunes(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	if limit <= 3 {
		return string(r[:limit])
	}
	return string(r[:limit-3]) + "..."
}
