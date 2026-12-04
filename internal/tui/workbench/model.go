package workbench

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// ErrNoTTY возвращается при запуске стенда без интерактивного TTY,
// когда не включен режим headless.
var ErrNoTTY = errors.New("для ctx tui требуется интерактивный терминал (TTY); используйте сценарные подкоманды: `ctx status`, `ctx spec`, `ctx proposal`, `ctx search` или `ctx worktree`")

// IsTerminal сообщает, подключен ли файл f к интерактивному терминалу.
func IsTerminal(f *os.File) bool {
	return f != nil && term.IsTerminal(f.Fd())
}

// Config задает параметры Go Task Workbench.
type Config struct {
	ControlPlaneURL         string
	Token                   string
	RepoDir                 string
	DefaultAgent            string
	WorktreeParentDir       string
	ManagedRepos            []ctxclient.ManagedRepo
	SockPath                string
	HarnessDBin             string
	HookBin                 string
	NoAutoDaemon            bool
	DisableSSE              bool
	RequireContextCallbacks *bool
	Client                  *ctxclient.Client
	ExecProcess             func(*exec.Cmd, tea.ExecCallback) tea.Cmd
	LookPath                func(string) (string, error)
	CallbackVerifier        func(client, binaryPath, workDir string) CallbackVerification
	BuildCommand            func(ctxclient.AgentLaunchOptions) (*exec.Cmd, error)
}

func (c Config) requireContextCallbacks() bool {
	if c.RequireContextCallbacks == nil {
		return true
	}
	return *c.RequireContextCallbacks
}

// ScreenKind определяет тип экрана в стеке навигации.
type ScreenKind string

const (
	ScreenHome     ScreenKind = "home"
	ScreenTask     ScreenKind = "task"
	ScreenChooser  ScreenKind = "chooser"
	ScreenTeam     ScreenKind = "team"
	ScreenSystem   ScreenKind = "system"
	ScreenPalette  ScreenKind = "palette"
	ScreenDocument ScreenKind = "document"
	ScreenForm     ScreenKind = "form"
)

// TaskTab определяет активную вкладку на экране задачи ScreenTask.
type TaskTab string

const (
	TabSpec  TaskTab = "spec"
	TabFiles TaskTab = "files"
)

// TeamTab определяет активный подраздел на экране команды ScreenTeam.
type TeamTab string

const (
	TeamSpecs     TeamTab = "specs"
	TeamProposals TeamTab = "proposals"
	TeamSearch    TeamTab = "search"
	TeamSources   TeamTab = "sources"
)

// SystemTab определяет активный подраздел на экране системы ScreenSystem.
type SystemTab string

const (
	SystemHealth     SystemTab = "health"
	SystemWorktrees  SystemTab = "worktrees"
	SystemAdmissions SystemTab = "admissions"
	SystemEvents     SystemTab = "events"
	SystemAudit      SystemTab = "audit"
)

// RouteFrame хранит один кадр стека навигации, чтобы возврат восстанавливал исходный фокус.
type RouteFrame struct {
	Kind      ScreenKind
	Title     string
	FocusID   string
	Scroll    int
	Notice    string
	TaskID    string
	TaskTab   TaskTab
	TeamTab   TeamTab
	SystemTab SystemTab
	Chooser   *chooserState
	Document  *documentState
	Form      *formState
	Palette   *paletteState
}

type taskEntry struct {
	Item       ctxclient.WorkspaceTaskItem
	Snapshot   TaskSnapshot
	Loaded     bool
	Loading    bool
	LoadGen    uint64
	Archived   bool
	StatusNote string
	Checks     *CheckRun
	LastClient string
}

type chooserState struct {
	Origin    TaskOrigin
	Report    PreflightReport
	Launching bool
	Outcome   string
}

type documentState struct {
	Body    string
	Format  string // "", "markdown", "diff"
	Loading bool
	Actions []control
}

type formOption struct {
	Label string
	Value string
}

type formField struct {
	Label   string
	Input   textinput.Model
	Area    *textarea.Model
	Options []formOption
	Index   int
}

func (f *formField) Value() string {
	switch {
	case len(f.Options) > 0:
		if f.Index >= 0 && f.Index < len(f.Options) {
			return f.Options[f.Index].Value
		}
		return ""
	case f.Area != nil:
		return f.Area.Value()
	default:
		return f.Input.Value()
	}
}

