package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

// Config configures the interactive operator workspace.
type Config struct {
	ControlPlaneURL   string
	Token             string
	RepoDir           string
	DefaultAgent      string
	WorktreeParentDir string
	ManagedRepos      []ctxclient.ManagedRepo
	SockPath          string
	HarnessDBin       string
	HookBin           string
	AgentBin          string
	NoAutoDaemon      bool
	DisableSSE        bool
	Client            *ctxclient.Client
	ExecProcess       func(*exec.Cmd, tea.ExecCallback) tea.Cmd
	StartAgentTurn    func(context.Context, ctxclient.AgentTurnOptions) (*ctxclient.AgentTurnStream, error)
}

type taskView int

const (
	specView taskView = iota
	chatView
	filesView
)

type App struct {
	cfg    Config
	client *ctxclient.Client
	ctx    context.Context
	stop   context.CancelFunc
	md     *MarkdownRenderer
	dark   bool
	width  int
	height int

	launchDir string
	repoDir   string
	repos     []ctxclient.ManagedRepo
	tasks     []ctxclient.WorkspaceTaskItem
	states    map[string]*taskState
	active    string
	cursor    string
	listOnly  bool
	listTop   int
	rootFocus string

	discovery   uint64
	discovering bool
	discovered  bool
	pages       []*page
	pending     map[string]bool
	notice      string

	remote     map[section]*remoteState
	health     *ctxclient.HealthStatus
	actor      *ctxclient.ActorInfo
	healthGen  uint64
	connecting bool
	sse        <-chan tea.Msg
	sseState   ctxclient.SSEState
	lastEvent  int64
}

// NewApp creates an interactive workspace model. Repository and remote reads
// start in Init so the shell is available while it loads.
func NewApp(cfg Config) *App {
	dir := cfg.RepoDir
	if strings.TrimSpace(dir) == "" {
		dir, _ = os.Getwd()
	}
	dir = canonicalPath(dir)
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
	if cl == nil && cfg.ControlPlaneURL != "" {
		cl = ctxclient.New(cfg.ControlPlaneURL, cfg.Token)
	}
	ctx, stop := context.WithCancel(context.Background())
	return &App{
		cfg: cfg, client: cl, ctx: ctx, stop: stop,
		width: 100, height: 28, dark: true, md: NewMarkdownRenderer(true),
		launchDir: dir, repoDir: dir, listOnly: true, rootFocus: "new-task",
		states: make(map[string]*taskState), pending: make(map[string]bool),
		remote: make(map[section]*remoteState),
	}
}

func (a *App) Close() { a.stop() }

func (a *App) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, a.discover(nil), a.refreshHealth(), a.startEvents())
}

func (a *App) currentPage() *page {
	if len(a.pages) == 0 {
		return nil
	}
	return a.pages[len(a.pages)-1]
}

func (a *App) push(p *page) {
	a.blur()
	a.pages = append(a.pages, p)
	p.notice = ""
}

func (a *App) back() tea.Cmd {
	if p := a.currentPage(); p != nil {
		if p.form != nil && p.form.pending {
			return nil
		}
		a.blur()
		a.pages = a.pages[:len(a.pages)-1]
		return a.focus(a.focusID())
	}
	if !a.listOnly {
		a.listOnly = true
		return a.focusTaskList()
	}
	return nil
}

func (a *App) focusID() string {
	if p := a.currentPage(); p != nil {
		return p.focus
	}
	return a.rootFocus
}

func (a *App) setFocus(id string) {
	if p := a.currentPage(); p != nil {
		p.focus = id
	} else {
		a.rootFocus = id
	}
}

func (a *App) activeTask() *taskState { return a.states[a.active] }

func (a *App) inform(message string) {
	message = a.safe(message)
	if p := a.currentPage(); p != nil {
		p.notice = message
	} else if task := a.activeTask(); task != nil && !a.listOnly {
		task.message = message
	} else {
		a.notice = message
	}
}

func (a *App) safe(value string) string {
	for _, secret := range []string{a.cfg.Token, token(a.client), os.Getenv("CONTROL_PLANE_TOKEN"), os.Getenv("OPENVIKING_API_KEY")} {
		if secret != "" {
			value = strings.ReplaceAll(value, secret, "[REDACTED]")
		}
	}
	return value
}

func token(client *ctxclient.Client) string {
	if client != nil {
		return client.Token
	}
	return ""
}

func (a *App) actorID() string {
	if a.actor != nil {
		return a.actor.ID
	}
	return "dev"
}

