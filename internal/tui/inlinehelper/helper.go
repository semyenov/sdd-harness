package inlinehelper

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
	"github.com/charmbracelet/x/term"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/ctxpaths"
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

type rolloutStage int

const (
	rolloutNeedHub rolloutStage = iota
	rolloutNeedInit
	rolloutNeedDiscovery
	rolloutReady
)

type rolloutState struct {
	HubReady        bool
	RepoInitialized bool
	DiscoveryReady  bool
	Stage           rolloutStage
}

type reviewItem struct {
	IsSpec    bool
	ID        string // proposal ID или spec slug
	ShortID   string
	Kind      string
	Title     string
	SHA       string
	Revision  int64
	Body      string
	ProjectID string
	RepoName  string
	WebURL    string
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
	notice          string
	detail          []string
	isErr           bool
	refresh         bool
	goToMenu        bool
	handledReviewID string
	startRes        *ctxclient.StartFeatureResult
	hits            []store.SearchHit
	hitsQuery       string
}

var agentCycle = []string{"pigo", "codex", "agy"}

// Model реализует полноэкранный TUI-помощник поверх Charm v2 (AltScreen=true).
type Model struct {
	cfg      Config
	workDir  string
	agent    string
	mode     helperMode
	cursor   int
	width    int
	height   int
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
		height:      24,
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

func (m *Model) effectiveStateDir() string {
	if s := strings.TrimSpace(m.cfg.StateDir); s != "" {
		return s
	}
	return ctxpaths.StateDir()
}

func (m *Model) effectiveSockPath() string {
	if s := strings.TrimSpace(m.cfg.SockPath); s != "" {
		return s
	}
	return ctxpaths.DialSocketPath()
}

func (m *Model) effectiveWidth() int {
	if m.width > 0 {
		return m.width
	}
	return 80
}

func (m *Model) effectiveHeight() int {
	if m.height > 0 {
		return m.height
	}
	return 24
}

// RenderMarkdown форматирует Markdown через glamour/v2 под светлую или темную тему терминала,
// убирая сырые маркеры заголовков (## / ###) и перенося длинные строки по width.
func RenderMarkdown(md string, width int, hasDark bool) string {
	cfg := styles.LightStyleConfig
	if hasDark {
		cfg = styles.DarkStyleConfig
	}
	cfg.H1.Prefix = ""
	cfg.H2.Prefix = ""
	cfg.H3.Prefix = ""
	cfg.H4.Prefix = ""
	cfg.H5.Prefix = ""
	cfg.H6.Prefix = ""

	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(cfg),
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

func (m *Model) rolloutState() rolloutState {
	hubReady := m.brief != nil && m.brief.ControlPlane.Reachable
	repoInit := isRepoInitialized(m.workDir)
	discoveryReady := true
	if m.brief != nil && m.brief.DiscoveryState != nil {
		switch m.brief.DiscoveryState.Status {
		case openspec.DiscoveryStatusNeedsDiscovery, openspec.DiscoveryStatusPartial:
			discoveryReady = false
		}
	}
	stage := rolloutReady
	switch {
	case !hubReady:
		stage = rolloutNeedHub
	case !repoInit:
		stage = rolloutNeedInit
	case !discoveryReady:
		stage = rolloutNeedDiscovery
	}
	return rolloutState{
		HubReady:        hubReady,
		RepoInitialized: repoInit,
		DiscoveryReady:  discoveryReady,
		Stage:           stage,
	}
}

func isRepoInitialized(workDir string) bool {
	if strings.TrimSpace(workDir) == "" {
		return false
	}
	candidates := []string{
		filepath.Join(workDir, ".agents", "hooks.json"),
		filepath.Join(workDir, ".codex", "hooks.json"),
		filepath.Join(workDir, ".openspec"),
		filepath.Join(workDir, "openspec"),
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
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

var russianNavKeyMap = map[string]string{
	"й": "q", "Й": "q",
	"о": "j", "О": "j",
	"л": "k", "Л": "k",
	"к": "r", "К": "r",
	"а": "f", "А": "f",
	"ф": "a", "Ф": "a",
	"н": "y", "Н": "y",
	"ч": "x", "Ч": "x",
	"г": "u", "Г": "u",
	"щ": "o", "Щ": "o",
	",": "?",
}

// normalizeNavKey преобразует клавиши русской раскладки в латинские хоткеи для режимов навигации.
func normalizeNavKey(key string) string {
	if mapped, ok := russianNavKeyMap[key]; ok {
		return mapped
	}
	return key
}

func (m *Model) effectiveBaseURL() string {
	if s := strings.TrimSpace(m.cfg.ControlPlaneURL); s != "" {
		return strings.TrimRight(s, "/")
	}
	if m.cfg.Client != nil {
		if s := strings.TrimSpace(m.cfg.Client.BaseURL); s != "" {
			return strings.TrimRight(s, "/")
		}
	}
	if m.brief != nil {
		if s := strings.TrimSpace(m.brief.ControlPlane.URL); s != "" {
			return strings.TrimRight(s, "/")
		}
	}
	return ""
}

// canonicalURL формирует каноническую ссылку ресурса control-plane через internal/contracts.
func (m *Model) canonicalURL(path string) string {
	p := strings.TrimSpace(path)
	if p == "" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if joined, err := contracts.JoinBaseURL(m.effectiveBaseURL(), p); err == nil {
		return joined
	}
	if base := m.effectiveBaseURL(); base != "" {
		return base + p
	}
	return p
}

func (m *Model) canonicalReviewURL(item reviewItem) string {
	if raw := strings.TrimSpace(item.WebURL); raw != "" {
		if clean, err := contracts.ValidateCanonicalRelativePath(raw); err == nil {
			return m.canonicalURL(clean)
		}
	}
	if item.IsSpec {
		repoRef := strings.TrimSpace(item.RepoName)
		if repoRef != "" {
			proj := strings.ToLower(strings.TrimSpace(item.ProjectID))
			if proj == "" {
				if idx := strings.Index(repoRef, "/"); idx > 0 {
					proj = strings.ToLower(strings.TrimSpace(repoRef[:idx]))
				}
			}
			slug := contracts.DeriveRepoSlug(repoRef)
			if canon, err := contracts.URLSpec(proj, slug, item.ID); err == nil {
				return m.canonicalURL(canon)
			}
		}
		if canon, err := contracts.URLGlobalSpec(item.ID); err == nil {
			return m.canonicalURL(canon)
		}
		return m.canonicalURL("/specs/" + item.ID)
	}
	proj := strings.ToLower(strings.TrimSpace(item.ProjectID))
	if proj == "" && strings.Contains(item.RepoName, "/") {
		proj = strings.ToLower(strings.TrimSpace(strings.SplitN(item.RepoName, "/", 2)[0]))
	}
	if canon, err := contracts.URLProjectProposal(proj, item.ID); err == nil {
		return m.canonicalURL(canon)
	}
	return m.canonicalURL("/proposals/" + item.ID)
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