type formState struct {
	Fields  []formField
	Confirm string
	Preview func([]string) string
	Submit  func([]string) tea.Cmd
	Pending bool
}

func (f *formState) Values() []string {
	vals := make([]string, len(f.Fields))
	for i := range f.Fields {
		vals[i] = f.Fields[i].Value()
	}
	return vals
}

type paletteState struct {
	Input  textinput.Model
	Cursor int
}

type remoteBucket struct {
	Gen     uint64
	Loading bool
	Loaded  bool
	Value   any
	Err     error
	Filter  string
	Query   string
}

type openTarget struct {
	WorkDir    string
	ChangeName string
	Tab        TaskTab
	OpenDetail bool
}

// Model -- независимая корневая модель Bubble Tea v2 для Go Task Workbench.
type Model struct {
	cfg    Config
	client *ctxclient.Client
	ctx    context.Context
	cancel context.CancelFunc

	width        int
	height       int
	dark         bool
	nativeSelect bool
	headless     bool

	launchDir string
	repoDir   string
	repos     []ctxclient.ManagedRepo
	tasks     []ctxclient.WorkspaceTaskItem
	entries   map[string]*taskEntry

	// Выбор предпросмотра на главном экране (перемещение фокуса только показывает предпросмотр; Enter открывает ScreenTask).
	previewTaskID string
	homeScroll    int

	stack []RouteFrame

	discoveryGen uint64
	discovering  bool
	discovered   bool

	pending map[string]string // канонический workDir (или логический ключ операции) -> метка активной операции
	notice  string

	// Удаленное состояние (разделы "Команда" и "Система").
	health     *ctxclient.HealthStatus
	actor      *ctxclient.ActorInfo
	healthGen  uint64
	connecting bool
	remote     map[string]*remoteBucket
	events     []contracts.Event
	seenEvents map[int64]bool
	lastEvent  int64
	sseCh      <-chan tea.Msg
	sseState   ctxclient.SSEState
	sseStarted bool

	// Кешированные области клика последнего рендера для активации мышью.
	lastHits []hitBox
}

// New создает независимую модель Go Task Workbench.
func New(cfg Config) *Model {
	dir := cfg.RepoDir
	if strings.TrimSpace(dir) == "" {
		dir, _ = os.Getwd()
	}
	dir = CanonicalPath(dir)

	saved, _ := ctxclient.LoadUserConfig()
	if cfg.DefaultAgent == "" {
		cfg.DefaultAgent = saved.DefaultAgent
	}
	if !ctxclient.IsValidAgent(cfg.DefaultAgent) {
		cfg.DefaultAgent = ctxclient.DefaultAgent
	}
	if cfg.WorktreeParentDir == "" {
		cfg.WorktreeParentDir = saved.WorktreeParentDir
	}
	if cfg.SockPath == "" {
		cfg.SockPath = "/tmp/sdd-harnessd.sock"
	}

	cl := cfg.Client
	if cl == nil && strings.TrimSpace(cfg.ControlPlaneURL) != "" {
		cl = ctxclient.New(cfg.ControlPlaneURL, cfg.Token)
	}

	ctx, cancel := context.WithCancel(context.Background())
	m := &Model{
		cfg:        cfg,
		client:     cl,
		ctx:        ctx,
		cancel:     cancel,
		width:      110,
		height:     30,
		dark:       true,
		launchDir:  dir,
		repoDir:    dir,
		entries:    make(map[string]*taskEntry),
		pending:    make(map[string]string),
		remote:     make(map[string]*remoteBucket),
		seenEvents: make(map[int64]bool),
		stack: []RouteFrame{
			{
				Kind:    ScreenHome,
				Title:   "Главная",
				FocusID: "new-task",
			},
		},
	}
	return m
}

// Run запускает Go Task Workbench с проверкой TTY, если не включен режим headless.
func Run(cfg Config, in, out *os.File, headless bool) error {
	if !headless && (!IsTerminal(in) || !IsTerminal(out)) {
		return ErrNoTTY
	}
	m := New(cfg)
	m.headless = headless
	defer m.Close()

	opts := []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(out)}
	if headless {
		opts = []tea.ProgramOption{tea.WithInput(nil), tea.WithOutput(io.Discard)}
	}
	p := tea.NewProgram(m, opts...)
	_, err := p.Run()
	return err
}