func canonicalPath(path string) string {
	path, _ = filepath.Abs(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

type operationResult struct {
	key   string
	title string
	form  *form
	page  *page
	task  *taskState
	apply func(*App) tea.Cmd
	err   error
}

type operation func(context.Context) (func(*App) tea.Cmd, error)

// operate captures the target and its form before starting I/O. Only Update
// applies results to in-memory state.
func (a *App) operate(key, title string, timeout time.Duration, run operation) tea.Cmd {
	if a.pending[key] {
		a.inform("An operation is already running for this target.")
		return nil
	}
	if a.runningAgent(key) {
		a.inform("Wait for the agent turn in this worktree to finish.")
		return nil
	}
	a.pending[key] = true
	p := a.currentPage()
	task := a.activeTask()
	var submitted *form
	if p != nil && p.form != nil {
		submitted = p.form
		submitted.pending = true
	}
	a.inform(title + "...")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(a.ctx, timeout)
		defer cancel()
		apply, err := run(ctx)
		return operationResult{key: key, title: title, form: submitted, page: p, task: task, apply: apply, err: err}
	}
}

func (a *App) operationFinished(msg operationResult) tea.Cmd {
	delete(a.pending, msg.key)
	if msg.form != nil {
		msg.form.pending = false
	}
	ownsFocus := a.currentPage() == msg.page
	if msg.err == nil && ownsFocus && msg.form != nil {
		a.back()
	}
	message := msg.title + " complete."
	destination := msg.page
	if msg.err != nil {
		message = msg.title + ": " + a.safe(msg.err.Error())
	} else if ownsFocus {
		destination = a.currentPage()
	}
	if destination == nil && msg.task != nil {
		msg.task.message = message
	} else {
		a.setOperationNotice(destination, message)
	}
	if msg.apply != nil {
		return msg.apply(a)
	}
	return nil
}

func (a *App) setOperationNotice(p *page, message string) {
	if p != nil {
		p.notice = message
	} else {
		a.notice = message
	}
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = max(1, m.Width), max(1, m.Height)
		a.resizeComposer()
		a.ensureFocusVisible()
	case tea.BackgroundColorMsg:
		a.dark = m.IsDark()
		a.md.SetDark(a.dark)
	case tea.KeyPressMsg:
		return a, a.key(m)
	case tea.MouseClickMsg:
		if m.Button == tea.MouseLeft {
			return a, a.click(m.X, m.Y)
		}
	case tea.MouseWheelMsg:
		a.wheel(m.X, m.Button == tea.MouseWheelUp)
	case tea.PasteMsg:
		return a, a.edit(m)
	case discoveredTasks:
		return a, a.receiveTasks(m)
	case loadedTask:
		return a, a.receiveTask(m)
	case operationResult:
		return a, a.operationFinished(m)
	case openedDocument:
		a.receiveDocument(m)
	case healthResult:
		return a, a.receiveHealth(m)
	case remoteResult:
		a.receiveRemote(m)
	case eventUpdate:
		return a, a.receiveEvent(m)
	case startedTurn:
		return a, a.receiveStartedTurn(m)
	case nextTurnEvent:
		return a, a.receiveTurnEvent(m)
	case externalAgentReady:
		return a, a.receiveExternalAgent(m)
	default:
		return a, a.edit(m)
	}
	return a, nil
}

func (a *App) key(m tea.KeyPressMsg) tea.Cmd {
	switch m.String() {
	case "ctrl+c":
		return tea.Quit
	case "esc":
		if a.editing() {
			if p := a.currentPage(); p != nil && p.palette != nil {
				return a.back()
			}
			if a.currentPage() == nil {
				return a.focus("view:chat")
			}
		}
		return a.back()
	case "ctrl+k":
		if p := a.currentPage(); p != nil && p.form != nil && p.form.pending {
			return nil
		}
		return a.openPalette()
	case "tab", "shift+tab":
		return a.moveFocus(m.String() == "shift+tab")
	}
	if a.editing() {
		return a.edit(m)
	}
	switch m.String() {
	case "enter":
		if c, ok := a.scene().control(a.focusID()); ok && c.run != nil {
			return c.run()
		}
	case "up", "down", "left", "right":
		return a.moveWithin(m.String())
	case "pgup", "pgdown", "home", "end":
		a.scrollKey(m.String())
	case "q":
		if len(a.pages) == 0 {
			return tea.Quit
		}
	}
	return nil
}

func (a *App) viewTask(view taskView, focus string) tea.Cmd {
	if task := a.activeTask(); task != nil {
		task.view = view
		a.listOnly = false
		if focus == "composer" && task.chat.turn != nil {
			focus = "stop-turn"
		}
		a.resizeComposer()
		return a.focus(focus)
	}
	return nil
}

func (a *App) requireTask() (*taskState, bool) {
	task := a.activeTask()
	if task != nil {
		return task, true
	}
	a.inform("Select a task first.")
	return nil, false
}

func taskHeading(item ctxclient.WorkspaceTaskItem) string {
	if item.TaskKey == "" {
		return item.Title
	}
	return fmt.Sprintf("%s - %s", item.TaskKey, item.Title)
}