// Close отменяет фоновые контексты, принадлежащие стенду.
func (m *Model) Close() {
	if m.cancel != nil {
		m.cancel()
	}
}

// Init запускает локальное обнаружение задач, проверку состояния и при необходимости поток SSE.
func (m *Model) Init() tea.Cmd {
	if m.headless {
		return tea.Quit
	}
	return tea.Batch(
		tea.RequestBackgroundColor,
		m.discover(nil),
		m.refreshHealth(),
		m.startEvents(),
	)
}

// CurrentScreen возвращает ScreenKind верхнего активного кадра.
func (m *Model) CurrentScreen() ScreenKind {
	return m.top().Kind
}

// ActiveTaskOrigin возвращает неизменяемый TaskOrigin для текущего экрана задачи или предпросмотра.
func (m *Model) ActiveTaskOrigin() (TaskOrigin, bool) {
	if f := m.top(); f.Chooser != nil {
		return f.Chooser.Origin, true
	}
	for i := len(m.stack) - 1; i >= 0; i-- {
		if m.stack[i].Kind == ScreenTask && m.stack[i].TaskID != "" {
			if e := m.entries[m.stack[i].TaskID]; e != nil {
				return OriginFromItem(e.Item), true
			}
		}
	}
	if m.previewTaskID != "" {
		if e := m.entries[m.previewTaskID]; e != nil {
			return OriginFromItem(e.Item), true
		}
	}
	return TaskOrigin{}, false
}

// NativeSelectEnabled сообщает, активен ли режим нативного выделения текста терминала.
func (m *Model) NativeSelectEnabled() bool {
	return m.nativeSelect
}

func (m *Model) top() *RouteFrame {
	return &m.stack[len(m.stack)-1]
}

func (m *Model) push(frame RouteFrame) {
	m.blurCurrentInputs()
	m.stack = append(m.stack, frame)
}

func (m *Model) pop() tea.Cmd {
	if len(m.stack) <= 1 {
		return nil
	}
	f := m.top()
	if f.Form != nil && f.Form.Pending {
		m.inform("Дождитесь завершения текущей операции.")
		return nil
	}
	if f.Chooser != nil && f.Chooser.Launching {
		m.inform("Дождитесь завершения предстартовой проверки локального клиента.")
		return nil
	}
	m.blurCurrentInputs()
	m.stack = m.stack[:len(m.stack)-1]
	return m.focusRestoredFrame()
}

func (m *Model) focusRestoredFrame() tea.Cmd {
	f := m.top()
	if f.Form != nil {
		return m.focusFormField(f.Form, f.FocusID)
	}
	if f.Palette != nil {
		return f.Palette.Input.Focus()
	}
	return nil
}

func (m *Model) blurCurrentInputs() {
	f := m.top()
	if f.Form != nil {
		for i := range f.Form.Fields {
			f.Form.Fields[i].Input.Blur()
			if f.Form.Fields[i].Area != nil {
				f.Form.Fields[i].Area.Blur()
			}
		}
	}
	if f.Palette != nil {
		f.Palette.Input.Blur()
	}
}

func (m *Model) inform(msg string) {
	msg = m.safe(strings.TrimSpace(msg))
	if len(m.stack) > 1 {
		m.top().Notice = msg
	} else {
		m.notice = msg
	}
}

func (m *Model) activeNotice() string {
	if len(m.stack) > 1 && m.top().Notice != "" {
		return m.top().Notice
	}
	return m.notice
}

func (m *Model) safe(text string) string {
	if m.cfg.Token != "" && strings.Contains(text, m.cfg.Token) {
		text = strings.ReplaceAll(text, m.cfg.Token, "[REDACTED]")
	}
	return text
}

func (m *Model) online() bool {
	return m.health != nil
}

func (m *Model) actorID() string {
	if m.actor != nil && strings.TrimSpace(m.actor.ID) != "" {
		return m.actor.ID
	}
	return "dev"
}

func (m *Model) roleAllowed(adminOnly bool) bool {
	if !m.online() || m.actor == nil {
		return false
	}
	if m.actor.Role == contracts.RoleAdmin {
		return true
	}
	return !adminOnly && m.actor.Role == contracts.RoleMember
}

func (m *Model) requireRole(adminOnly bool) bool {
	if m.roleAllowed(adminOnly) {
		return true
	}
	if !m.online() {
		m.inform("Офлайн: для этого действия требуется подключение к control-plane.")
	} else if adminOnly {
		m.inform("Недостаточно прав: для этого действия требуется роль admin.")
	} else {
		m.inform("Недостаточно прав: для этого действия требуется роль member или admin.")
	}
	return false
}

func (m *Model) bucket(key string) *remoteBucket {
	b := m.remote[key]
	if b == nil {
		b = &remoteBucket{}
		if key == string(TeamProposals) {
			b.Filter = string(contracts.ProposalPending)
		}
		m.remote[key] = b
	}
	return b
}

func (m *Model) entryFor(taskID string) *taskEntry {
	if taskID == "" {
		return nil
	}
	return m.entries[taskID]
}

func (m *Model) currentTaskEntry() *taskEntry {
	for i := len(m.stack) - 1; i >= 0; i-- {
		if m.stack[i].Kind == ScreenTask && m.stack[i].TaskID != "" {
			return m.entries[m.stack[i].TaskID]
		}
	}
	return nil
}

func (m *Model) previewEntry() *taskEntry {
	if m.previewTaskID != "" {
		if e := m.entries[m.previewTaskID]; e != nil {
			return e
		}
	}
	if len(m.tasks) > 0 {
		return m.entries[m.tasks[0].ID]
	}
	return nil
}

func (m *Model) wide() bool {
	return m.width >= 96
}

func textField(label, value string) formField {
	in := textinput.New()
	in.Placeholder = label
	in.SetValue(value)
	in.CharLimit = 500
	in.SetWidth(48)
	return formField{Label: label, Input: in}
}

func selectField(label string, opts []formOption, selected string) formField {
	idx := 0
	for i, o := range opts {
		if o.Value == selected {
			idx = i
			break
		}
	}
	return formField{Label: label, Options: opts, Index: idx}
}

func multilineField(label, value string) formField {
	area := textarea.New()
	area.Prompt = ""
	area.ShowLineNumbers = false
	area.Placeholder = label
	area.SetValue(value)
	area.CharLimit = 8000
	area.SetWidth(52)
	area.SetHeight(4)
	return formField{Label: label, Area: &area}
}

func (m *Model) focusFormField(f *formState, focusID string) tea.Cmd {
	for i := range f.Fields {
		f.Fields[i].Input.Blur()
		if f.Fields[i].Area != nil {
			f.Fields[i].Area.Blur()
		}
	}
	var idx int
	if _, err := fmt.Sscanf(focusID, "field:%d", &idx); err == nil && idx >= 0 && idx < len(f.Fields) {
		field := &f.Fields[idx]
		if len(field.Options) == 0 {
			if field.Area != nil {
				return field.Area.Focus()
			}
			return field.Input.Focus()
		}
	}
	return nil
}

func (m *Model) openForm(title string, form *formState) tea.Cmd {
	focusID := "submit"
	if len(form.Fields) > 0 {
		focusID = "field:0"
	}
	m.push(RouteFrame{
		Kind:    ScreenForm,
		Title:   title,
		FocusID: focusID,
		Form:    form,
	})
	return m.focusFormField(form, focusID)
}

func (m *Model) openConfirm(title, preview, confirmLabel string, run func() tea.Cmd) tea.Cmd {
	return m.openForm(title, &formState{
		Confirm: confirmLabel,
		Preview: func([]string) string { return preview },
		Submit:  func([]string) tea.Cmd { return run() },
	})
}

func (m *Model) openDocument(title, body, format string, actions ...control) {
	focus := "back"
	if len(actions) > 0 {
		focus = actions[0].id
	}
	m.push(RouteFrame{
		Kind:    ScreenDocument,
		Title:   title,
		FocusID: focus,
		Document: &documentState{
			Body:    body,
			Format:  format,
			Actions: actions,
		},
	})
}

func (m *Model) openTaskScreen(taskID string, tab TaskTab) tea.Cmd {
	e := m.entries[taskID]
	if e == nil {
		return nil
	}
	m.previewTaskID = taskID
	if tab == "" {
		tab = defaultTabFor(e)
	}
	// Если экран задачи для этой задачи уже открыт, просто переключаем вкладку.
	if m.top().Kind == ScreenTask && m.top().TaskID == taskID {
		m.top().TaskTab = tab
		m.top().FocusID = "tab:" + string(tab)
		return nil
	}
	m.push(RouteFrame{
		Kind:    ScreenTask,
		Title:   taskHeading(e.Item),
		TaskID:  taskID,
		TaskTab: tab,
		FocusID: "next-action",
	})
	return m.reloadOrigin(OriginFromItem(e.Item))
}

func defaultTabFor(e *taskEntry) TaskTab {
	if e.Item.Phase == contracts.PhaseReview || (e.Checks != nil && !e.Checks.Passed) {
		return TabFiles
	}
	return TabSpec
}

func (m *Model) openChooser(origin TaskOrigin) tea.Cmd {
	report := PreflightLocalClients(origin, m.preflightOptions())
	focus := "back"
	for _, c := range report.Clients {
		if c.Eligible {
			focus = "client:" + c.Client
			break
		}
	}
	if focus == "back" && (!report.SessionOK || !report.ContextFresh) {
		focus = "repair-sync"
	} else if focus == "back" && len(report.Clients) > 0 {
		focus = "client:" + report.Clients[0].Client
	}
	m.push(RouteFrame{
		Kind:    ScreenChooser,
		Title:   "Запуск локального клиента",
		FocusID: focus,
		Chooser: &chooserState{
			Origin: origin,
			Report: report,
		},
	})
	return nil
}

func (m *Model) openTeam(tab TeamTab) tea.Cmd {
	if tab == "" {
		tab = TeamSpecs
	}
	if m.top().Kind == ScreenTeam {
		m.top().TeamTab = tab
		m.top().FocusID = "team-tab:" + string(tab)
		return m.refreshTeamTab(tab)
	}
	m.push(RouteFrame{
		Kind:    ScreenTeam,
		Title:   "Команда",
		TeamTab: tab,
		FocusID: "team-tab:" + string(tab),
	})
	return m.refreshTeamTab(tab)
}

func (m *Model) openSystem(tab SystemTab) tea.Cmd {
	if tab == "" {
		tab = SystemHealth
	}
	if m.top().Kind == ScreenSystem {
		m.top().SystemTab = tab
		m.top().FocusID = "sys-tab:" + string(tab)
		return m.refreshSystemTab(tab)
	}
	m.push(RouteFrame{
		Kind:      ScreenSystem,
		Title:     "Система",
		SystemTab: tab,
		FocusID:   "sys-tab:" + string(tab),
	})
	return m.refreshSystemTab(tab)
}

func (m *Model) openPalette() tea.Cmd {
	if m.top().Kind == ScreenPalette {
		return m.pop()
	}
	if m.top().Form != nil && m.top().Form.Pending {
		return nil
	}
	in := textinput.New()
	in.Placeholder = "Поиск команд"
	in.CharLimit = 200
	in.SetWidth(max(12, m.width-8))
	p := &paletteState{Input: in}
	m.push(RouteFrame{
		Kind:    ScreenPalette,
		Title:   "Команды",
		FocusID: "cmd:0",
		Palette: p,
	})
	return p.Input.Focus()
}

func (m *Model) preflightOptions() PreflightOptions {
	return PreflightOptions{
		DefaultAgent:            m.cfg.DefaultAgent,
		RequireContextCallbacks: m.cfg.requireContextCallbacks(),
		LookPath:                m.cfg.LookPath,
		CallbackVerifier:        m.cfg.CallbackVerifier,
		BuildCommand:            m.cfg.BuildCommand,
	}
}

func taskHeading(item ctxclient.WorkspaceTaskItem) string {
	switch {
	case strings.TrimSpace(item.Title) != "":
		return strings.TrimSpace(item.Title)
	case strings.TrimSpace(item.ChangeName) != "":
		return strings.TrimSpace(item.ChangeName)
	case strings.TrimSpace(item.Branch) != "":
		return strings.TrimSpace(item.Branch)
	default:
		return item.RepoName
	}
}

// SpecsCache возвращает текущие загруженные удаленные спецификации для проверки в тестах.
func (m *Model) SpecsCache() []store.SpecRecord {
	if b := m.remote[string(TeamSpecs)]; b != nil {
		if list, ok := b.Value.([]store.SpecRecord); ok {
			return list
		}
	}
	return nil
}
