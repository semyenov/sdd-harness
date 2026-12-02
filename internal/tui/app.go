package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// Tab identifies one of the three focused top-level Operator TUI workspaces.
type Tab int

const (
	TabWork Tab = iota
	TabTeam
	TabSystem
)

const (
	focusLeftRail = 0
	focusMain     = 1
	focusDetail   = 2

	paneMaster = focusLeftRail
	paneDetail = focusDetail
	maxSSEBuf  = 500
)

type clickRegion struct {
	ID     string
	X1, Y1 int
	X2, Y2 int
	Run    func(*App) tea.Cmd
}

// Config configures the Operator TUI application.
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
	StartAgentTurn    func(ctx context.Context, opts ctxclient.AgentTurnOptions) (*ctxclient.AgentTurnStream, error)
}

// --- Bubble Tea v2 Messages ---

type healthLoadedMsg struct {
	health *ctxclient.HealthStatus
	actor  *ctxclient.ActorInfo
	err    error
}

type worktreesLoadedMsg struct {
	worktrees []ctxclient.WorktreeInfo
	err       error
}

type localChangesLoadedMsg struct {
	changes []ctxclient.OpenSpecChangeInfo
	err     error
}

type gitStatusLoadedMsg struct {
	files []ctxclient.GitFileStatus
	err   error
}

type gitDiffLoadedMsg struct {
	path string
	diff string
	err  error
}

type mergeTreeResultMsg struct {
	res *ctxclient.MergeTreeResult
	err error
}

type gitCommitResultMsg struct {
	sha string
	err error
}

type phaseSwitchedMsg struct {
	binding *harness.SessionBinding
	err     error
}

type advanceImplementMsg struct {
	binding    *harness.SessionBinding
	changeName string
	issues     []openspec.Issue
	err        error
}

type contextSyncedMsg struct {
	binding *harness.SessionBinding
	err     error
}

type tasksToggledMsg struct {
	tasks []ctxclient.TaskItem
	err   error
}

type featureStartedMsg struct {
	res *ctxclient.StartFeatureResult
	err error
}

type defaultAgentSavedMsg struct {
	agent string
	err   error
}

type specScaffoldedMsg struct {
	slug string
	dir  string
	err  error
}

type specValidatedMsg struct {
	target string
	issues []openspec.Issue
}

type specArchivedMsg struct {
	change string
	dst    string
	err    error
}

type remoteSpecsLoadedMsg struct {
	specs []store.SpecRecord
	err   error
}

type remoteSpecDetailMsg struct {
	spec *store.SpecRecord
	err  error
}

type specApprovedMsg struct {
	spec *store.SpecRecord
	err  error
}

type proposalsLoadedMsg struct {
	status    contracts.ProposalStatus
	proposals []store.ProposalRecord
	err       error
}

type pendingProposalsCountMsg struct {
	count int
	err   error
}

type proposalCreatedMsg struct {
	proposal *store.ProposalRecord
	err      error
}

type proposalApprovedMsg struct {
	proposal *store.ProposalRecord
	err      error
}

type proposalRejectedMsg struct {
	proposal *store.ProposalRecord
	err      error
}

type checksPlanLoadedMsg struct {
	plan *contracts.ChecksPlan
	err  error
}

type checksFinishedMsg struct {
	results []contracts.CheckResult
	passed  bool
	headSHA string
	branch  string
}

type admissionRecordedMsg struct {
	adm *contracts.Admission
	err error
}

type admissionsLoadedMsg struct {
	admissions []contracts.Admission
	err        error
}

type auditLoadedMsg struct {
	events []contracts.AuditEvent
	err    error
}

type searchLoadedMsg struct {
	hits []store.SearchHit
	err  error
}

type sourcesLoadedMsg struct {
	sources []store.Source
	err     error
}

type sourcesSyncedMsg struct {
	res *ctxclient.SyncSourcesResult
	err error
}

type worktreePreparedMsg struct {
	res *ctxclient.PrepareWorktreeResult
	err error
}

type worktreeRemovedMsg struct {
	path string
	err  error
}

type agentExitedMsg struct {
	agent string
	err   error
}

type workspaceTasksLoadedMsg struct {
	tasks []ctxclient.WorkspaceTaskItem
}

type repoTaskCreatedMsg struct {
	res *ctxclient.CreateRepoTaskResult
	err error
}

type taskItemAddedMsg struct {
	tasks []ctxclient.TaskItem
	err   error
}

type taskTransitionedMsg struct {
	res *ctxclient.TransitionTaskResult
	err error
}

type managedRepoSavedMsg struct {
	repos []ctxclient.ManagedRepo
	added ctxclient.ManagedRepo
	err   error
}

// SSEEventMsg delivers a live control-plane event into the Bubble Tea update loop.
type SSEEventMsg struct {
	Event contracts.Event
}

// SSEStateMsg reports SSE connection state changes.
type SSEStateMsg struct {
	State ctxclient.SSEState
	Err   error
}

// App is the root Bubble Tea v2 model for ctx tui.
type App struct {
	cfg      Config
	client   *ctxclient.Client
	theme    Theme
	md       *MarkdownRenderer
	keys     KeyMap
	width    int
	height   int
	tab      Tab
	focus    int // paneMaster or paneDetail
	spinner  spinner.Model
	progress progress.Model
	detailVP viewport.Model

	// Control-plane connectivity & SSE
	online   bool
	health   *ctxclient.HealthStatus
	actor    *ctxclient.ActorInfo
	sseState ctxclient.SSEState
	sseSeq   int64
	sseCount int
	sseBuf   []contracts.Event
	sseCh    chan tea.Msg
	sseStop  context.CancelFunc

	// Overlays & feedback
	palette       CommandPalette
	switcher      WorktreeSwitcher
	modal         *ActiveModal
	toast         *Toast
	proposalDraft ProposalDraft

	// Active worktree & [1] Tasks
	repoDir             string
	activeWorktree      string
	activeTaskID        string
	managedRepos        []ctxclient.ManagedRepo
	workspaceTasks      []ctxclient.WorkspaceTaskItem
	workspaceTaskCursor int
	worktrees           []ctxclient.WorktreeInfo
	wtCursor            int
	taskView            int // 0=Chat, 1=Spec & Tasks, 2=Files & Checks
	localChanges        []ctxclient.OpenSpecChangeInfo
	specListCursor      int
	fileCheckCursor     int
	gitFiles            []ctxclient.GitFileStatus
	gitCursor           int
	gitDiffText         string
	mergeTreeRes        *ctxclient.MergeTreeResult
	localValidation     string
	chatThreads         map[string]*TaskChatState
	chatVP              viewport.Model
	chatInput           textinput.Model
	regions             []clickRegion

	// [2] Team (Queue / Search / Remote Specs)
	teamSub              int // 0=Queue, 1=Search, 2=Remote Specs
	proposals            []store.ProposalRecord
	pendingProposalCount int
	proposalFilter       int // 0=pending, 1=approved, 2=rejected, 3=all
	proposalCursor       int
	searchInput          textinput.Model
	searchFocused        bool
	searchZone           int // 0=all, 1=confirmed, 2=team
	searchHits           []store.SearchHit
	searchCursor         int
	remoteSpecs          []store.SpecRecord
	remoteSpecCursor     int
	remoteSpecDetail     *store.SpecRecord

	// [3] System (Worktrees / Checks / Admissions / Live Events / Audit / Sources)
	systemSub       int // 0=Worktrees, 1=Checks, 2=Admissions, 3=Live Events, 4=Audit, 5=Sources
	lastChecksRun   []contracts.CheckResult
	lastChecksOK    bool
	lastChecksHead  string
	lastChecksBr    string
	checksRunning   bool
	checksPlan      *contracts.ChecksPlan
	checksCursor    int
	admissions      []contracts.Admission
	admissionCursor int
	eventCursor     int
	auditEvents     []contracts.AuditEvent
	auditFilter     int // 0=all, 1=deny, 2=block, 3=allow
	auditCursor     int
	sources         []store.Source
	sourceCursor    int
}

// NewApp creates a fully initialized Operator TUI model ready for tea.NewProgram or direct testing.
func NewApp(cfg Config) *App {
	repoDir := strings.TrimSpace(cfg.RepoDir)
	if repoDir == "" {
		if wd, err := os.Getwd(); err == nil {
			repoDir = wd
		} else {
			repoDir = "."
		}
	}
	if abs, err := filepath.Abs(repoDir); err == nil {
		repoDir = abs
	}
	if cfg.SockPath == "" {
		cfg.SockPath = "/tmp/sdd-harnessd.sock"
	}
	var loadedUserCfg ctxclient.UserConfig
	if userCfg, err := ctxclient.LoadUserConfig(); err == nil {
		loadedUserCfg = userCfg
		if cfg.DefaultAgent == "" {
			cfg.DefaultAgent = userCfg.DefaultAgent
		}
		if cfg.WorktreeParentDir == "" {
			cfg.WorktreeParentDir = userCfg.WorktreeParentDir
		}
	}
	if len(cfg.ManagedRepos) > 0 {
		loadedUserCfg.ManagedRepos = append(loadedUserCfg.ManagedRepos, cfg.ManagedRepos...)
	}
	managedRepos := ctxclient.ResolveManagedRepos(repoDir, loadedUserCfg)
	if !ctxclient.IsValidAgent(cfg.DefaultAgent) {
		cfg.DefaultAgent = ctxclient.DefaultAgent
	}

	client := cfg.Client
	if client == nil && strings.TrimSpace(cfg.ControlPlaneURL) != "" {
		client = ctxclient.New(cfg.ControlPlaneURL, cfg.Token)
	}

	sp := spinner.New()
	sp.Spinner = spinner.Dot

	pr := progress.New(progress.WithDefaultBlend())
	vp := viewport.New(viewport.WithWidth(60), viewport.WithHeight(16))
	chatVP := viewport.New(viewport.WithWidth(60), viewport.WithHeight(16))

	ci := textinput.New()
	ci.Placeholder = "Message agent (Enter to send, Esc to return to task list)..."
	ci.CharLimit = 2000

	si := textinput.New()
	si.Placeholder = "Search team & confirmed context (ticket ID, terms)..."
	si.CharLimit = 200

	app := &App{
		cfg:            cfg,
		client:         client,
		theme:          NewTheme(true),
		md:             NewMarkdownRenderer(true),
		keys:           DefaultKeyMap(),
		width:          120,
		height:         36,
		tab:            TabWork,
		focus:          focusLeftRail,
		spinner:        sp,
		progress:       pr,
		detailVP:       vp,
		chatVP:         chatVP,
		chatInput:      ci,
		chatThreads:    make(map[string]*TaskChatState),
		sseState:       ctxclient.SSEDisconnected,
		repoDir:        repoDir,
		activeWorktree: repoDir,
		managedRepos:   managedRepos,
		taskView:       taskViewChat,
		searchInput:    si,
	}
	app.palette = NewCommandPalette(app.buildPaletteActions())
	return app
}

// Close stops background SSE streaming and cancels any running embedded agent turns.
func (a *App) Close() {
	a.closeAllAgentTurns()
	if a.sseStop != nil {
		a.sseStop()
		a.sseStop = nil
	}
}

func (a *App) defaultAgent() string {
	if ctxclient.IsValidAgent(a.cfg.DefaultAgent) {
		return a.cfg.DefaultAgent
	}
	return ctxclient.DefaultAgent
}

func (a *App) buildPaletteActions() []PaletteAction {
	return []PaletteAction{
		{
			ID: "new-task", Title: "New Task",
			Description: "Create task in analytics, architecture, or code repo",
			Shortcut:    "n",
			Keywords:    "new task feature start worktree openspec cyrillic ticket",
			Run: func(app *App) tea.Cmd {
				return app.openNewTaskModal()
			},
		},
		{
			ID: "manage-repos", Title: "Manage Portfolio Repositories",
			Description: "Add analytics, architecture, or code repositories",
			Shortcut:    "g",
			Keywords:    "repos portfolio managed analytics architecture code",
			Run: func(app *App) tea.Cmd {
				return app.openManageReposModal()
			},
		},
		{
			ID: "focus-chat", Title: "Focus Embedded Agent Chat",
			Description: "Chat with agent inside TUI without leaving workspace",
			Shortcut:    "i",
			Keywords:    "chat agent agy codex pigo embedded prompt",
			Run: func(app *App) tea.Cmd {
				return app.focusChatComposer()
			},
		},
		{
			ID: "external-agent", Title: "Open External Agent Terminal",
			Description: "Suspend TUI and launch external interactive CLI",
			Shortcut:    "",
			Keywords:    "external agent terminal exec agy codex pigo",
			Run: func(app *App) tea.Cmd {
				return app.cmdLaunchAgent(app.defaultAgent(), app.activeWorktree)
			},
		},
		{
			ID: "transition-stage", Title: "Move Stage / Start Development",
			Description: "Transition analytics/spec task into implementation",
			Shortcut:    "m",
			Keywords:    "move implement transition stage development handoff",
			Run: func(app *App) tea.Cmd {
				return app.triggerPrimaryStageTransition()
			},
		},
		{
			ID: "add-task-item", Title: "Add Task Checklist Item",
			Description: "Append a new - [ ] item to active tasks.md",
			Shortcut:    "+",
			Keywords:    "add task checklist item tasks.md",
			Run: func(app *App) tea.Cmd {
				return app.openAddTaskItemModal()
			},
		},
		{
			ID: "switch-worktree", Title: "Switch Worktree",
			Description: "Open Quick Worktree Switcher overlay",
			Shortcut:    "w",
			Keywords:    "worktree switch branch",
			Run: func(app *App) tea.Cmd {
				app.switcher.Show(app)
				return nil
			},
		},
		{
			ID: "change-default-agent", Title: "Change Default Agent",
			Description: "Set & persist default CLI (agy/codex/pigo)",
			Shortcut:    "",
			Keywords:    "default agent preference config agy codex pigo",
			Run: func(app *App) tea.Cmd {
				return app.openDefaultAgentModal()
			},
		},
		{
			ID: "switch-phase", Title: "Switch Worktree Phase",
			Description: "Change SDD phase (spec / implement / review)",
			Shortcut:    "p",
			Keywords:    "phase sdd spec implement review worktree",
			Run: func(app *App) tea.Cmd {
				return app.openPhaseSwitchModal(app.activeWorktree)
			},
		},
		{
			ID: "sync-drift", Title: "Sync Spec Drift (.context)",
			Description: "Fetch latest spec and refresh .context/",
			Shortcut:    "d",
			Keywords:    "drift sync context brief",
			Run: func(app *App) tea.Cmd {
				return app.cmdSyncWorktreeContext(app.activeWorktree, "")
			},
		},
		{
			ID: "run-checks", Title: "Run Verification Checks",
			Description: "Execute .harness/checks.json steps",
			Shortcut:    "t",
			Keywords:    "checks verify test vet harness",
			Run: func(app *App) tea.Cmd {
				app.tab = TabWork
				app.setTaskView(taskViewFilesChecks)
				return app.cmdRunChecks(-1)
			},
		},
		{
			ID: "git-commit", Title: "Git Commit Changes",
			Description: "Stage and commit via native git",
			Shortcut:    "c",
			Keywords:    "git commit stage",
			Run: func(app *App) tea.Cmd {
				app.tab = TabWork
				app.setTaskView(taskViewFilesChecks)
				return app.openGitCommitModal()
			},
		},
		{
			ID: "merge-tree", Title: "Preview Merge Conflicts",
			Description: "Run read-only git merge-tree --write-tree",
			Shortcut:    "",
			Keywords:    "git merge conflict preview",
			Run: func(app *App) tea.Cmd {
				app.tab = TabWork
				app.setTaskView(taskViewFilesChecks)
				return app.cmdMergeTreeCheck("")
			},
		},
		{
			ID: "validate-spec", Title: "Validate OpenSpec",
			Description: "Validate active OpenSpec changes",
			Shortcut:    "v",
			Keywords:    "openspec validate check",
			Run: func(app *App) tea.Cmd {
				app.tab = TabWork
				app.setTaskView(taskViewSpecTasks)
				target := ""
				if ch := app.activeLocalChange(); ch != nil {
					target = ch.Name
				}
				return app.cmdValidateOpenSpec(target)
			},
		},
		{
			ID: "archive-spec", Title: "Archive OpenSpec Change",
			Description: "Validate and archive active OpenSpec change",
			Shortcut:    "",
			Keywords:    "openspec archive merge",
			Run: func(app *App) tea.Cmd {
				ch := app.activeLocalChange()
				if ch == nil {
					app.setToast(ToastKindError, "No active OpenSpec change to archive")
					return nil
				}
				return app.openArchiveSpecModal(ch.Name)
			},
		},
		{
			ID: "scaffold-spec", Title: "Scaffold OpenSpec Change",
			Description: "Create skeleton in current worktree",
			Shortcut:    "",
			Keywords:    "openspec new spec scaffold",
			Run: func(app *App) tea.Cmd {
				app.tab = TabWork
				app.setTaskView(taskViewSpecTasks)
				return app.openScaffoldSpecModal()
			},
		},
		{
			ID: "create-proposal", Title: "Create Team Proposal",
			Description: "Submit decision, note, or spec_delta",
			Shortcut:    "",
			Keywords:    "proposal create team decision",
			Run: func(app *App) tea.Cmd {
				if !app.canMutate() {
					app.setToast(ToastKindError, "Proposal creation requires online member/admin role")
					return nil
				}
				app.tab = TabTeam
				app.teamSub = teamSubQueue
				return app.openCreateProposalModal()
			},
		},
		{
			ID: "approve-spec", Title: "Approve Selected Spec",
			Description: "Admin SHA-256 spec approval modal",
			Shortcut:    "A",
			Keywords:    "spec approve admin sha256",
			Run: func(app *App) tea.Cmd {
				app.tab = TabTeam
				app.teamSub = teamSubRemoteSpecs
				return app.triggerApproveSelectedSpec()
			},
		},
		{
			ID: "prepare-worktree", Title: "Prepare Worktree (Advanced)",
			Description: "Create linked worktree with custom options",
			Shortcut:    "",
			Keywords:    "worktree prepare advanced branch",
			Run: func(app *App) tea.Cmd {
				app.tab = TabSystem
				app.systemSub = sysSubWorktrees
				return app.openPrepareWorktreeModal()
			},
		},
		{
			ID: "sync-sources", Title: "Sync Sources",
			Description: "Trigger Git/Confluence source sync",
			Shortcut:    "S",
			Keywords:    "sources sync git confluence",
			Run: func(app *App) tea.Cmd {
				if !app.canMutate() {
					app.setToast(ToastKindError, "Source sync requires online member/admin role")
					return nil
				}
				app.tab = TabSystem
				app.systemSub = sysSubSources
				return app.cmdSyncSources("", false)
			},
		},
		{
			ID: "reconnect-cp", Title: "Reconnect Control-Plane",
			Description: "Retry health, auth, and SSE stream",
			Shortcut:    "r",
			Keywords:    "reconnect refresh health online offline",
			Run: func(app *App) tea.Cmd {
				return app.cmdRefreshAll()
			},
		},
	}
}

// Init kicks off terminal background color detection, local inspection, control-plane sync, and SSE.
func (a *App) Init() tea.Cmd {
	cmds := []tea.Cmd{
		tea.RequestBackgroundColor,
		a.spinner.Tick,
		a.cmdLoadWorktrees(),
		a.cmdLoadWorkspaceTasks(),
		a.cmdLoadLocalChanges(),
		a.cmdLoadGitStatus(),
		a.cmdLoadChecksPlan(),
		a.cmdLoadHealth(),
	}
	if a.client != nil && !a.cfg.DisableSSE {
		cmds = append(cmds, a.startSSE())
	}
	return tea.Batch(cmds...)
}

func (a *App) startSSE() tea.Cmd {
	if a.client == nil {
		return nil
	}
	a.Close()
	ctx, cancel := context.WithCancel(context.Background())
	a.sseStop = cancel
	ch := make(chan tea.Msg, 64)
	a.sseCh = ch
	since := a.sseSeq

	go func() {
		a.client.StreamEvents(ctx, ctxclient.SSEOptions{
			Since: since,
			OnState: func(st ctxclient.SSEState, err error) {
				select {
				case ch <- SSEStateMsg{State: st, Err: err}:
				case <-ctx.Done():
				}
			},
			OnEvent: func(ev contracts.Event) {
				select {
				case ch <- SSEEventMsg{Event: ev}:
				case <-ctx.Done():
				}
			},
		})
	}()
	return waitSSECmd(ch)
}

func waitSSECmd(ch <-chan tea.Msg) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

func (a *App) activateWorktree(path string) tea.Cmd {
	a.activeWorktree = canonicalizePath(path)
	a.activeTaskID = ""
	for i, it := range a.workspaceTasks {
		if samePath(it.WorkDir, a.activeWorktree) {
			a.workspaceTaskCursor = i
			a.activeTaskID = it.ID
			break
		}
	}
	a.specListCursor = 0
	a.fileCheckCursor = 0
	a.gitCursor = 0
	a.gitDiffText = ""
	a.mergeTreeRes = nil
	a.lastChecksRun = nil
	a.lastChecksOK = false
	a.setToast(ToastKindInfo, "Active workspace: "+filepath.Base(path))
	a.syncChatViewport(true)
	a.syncDetailContent()
	return tea.Batch(
		a.cmdLoadLocalChanges(),
		a.cmdLoadGitStatus(),
		a.cmdLoadChecksPlan(),
	)
}

func (a *App) activateWorkspaceTaskByIndex(idx int) tea.Cmd {
	if len(a.workspaceTasks) == 0 {
		return nil
	}
	idx = clampIdx(idx, len(a.workspaceTasks))
	a.workspaceTaskCursor = idx
	item := a.workspaceTasks[idx]
	a.activeWorktree = canonicalizePath(item.WorkDir)
	a.activeTaskID = item.ID
	a.specListCursor = 0
	a.fileCheckCursor = 0
	a.gitCursor = 0
	a.gitDiffText = ""
	a.mergeTreeRes = nil
	a.lastChecksRun = nil
	a.lastChecksOK = false
	a.localValidation = ""
	a.setToast(ToastKindInfo, fmt.Sprintf("Task: %s [%s %s]", item.Title, item.RepoRole, item.Stage))
	a.syncChatViewport(true)
	a.syncDetailContent()
	return tea.Batch(
		a.cmdLoadLocalChanges(),
		a.cmdLoadGitStatus(),
		a.cmdLoadChecksPlan(),
	)
}

// Update processes all Bubble Tea v2 messages deterministically.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = max(60, msg.Width)
		a.height = max(18, msg.Height)
		a.resizeDetailViewport()
		a.resizeChatViewport()
		a.syncChatViewport(false)
		a.syncDetailContent()
		return a, nil

	case tea.BackgroundColorMsg:
		isDark := msg.IsDark()
		a.theme = NewTheme(isDark)
		a.md.SetDark(isDark)
		a.syncChatViewport(false)
		a.syncDetailContent()
		return a, nil

	case agentTurnStartedMsg:
		return a, a.handleAgentTurnStarted(msg)

	case agentStreamEventMsg:
		return a, a.handleAgentStreamEvent(msg)

	case workspaceTasksLoadedMsg:
		a.workspaceTasks = msg.tasks
		if len(a.workspaceTasks) > 0 {
			matched := false
			for i, it := range a.workspaceTasks {
				if (a.activeTaskID != "" && it.ID == a.activeTaskID) || (a.activeTaskID == "" && samePath(it.WorkDir, a.activeWorktree)) {
					a.workspaceTaskCursor = i
					a.activeTaskID = it.ID
					matched = true
					break
				}
			}
			if !matched {
				a.workspaceTaskCursor = clampIdx(a.workspaceTaskCursor, len(a.workspaceTasks))
				a.activeTaskID = a.workspaceTasks[a.workspaceTaskCursor].ID
				a.activeWorktree = a.workspaceTasks[a.workspaceTaskCursor].WorkDir
			}
		} else {
			a.workspaceTaskCursor = 0
		}
		a.syncChatViewport(false)
		a.syncDetailContent()
		return a, nil

	case repoTaskCreatedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Create task failed: "+msg.err.Error())
			return a, nil
		}
		a.activeWorktree = canonicalizePath(msg.res.WorkDir)
		a.activeTaskID = canonicalizePath(msg.res.WorkDir) + "::" + msg.res.Slug
		a.tab = TabWork
		a.setTaskView(taskViewChat)
		a.focus = focusMain
		a.setToast(ToastKindSuccess, fmt.Sprintf("Created task %s [%s] in %s", msg.res.TaskKey, msg.res.Repo.Role, msg.res.Repo.Name))
		return a, tea.Batch(
			a.chatInput.Focus(),
			a.cmdLoadWorktrees(),
			a.cmdLoadWorkspaceTasks(),
			a.cmdLoadLocalChanges(),
			a.cmdLoadGitStatus(),
			a.cmdLoadChecksPlan(),
		)

	case taskItemAddedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Add task item failed: "+msg.err.Error())
			return a, nil
		}
		a.setToast(ToastKindSuccess, fmt.Sprintf("Added task item (%d total)", len(msg.tasks)))
		return a, tea.Batch(a.cmdLoadLocalChanges(), a.cmdLoadWorkspaceTasks(), a.cmdLoadGitStatus())

	case taskTransitionedMsg:
		if msg.res != nil && len(msg.res.ValidationIssues) > 0 {
			var lines []string
			for _, is := range msg.res.ValidationIssues {
				lines = append(lines, "- "+is.String())
			}
			a.localValidation = fmt.Sprintf("INVALID (%d issues):\n%s", len(msg.res.ValidationIssues), strings.Join(lines, "\n"))
			a.setTaskView(taskViewSpecTasks)
			a.setToast(ToastKindError, fmt.Sprintf("Cannot transition %s: %d OpenSpec issue(s)", msg.res.ChangeName, len(msg.res.ValidationIssues)))
			a.syncDetailContent()
			return a, a.cmdLoadLocalChanges()
		}
		if msg.err != nil {
			a.setToast(ToastKindError, "Transition failed: "+msg.err.Error())
			return a, nil
		}
		a.activeWorktree = canonicalizePath(msg.res.WorktreeDir)
		a.activeTaskID = canonicalizePath(msg.res.WorktreeDir) + "::" + msg.res.ChangeName
		a.tab = TabWork
		a.setTaskView(taskViewChat)
		a.focus = focusMain
		a.localValidation = ""
		a.setToast(ToastKindSuccess, fmt.Sprintf("Ready in %s (phase=%s, %d context doc(s) materialized)", filepath.Base(msg.res.WorktreeDir), msg.res.Phase, msg.res.MaterializedDocs))
		return a, tea.Batch(
			a.chatInput.Focus(),
			a.cmdLoadWorktrees(),
			a.cmdLoadWorkspaceTasks(),
			a.cmdLoadLocalChanges(),
			a.cmdLoadGitStatus(),
			a.cmdLoadChecksPlan(),
		)

	case managedRepoSavedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Save repository failed: "+msg.err.Error())
			return a, nil
		}
		a.managedRepos = msg.repos
		a.setToast(ToastKindSuccess, fmt.Sprintf("Added managed repo %s [%s]", msg.added.Name, msg.added.Role))
		return a, a.cmdLoadWorkspaceTasks()

	case spinner.TickMsg:
		var cmd tea.Cmd
		a.spinner, cmd = a.spinner.Update(msg)
		return a, cmd

	case healthLoadedMsg:
		if msg.err != nil {
			a.online = false
			a.health = nil
			a.actor = nil
			a.setToast(ToastKindInfo, "Control-plane offline -- local SDD workflow remains available (r to retry)")
			return a, nil
		}
		a.online = true
		a.health = msg.health
		a.actor = msg.actor
		return a, tea.Batch(
			a.cmdLoadRemoteSpecs(),
			a.cmdLoadProposals(),
			a.cmdLoadPendingProposalCount(),
			a.cmdLoadAdmissions(),
			a.cmdLoadAudit(),
			a.cmdLoadSources(),
		)

	case worktreesLoadedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, msg.err.Error())
			return a, nil
		}
		a.worktrees = msg.worktrees
		if len(a.worktrees) > 0 && a.findWorktree(a.activeWorktree) == nil {
			a.activeWorktree = a.worktrees[0].Path
		}
		a.wtCursor = clampIdx(a.wtCursor, len(a.worktrees))
		a.syncDetailContent()
		return a, nil

	case localChangesLoadedMsg:
		if msg.err == nil {
			a.localChanges = msg.changes
			rows := a.buildSpecRows()
			a.specListCursor = clampIdx(a.specListCursor, len(rows))
			a.syncDetailContent()
		}
		return a, nil

	case gitStatusLoadedMsg:
		if msg.err == nil {
			a.gitFiles = msg.files
			a.gitCursor = clampIdx(a.gitCursor, len(a.gitFiles))
			fcRows := a.buildFileCheckRows()
			a.fileCheckCursor = clampIdx(a.fileCheckCursor, len(fcRows))
			if len(a.gitFiles) > 0 {
				return a, a.cmdLoadGitDiff(a.gitFiles[a.gitCursor].Path)
			}
			a.gitDiffText = ""
			a.syncDetailContent()
		}
		return a, nil

	case gitDiffLoadedMsg:
		if msg.err == nil {
			a.gitDiffText = msg.diff
			a.syncDetailContent()
		}
		return a, nil

	case mergeTreeResultMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "merge-tree failed: "+msg.err.Error())
			return a, nil
		}
		a.mergeTreeRes = msg.res
		if msg.res.Clean {
			a.setToast(ToastKindSuccess, fmt.Sprintf("Merge preview vs %s: CLEAN (tree %s)", msg.res.BaseRef, shortID(msg.res.TreeSHA)))
		} else {
			a.setToast(ToastKindError, fmt.Sprintf("Merge preview vs %s: CONFLICTS detected", msg.res.BaseRef))
		}
		a.syncDetailContent()
		return a, nil

	case gitCommitResultMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "git commit failed: "+msg.err.Error())
			return a, nil
		}
		a.setToast(ToastKindSuccess, "Committed "+shortID(msg.sha))
		return a, tea.Batch(a.cmdLoadGitStatus(), a.cmdLoadWorktrees(), a.cmdLoadWorkspaceTasks())

	case phaseSwitchedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Phase switch failed: "+msg.err.Error())
			return a, nil
		}
		a.setToast(ToastKindSuccess, fmt.Sprintf("Worktree phase switched to %s", msg.binding.Phase))
		return a, tea.Batch(a.cmdLoadWorktrees(), a.cmdLoadWorkspaceTasks(), a.cmdLoadGitStatus())

	case advanceImplementMsg:
		if len(msg.issues) > 0 {
			a.setToast(ToastKindError, fmt.Sprintf("Cannot advance %s: %d OpenSpec issue(s)", msg.changeName, len(msg.issues)))
			return a, a.cmdLoadLocalChanges()
		}
		if msg.err != nil {
			a.setToast(ToastKindError, "Advance to implement failed: "+msg.err.Error())
			return a, nil
		}
		a.setToast(ToastKindSuccess, fmt.Sprintf("Validated %s and switched phase to implement", msg.changeName))
		return a, tea.Batch(a.cmdLoadWorktrees(), a.cmdLoadWorkspaceTasks(), a.cmdLoadLocalChanges(), a.cmdLoadGitStatus())

	case contextSyncedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Context sync failed: "+msg.err.Error())
			return a, nil
		}
		a.setToast(ToastKindSuccess, fmt.Sprintf("Context synchronized (spec=%s, drift cleared)", msg.binding.SpecSlug))
		return a, tea.Batch(a.cmdLoadWorktrees(), a.cmdLoadWorkspaceTasks(), a.cmdLoadGitStatus())

	case tasksToggledMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Toggle task failed: "+msg.err.Error())
			return a, nil
		}
		a.setToast(ToastKindSuccess, "Updated tasks.md")
		return a, tea.Batch(a.cmdLoadLocalChanges(), a.cmdLoadWorkspaceTasks(), a.cmdLoadGitStatus())

	case featureStartedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Start feature failed: "+msg.err.Error())
			return a, nil
		}
		a.activeWorktree = canonicalizePath(msg.res.WorktreeDir)
		a.activeTaskID = canonicalizePath(msg.res.WorktreeDir) + "::" + msg.res.Slug
		a.tab = TabWork
		a.setTaskView(taskViewChat)
		a.focus = focusMain
		a.setToast(ToastKindSuccess, fmt.Sprintf("Started %s (%s, phase=spec)", msg.res.Slug, msg.res.Branch))
		return a, tea.Batch(
			a.chatInput.Focus(),
			a.cmdLoadWorktrees(),
			a.cmdLoadWorkspaceTasks(),
			a.cmdLoadLocalChanges(),
			a.cmdLoadGitStatus(),
			a.cmdLoadChecksPlan(),
		)

	case defaultAgentSavedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Save default agent failed: "+msg.err.Error())
			return a, nil
		}
		a.cfg.DefaultAgent = msg.agent
		a.setToast(ToastKindSuccess, "Default agent saved: "+msg.agent)
		return a, nil

	case specScaffoldedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Scaffold failed: "+msg.err.Error())
			return a, nil
		}
		a.setToast(ToastKindSuccess, fmt.Sprintf("Scaffolded OpenSpec change %q", msg.slug))
		return a, tea.Batch(a.cmdLoadLocalChanges(), a.cmdLoadGitStatus())

	case specValidatedMsg:
		if len(msg.issues) == 0 {
			a.localValidation = "OK: openspec validation passed with 0 issues"
			a.setToast(ToastKindSuccess, a.localValidation)
		} else {
			var lines []string
			for _, is := range msg.issues {
				lines = append(lines, "- "+is.String())
			}
			a.localValidation = fmt.Sprintf("INVALID (%d issues):\n%s", len(msg.issues), strings.Join(lines, "\n"))
			a.setToast(ToastKindError, fmt.Sprintf("OpenSpec validation failed (%d issues)", len(msg.issues)))
		}
		a.syncDetailContent()
		return a, a.cmdLoadLocalChanges()

	case specArchivedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Archive failed: "+msg.err.Error())
			return a, nil
		}
		a.setToast(ToastKindSuccess, fmt.Sprintf("Archived %q to %s", msg.change, msg.dst))
		return a, tea.Batch(a.cmdLoadLocalChanges(), a.cmdLoadGitStatus())

	case remoteSpecsLoadedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Load specs failed: "+msg.err.Error())
			return a, nil
		}
		a.remoteSpecs = msg.specs
		a.remoteSpecCursor = clampIdx(a.remoteSpecCursor, len(a.remoteSpecs))
		if len(a.remoteSpecs) > 0 {
			return a, a.cmdLoadRemoteSpecDetail(a.remoteSpecs[a.remoteSpecCursor].Slug)
		}
		a.remoteSpecDetail = nil
		a.syncDetailContent()
		return a, nil

	case remoteSpecDetailMsg:
		if msg.err == nil {
			a.remoteSpecDetail = msg.spec
			a.syncDetailContent()
		}
		return a, nil

	case specApprovedMsg:
		if msg.err != nil {
			if ctxclient.IsStatus(msg.err, 409) {
				a.setToast(ToastKindError, "409 Conflict: spec revision/SHA changed on control-plane -- reloaded latest")
				return a, a.cmdLoadRemoteSpecs()
			}
			a.setToast(ToastKindError, "Approve spec failed: "+msg.err.Error())
			return a, nil
		}
		a.remoteSpecDetail = msg.spec
		a.setToast(ToastKindSuccess, fmt.Sprintf("Approved spec %q rev=%d", msg.spec.Slug, msg.spec.Revision))
		return a, a.cmdLoadRemoteSpecs()

	case proposalsLoadedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Load proposals failed: "+msg.err.Error())
			return a, nil
		}
		a.proposals = msg.proposals
		if msg.status == contracts.ProposalPending {
			a.pendingProposalCount = len(msg.proposals)
		} else if msg.status == "all" {
			cnt := 0
			for _, pr := range msg.proposals {
				if pr.Status == contracts.ProposalPending {
					cnt++
				}
			}
			a.pendingProposalCount = cnt
		}
		a.proposalCursor = clampIdx(a.proposalCursor, len(a.proposals))
		a.syncDetailContent()
		return a, nil

	case pendingProposalsCountMsg:
		if msg.err == nil {
			a.pendingProposalCount = msg.count
		}
		return a, nil

	case proposalCreatedMsg:
		if msg.err != nil {
			if ctxclient.IsStatus(msg.err, 422) {
				a.setToast(ToastKindError, "Secret scan rejected proposal (422) -- draft preserved: "+msg.err.Error())
				return a, nil
			}
			a.setToast(ToastKindError, "Create proposal failed: "+msg.err.Error())
			return a, nil
		}
		a.proposalDraft = ProposalDraft{}
		a.setToast(ToastKindSuccess, fmt.Sprintf("Created pending proposal %q", msg.proposal.Title))
		return a, tea.Batch(a.cmdLoadProposals(), a.cmdLoadPendingProposalCount())

	case proposalApprovedMsg:
		if msg.err != nil {
			if ctxclient.IsStatus(msg.err, 409) {
				a.setToast(ToastKindError, "409 Conflict: proposal changed on control-plane -- reloaded latest")
				return a, tea.Batch(a.cmdLoadProposals(), a.cmdLoadPendingProposalCount())
			}
			a.setToast(ToastKindError, "Approve proposal failed: "+msg.err.Error())
			return a, nil
		}
		a.setToast(ToastKindSuccess, fmt.Sprintf("Approved proposal %q -> published to team context", msg.proposal.Title))
		return a, tea.Batch(a.cmdLoadProposals(), a.cmdLoadPendingProposalCount())

	case proposalRejectedMsg:
		if msg.err != nil {
			if ctxclient.IsStatus(msg.err, 409) {
				a.setToast(ToastKindError, "409 Conflict: proposal changed on control-plane -- reloaded latest")
				return a, tea.Batch(a.cmdLoadProposals(), a.cmdLoadPendingProposalCount())
			}
			a.setToast(ToastKindError, "Reject proposal failed: "+msg.err.Error())
			return a, nil
		}
		a.setToast(ToastKindSuccess, fmt.Sprintf("Rejected proposal %q (excluded from team context)", msg.proposal.Title))
		return a, tea.Batch(a.cmdLoadProposals(), a.cmdLoadPendingProposalCount())

	case checksPlanLoadedMsg:
		if msg.err == nil {
			a.checksPlan = msg.plan
			if a.checksPlan != nil {
				a.checksCursor = clampIdx(a.checksCursor, len(a.checksPlan.Steps))
			}
			a.syncDetailContent()
		}
		return a, nil

	case checksFinishedMsg:
		a.checksRunning = false
		a.lastChecksRun = msg.results
		a.lastChecksOK = msg.passed
		a.lastChecksHead = msg.headSHA
		a.lastChecksBr = msg.branch
		if msg.passed {
			a.setToast(ToastKindSuccess, fmt.Sprintf("Checks PASSED (%d step(s))", len(msg.results)))
		} else {
			a.setToast(ToastKindError, fmt.Sprintf("Checks FAILED (%d step(s) executed)", len(msg.results)))
		}
		a.syncDetailContent()
		return a, nil

	case admissionRecordedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Record admission failed: "+msg.err.Error())
			return a, nil
		}
		a.setToast(ToastKindSuccess, fmt.Sprintf("Admission recorded (%s)", shortID(msg.adm.ID)))
		return a, a.cmdLoadAdmissions()

	case admissionsLoadedMsg:
		if msg.err == nil {
			a.admissions = msg.admissions
			a.admissionCursor = clampIdx(a.admissionCursor, len(a.admissions))
			a.syncDetailContent()
		}
		return a, nil

	case auditLoadedMsg:
		if msg.err == nil {
			a.auditEvents = msg.events
			a.auditCursor = clampIdx(a.auditCursor, len(a.auditEvents))
			a.syncDetailContent()
		}
		return a, nil

	case searchLoadedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Search failed: "+msg.err.Error())
			return a, nil
		}
		a.searchHits = msg.hits
		a.searchCursor = clampIdx(a.searchCursor, len(a.searchHits))
		a.syncDetailContent()
		return a, nil

	case sourcesLoadedMsg:
		if msg.err == nil {
			a.sources = msg.sources
			a.sourceCursor = clampIdx(a.sourceCursor, len(a.sources))
			a.syncDetailContent()
		}
		return a, nil

	case sourcesSyncedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Source sync failed: "+msg.err.Error())
			return a, nil
		}
		if msg.res.Republished > 0 {
			a.setToast(ToastKindSuccess, fmt.Sprintf("Republished %d materials to OpenViking", msg.res.Republished))
		} else {
			a.setToast(ToastKindSuccess, "Source sync queued")
		}
		return a, a.cmdLoadSources()

	case worktreePreparedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Prepare worktree failed: "+msg.err.Error())
			return a, nil
		}
		a.activeWorktree = msg.res.TargetDir
		a.setToast(ToastKindSuccess, fmt.Sprintf("Prepared worktree %s (phase=%s)", filepath.Base(msg.res.TargetDir), msg.res.Binding.Phase))
		return a, tea.Batch(a.cmdLoadWorktrees(), a.cmdLoadLocalChanges(), a.cmdLoadGitStatus(), a.cmdLoadChecksPlan())

	case worktreeRemovedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, "Remove worktree failed: "+msg.err.Error())
			return a, nil
		}
		if samePath(a.activeWorktree, msg.path) && len(a.worktrees) > 0 {
			a.activeWorktree = a.worktrees[0].Path
		}
		a.setToast(ToastKindSuccess, "Removed worktree "+filepath.Base(msg.path))
		return a, a.cmdLoadWorktrees()

	case agentExitedMsg:
		if msg.err != nil {
			a.setToast(ToastKindError, fmt.Sprintf("Agent %s exited with error: %v", msg.agent, msg.err))
		} else {
			a.setToast(ToastKindSuccess, fmt.Sprintf("Agent %s session finished -- refreshed workspace", msg.agent))
		}
		return a, a.cmdRefreshAll()

	case SSEStateMsg:
		a.sseState = msg.State
		var next tea.Cmd
		if a.sseCh != nil {
			next = waitSSECmd(a.sseCh)
		}
		return a, next

	case SSEEventMsg:
		ev := msg.Event
		if ev.Seq > a.sseSeq {
			a.sseSeq = ev.Seq
		}
		dup := false
		for _, existing := range a.sseBuf {
			if existing.Seq == ev.Seq && ev.Seq > 0 {
				dup = true
				break
			}
		}
		if !dup {
			a.sseBuf = append([]contracts.Event{ev}, a.sseBuf...)
			if len(a.sseBuf) > maxSSEBuf {
				a.sseBuf = a.sseBuf[:maxSSEBuf]
			}
			a.sseCount++
		}
		cmds := []tea.Cmd{}
		if a.sseCh != nil {
			cmds = append(cmds, waitSSECmd(a.sseCh))
		}
		switch ev.Kind {
		case contracts.EventSpecUpdated:
			cmds = append(cmds, a.cmdLoadRemoteSpecs(), a.cmdLoadWorktrees())
		case contracts.EventProposalCreated, contracts.EventProposalRejected:
			cmds = append(cmds, a.cmdLoadProposals(), a.cmdLoadPendingProposalCount())
		case contracts.EventContextUpdated:
			cmds = append(cmds, a.cmdLoadProposals(), a.cmdLoadPendingProposalCount(), a.cmdLoadSources())
		case contracts.EventAdmissionRecorded:
			cmds = append(cmds, a.cmdLoadAdmissions())
		}
		a.syncDetailContent()
		return a, tea.Batch(cmds...)
	}

	// Route to open overlays first.
	if a.palette.Open {
		return a, a.palette.Update(msg, a)
	}
	if a.switcher.Open {
		return a, a.switcher.Update(msg, a)
	}
	if a.modal != nil {
		return a, a.updateModal(msg)
	}

	// Mouse click & scroll handling across the workspace.
	switch m := msg.(type) {
	case tea.MouseClickMsg:
		if m.Button == tea.MouseLeft {
			return a, a.handleMouseClick(m.X, m.Y)
		}
		return a, nil
	case tea.MouseWheelMsg:
		return a, a.handleMouseWheel(m)
	}

	// Focused search bar inside [2] Team -> Search captures typing until Enter/Esc.
	if a.tab == TabTeam && a.teamSub == teamSubSearch && a.searchFocused {
		return a.updateSearchInput(msg)
	}

	// Focused embedded Chat composer captures typing cleanly while keeping Ctrl+K, Ctrl+X, Esc, Tab, Enter predictable.
	if a.tab == TabWork && a.taskView == taskViewChat && a.focus == focusMain && a.chatInput.Focused() {
		if km, ok := msg.(tea.KeyPressMsg); ok {
			switch km.String() {
			case "ctrl+c":
				a.Close()
				return a, tea.Quit
			case "ctrl+k":
				a.chatInput.Blur()
				return a, a.palette.Show()
			case "ctrl+x":
				a.cancelActiveChatTurn()
				return a, nil
			case "esc":
				if a.cancelActiveChatTurn() {
					return a, nil
				}
				a.chatInput.Blur()
				a.focus = focusLeftRail
				return a, nil
			case "tab":
				a.chatInput.Blur()
				a.focus = focusDetail
				return a, nil
			case "enter":
				return a, a.submitChatPrompt(a.chatInput.Value())
			}
		}
		var cmd tea.Cmd
		a.chatInput, cmd = a.chatInput.Update(msg)
		return a, cmd
	}

	// Global conflict-free keyboard handling.
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case key.Matches(km, a.keys.Quit):
			a.Close()
			return a, tea.Quit
		case key.Matches(km, a.keys.Palette):
			return a, a.palette.Show()
		case key.Matches(km, a.keys.CancelTurn):
			a.cancelActiveChatTurn()
			return a, nil
		case key.Matches(km, a.keys.Help):
			a.openHelpModal()
			return a, nil
		case key.Matches(km, a.keys.WorktreeSwitch):
			a.switcher.Show(a)
			return a, nil
		case key.Matches(km, a.keys.Repos):
			return a, a.openManageReposModal()
		case key.Matches(km, a.keys.Tab1):
			a.tab = TabWork
			a.focus = focusLeftRail
			a.chatInput.Blur()
			a.syncChatViewport(false)
			a.syncDetailContent()
			return a, nil
		case key.Matches(km, a.keys.Tab2):
			a.tab = TabTeam
			a.focus = paneMaster
			a.chatInput.Blur()
			a.syncDetailContent()
			return a, nil
		case key.Matches(km, a.keys.Tab3):
			a.tab = TabSystem
			a.focus = paneMaster
			a.chatInput.Blur()
			a.syncDetailContent()
			return a, nil
		case key.Matches(km, a.keys.NextPane):
			if a.tab == TabWork {
				switch a.focus {
				case focusLeftRail:
					a.focus = focusMain
					if a.taskView == taskViewChat {
						return a, a.chatInput.Focus()
					}
				case focusMain:
					a.chatInput.Blur()
					a.focus = focusDetail
				default:
					a.chatInput.Blur()
					a.focus = focusLeftRail
				}
				return a, nil
			}
			if a.focus == paneMaster {
				a.focus = paneDetail
			} else {
				a.focus = paneMaster
			}
			return a, nil
		case key.Matches(km, a.keys.Refresh):
			a.setToast(ToastKindInfo, "Refreshing workspace and control-plane...")
			return a, a.cmdRefreshAll()
		case key.Matches(km, a.keys.SyncDrift):
			return a, a.cmdSyncWorktreeContext(a.activeWorktree, "")
		case key.Matches(km, a.keys.NewItem):
			if a.tab == TabTeam {
				if !a.canMutate() {
					a.setToast(ToastKindError, "Creating proposals requires online member or admin role")
					return a, nil
				}
				return a, a.openCreateProposalModal()
			}
			return a, a.openNewTaskModal()
		case key.Matches(km, a.keys.Escape):
			if a.tab == TabWork && a.cancelActiveChatTurn() {
				return a, nil
			}
			a.toast = nil
			a.chatInput.Blur()
			a.focus = focusLeftRail
			return a, nil
		}

		// When detail viewport has focus, scroll cleanly without overloading global keys.
		if a.focus == focusDetail {
			switch km.String() {
			case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
				var cmd tea.Cmd
				if a.tab == TabWork && a.taskView == taskViewChat {
					a.chatVP, cmd = a.chatVP.Update(msg)
				} else {
					a.detailVP, cmd = a.detailVP.Update(msg)
				}
				return a, cmd
			}
		}

		switch a.tab {
		case TabWork:
			return a, a.handleWorkKey(km)
		case TabTeam:
			return a, a.handleTeamKey(km)
		case TabSystem:
			return a, a.handleSystemKey(km)
		}
	}

	return a, nil
}

// View renders the Charm v2 tea.View with mouse click/scroll support (MouseModeCellMotion)
// and Lip Gloss v2 composited floating overlays.
func (a *App) View() tea.View {
	base := a.renderBaseScreen()
	rendered := base
	if a.palette.Open {
		overlay := a.palette.View(a.theme, a.width)
		rendered = CompositeOverlay(base, overlay, a.width, a.height)
	} else if a.switcher.Open {
		overlay := a.switcher.View(a, a.width)
		rendered = CompositeOverlay(base, overlay, a.width, a.height)
	} else if a.modal != nil {
		overlay := a.renderModal()
		rendered = CompositeOverlay(base, overlay, a.width, a.height)
	}
	v := tea.NewView(rendered)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (a *App) resetRegions() {
	a.regions = a.regions[:0]
}

func (a *App) addRegion(id string, x1, y1, x2, y2 int, run func(*App) tea.Cmd) {
	a.regions = append(a.regions, clickRegion{
		ID: id, X1: x1, Y1: y1, X2: x2, Y2: y2, Run: run,
	})
}

func (a *App) handleMouseClick(x, y int) tea.Cmd {
	for i := len(a.regions) - 1; i >= 0; i-- {
		r := a.regions[i]
		if x >= r.X1 && x <= r.X2 && y >= r.Y1 && y <= r.Y2 {
			if r.Run != nil {
				return r.Run(a)
			}
			return nil
		}
	}
	return nil
}

func (a *App) handleMouseWheel(m tea.MouseWheelMsg) tea.Cmd {
	up := m.Button == tea.MouseWheelUp
	if a.tab == TabWork && m.X < a.leftRailWidth() {
		if up && a.workspaceTaskCursor > 0 {
			a.workspaceTaskCursor--
		} else if !up && a.workspaceTaskCursor < len(a.workspaceTasks)-1 {
			a.workspaceTaskCursor++
		}
		return nil
	}
	if a.tab == TabWork && a.taskView == taskViewChat {
		var cmd tea.Cmd
		a.chatVP, cmd = a.chatVP.Update(m)
		return cmd
	}
	var cmd tea.Cmd
	a.detailVP, cmd = a.detailVP.Update(m)
	return cmd
}

func (a *App) renderBaseScreen() string {
	a.resetRegions()
	topBar := a.renderTopBar()
	bodyH := max(6, a.height-3)
	if a.toast != nil {
		bodyH = max(5, bodyH-1)
	}
	body := a.renderActiveTab(2, bodyH)
	parts := []string{topBar, body}
	if a.toast != nil {
		parts = append(parts, a.renderToast())
	}
	parts = append(parts, a.renderFooter())
	return strings.Join(parts, "\n")
}

// renderTopBar renders the single-line unified top bar combining the 3 workspaces + New Task/Repos triggers
// on the left and compact active workspace/stage + quiet status/alerts on the right.
func (a *App) renderTopBar() string {
	teamLabel := "[2] Team"
	if a.pendingProposalCount > 0 {
		teamLabel = fmt.Sprintf("[2] Team (%d)", a.pendingProposalCount)
	}
	tabNames := []string{"[1] Tasks", teamLabel, "[3] System"}
	tabIDs := []string{"top-tab:tasks", "top-tab:team", "top-tab:system"}
	renderedTabs := make([]string, len(tabNames))
	curX := 1 // TopBar left padding = 1
	for i, name := range tabNames {
		if Tab(i) == a.tab {
			renderedTabs[i] = a.theme.TabActive.Render(name)
		} else {
			renderedTabs[i] = a.theme.TabInactive.Render(name)
		}
		w := lipgloss.Width(renderedTabs[i])
		targetTab := Tab(i)
		a.addRegion(tabIDs[i], curX, 0, curX+w-1, 0, func(app *App) tea.Cmd {
			app.tab = targetTab
			app.chatInput.Blur()
			if targetTab == TabWork {
				app.focus = focusLeftRail
				app.syncChatViewport(false)
			} else {
				app.focus = paneMaster
			}
			app.syncDetailContent()
			return nil
		})
		curX += w + 1
	}

	left := strings.Join(renderedTabs, " ")
	if a.width >= 96 {
		newBtn := a.theme.ButtonSubtle.Render("+ New Task")
		nw := lipgloss.Width(newBtn)
		a.addRegion("top-new-task", curX, 0, curX+nw-1, 0, func(app *App) tea.Cmd {
			return app.openNewTaskModal()
		})
		curX += nw + 1

		reposBtn := a.theme.ButtonSubtle.Render("Repos")
		rw := lipgloss.Width(reposBtn)
		a.addRegion("top-repos", curX, 0, curX+rw-1, 0, func(app *App) tea.Cmd {
			return app.openManageReposModal()
		})
		left += " " + newBtn + " " + reposBtn
	}

	wtLabel := filepath.Base(a.activeWorktree)
	phase := "spec"
	drifted := false
	if task := a.activeWorkspaceTask(); task != nil {
		if task.Branch != "" && task.Branch != "HEAD" {
			wtLabel = task.Branch
		} else if task.RepoName != "" {
			wtLabel = task.RepoName
		}
		if task.Phase != "" {
			phase = string(task.Phase)
		}
		drifted = task.Drifted
	} else if wt := a.findWorktree(a.activeWorktree); wt != nil {
		if wt.Branch != "" && wt.Branch != "HEAD" {
			wtLabel = wt.Branch
		}
		if wt.Session != nil && wt.Session.Phase != "" {
			phase = string(wt.Session.Phase)
		}
		drifted = wt.Drifted
	}
	if wt := a.findWorktree(a.activeWorktree); wt != nil && wt.Drifted {
		drifted = true
	}

	var statusParts []string
	if !a.online {
		statusParts = append(statusParts, a.theme.BadgeDanger.Render("offline"))
	} else {
		degraded := false
		if a.health != nil && !a.health.PostgresOK {
			statusParts = append(statusParts, a.theme.BadgeDanger.Render("PG err"))
			degraded = true
		}
		if a.health != nil && !a.health.OpenVikingOK {
			statusParts = append(statusParts, a.theme.BadgeWarn.Render("OV degraded"))
			degraded = true
		}
		if a.sseState == ctxclient.SSEReconnecting || a.sseState == ctxclient.SSEConnecting {
			statusParts = append(statusParts, a.theme.BadgeWarn.Render("SSE "+string(a.sseState)))
			degraded = true
		}
		if !degraded {
			statusParts = append(statusParts, a.theme.BadgeOK.Render("online"))
		}
	}
	if drifted {
		statusParts = append(statusParts, a.theme.BadgeWarn.Render("DRIFT"))
	}

	wtText := fmt.Sprintf("%s [%s]", truncateStr(wtLabel, 18), phase)
	right := a.theme.MutedText.Render(wtText) + " " + a.theme.Divider.Render("|") + " " + strings.Join(statusParts, " ")

	avail := max(20, a.width-2)
	gap := avail - lipgloss.Width(left) - lipgloss.Width(right)
	var line string
	if gap >= 2 {
		line = left + strings.Repeat(" ", gap) + right
	} else {
		line = left + "  " + right
	}
	return a.theme.TopBar.Width(a.width).Render(line)
}

func (a *App) renderActiveTab(bodyY, bodyH int) string {
	switch a.tab {
	case TabWork:
		return a.renderWorkTab(bodyY, bodyH)
	case TabTeam:
		return a.renderTeamTab(bodyH)
	case TabSystem:
		return a.renderSystemTab(bodyH)
	default:
		return ""
	}
}

// renderSplitPanes uses border discipline: negative space, left-rail active indicator,
// and a single subtle structural divider instead of nested rounded boxes.
func (a *App) renderSplitPanes(masterHeader, masterBody, detailHeader string, bodyH int) string {
	h := max(4, bodyH)
	if a.width >= 108 {
		leftW := max(28, (a.width*38)/100)
		rightW := max(30, a.width-leftW-1)
		leftPane := a.paneStyle(a.focus == paneMaster).Width(leftW).Height(h).
			Render(masterHeader + "\n\n" + masterBody)
		dividerLines := make([]string, h)
		for i := range dividerLines {
			dividerLines[i] = "|"
		}
		divider := a.theme.Divider.Render(strings.Join(dividerLines, "\n"))
		rightPane := a.paneStyle(a.focus == paneDetail).Width(rightW).Height(h).
			Render(detailHeader + "\n\n" + a.detailVP.View())
		return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, divider, rightPane)
	}

	// Stacked split with subtle horizontal divider for narrower terminals (<108 cols).
	topH := max(4, (h*44)/100)
	botH := max(4, h-topH-1)
	fullW := max(24, a.width)
	topPane := a.paneStyle(a.focus == paneMaster).Width(fullW).Height(topH).
		Render(masterHeader + "\n\n" + masterBody)
	hDivider := a.theme.Divider.Render(strings.Repeat("-", max(10, fullW)))
	botPane := a.paneStyle(a.focus == paneDetail).Width(fullW).Height(botH).
		Render(detailHeader + "\n\n" + a.detailVP.View())
	return lipgloss.JoinVertical(lipgloss.Left, topPane, hDivider, botPane)
}

func (a *App) paneStyle(active bool) lipgloss.Style {
	if active {
		return a.theme.PaneActive
	}
	return a.theme.PaneInactive
}

func (a *App) detailWidth() int {
	if a.width < 108 {
		return max(24, a.width-4)
	}
	leftW := max(28, (a.width*38)/100)
	return max(24, a.width-leftW-5)
}

func (a *App) resizeDetailViewport() {
	bodyH := max(6, a.height-6)
	h := bodyH - 3
	if a.width < 108 {
		h = max(3, (bodyH*56)/100-3)
	}
	a.detailVP.SetWidth(a.detailWidth())
	a.detailVP.SetHeight(max(3, h))
}

func (a *App) resizeChatViewport() {
	leftW := a.leftRailWidth()
	rightW := max(26, a.width-leftW-3)
	bodyH := max(6, a.height-4)
	vpH := max(3, bodyH-7)
	a.chatVP.SetWidth(rightW)
	a.chatVP.SetHeight(vpH)
}

func (a *App) syncDetailContent() {
	a.resizeDetailViewport()
	var content string
	switch a.tab {
	case TabWork:
		content = a.workDetailContent()
	case TabTeam:
		content = a.teamDetailContent()
	case TabSystem:
		content = a.systemDetailContent()
	}
	a.detailVP.SetContent(content)
}

func (a *App) renderToast() string {
	if a.toast == nil {
		return ""
	}
	text := truncateStr(a.toast.Text, max(20, a.width-8))
	switch a.toast.Kind {
	case ToastKindSuccess:
		return a.theme.ToastSuccess.Width(a.width).Render("OK: " + text)
	case ToastKindError:
		return a.theme.ToastError.Width(a.width).Render("ERR: " + text)
	default:
		return a.theme.ToastInfo.Width(a.width).Render("INFO: " + text)
	}
}

// renderFooter displays a compact, non-truncating set of core shortcuts for the active workspace.
func (a *App) renderFooter() string {
	var line string
	switch a.tab {
	case TabWork:
		line = "i chat | s spec | f files | m stage | n new | Ctrl+K | ? help | q quit"
	case TabTeam:
		line = "[/] view | / search | n new | A approve | X reject | Ctrl+K | ? help | q quit"
	case TabSystem:
		line = "[/] view | t checks | p phase | S sync | Ctrl+K more | ? help | q quit"
	}
	return a.theme.FooterBar.Width(a.width).Render(line)
}

func (a *App) setToast(kind ToastKind, text string) {
	if tok := strings.TrimSpace(a.cfg.Token); tok != "" {
		text = strings.ReplaceAll(text, tok, "[REDACTED]")
	}
	a.toast = &Toast{Kind: kind, Text: text}
}

func (a *App) isAdmin() bool {
	return a.online && a.actor != nil && a.actor.Role == contracts.RoleAdmin
}

func (a *App) canMutate() bool {
	return a.online && a.actor != nil && (a.actor.Role == contracts.RoleAdmin || a.actor.Role == contracts.RoleMember)
}

func samePath(a, b string) bool {
	return canonicalizePath(a) == canonicalizePath(b)
}

func canonicalizePath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

func (a *App) findWorktree(path string) *ctxclient.WorktreeInfo {
	for i := range a.worktrees {
		if samePath(a.worktrees[i].Path, path) {
			return &a.worktrees[i]
		}
	}
	return nil
}

func (a *App) defaultWorktreeParent() string {
	if strings.TrimSpace(a.cfg.WorktreeParentDir) != "" {
		return a.cfg.WorktreeParentDir
	}
	return filepath.Join(a.mainRepoPath(), ".worktrees")
}

func (a *App) mainRepoPath() string {
	for _, wt := range a.worktrees {
		if wt.IsMain {
			return wt.Path
		}
	}
	return a.repoDir
}

func (a *App) effectiveManagedRepos() []ctxclient.ManagedRepo {
	if len(a.managedRepos) > 0 {
		return a.managedRepos
	}
	return ctxclient.ResolveManagedRepos(a.repoDir, ctxclient.UserConfig{})
}

func (a *App) findManagedRepo(path string) ctxclient.ManagedRepo {
	for _, r := range a.effectiveManagedRepos() {
		if samePath(r.Path, path) {
			return r
		}
	}
	return ctxclient.ManagedRepo{
		Name: filepath.Base(path),
		Path: canonicalizePath(path),
		Role: ctxclient.RepoRoleCode,
	}
}

func (a *App) isTaskActive(item ctxclient.WorkspaceTaskItem) bool {
	if a.activeTaskID != "" {
		return item.ID == a.activeTaskID
	}
	return samePath(item.WorkDir, a.activeWorktree)
}

func (a *App) activeWorkspaceTask() *ctxclient.WorkspaceTaskItem {
	for i := range a.workspaceTasks {
		if a.isTaskActive(a.workspaceTasks[i]) {
			return &a.workspaceTasks[i]
		}
	}
	if len(a.workspaceTasks) > 0 {
		idx := clampIdx(a.workspaceTaskCursor, len(a.workspaceTasks))
		return &a.workspaceTasks[idx]
	}
	return nil
}

// activeLocalChange resolves the active OpenSpec change using active task ID, branch,
// or session resolution (activeTask.ChangeName -> SpecSlug -> branch/worktree slug -> most recent).
func (a *App) activeLocalChange() *ctxclient.OpenSpecChangeInfo {
	if task := a.activeWorkspaceTask(); task != nil && task.ChangeName != "" && samePath(task.WorkDir, a.activeWorktree) {
		for i := range a.localChanges {
			if a.localChanges[i].Name == task.ChangeName {
				return &a.localChanges[i]
			}
		}
	}
	var branch string
	var session *harness.SessionBinding
	if wt := a.findWorktree(a.activeWorktree); wt != nil {
		branch = wt.Branch
		session = wt.Session
	}
	return ctxclient.ResolveActiveChange(a.activeWorktree, branch, session, a.localChanges)
}

func (a *App) computeNextStep() ctxclient.NextStep {
	var branch string
	var session *harness.SessionBinding
	drifted := false
	if wt := a.findWorktree(a.activeWorktree); wt != nil {
		branch = wt.Branch
		session = wt.Session
		drifted = wt.Drifted
	}
	return ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		WorktreePath: a.activeWorktree,
		Branch:       branch,
		Session:      session,
		Drifted:      drifted,
		Changes:      a.localChanges,
		GitFiles:     a.gitFiles,
		ChecksPassed: len(a.lastChecksRun) > 0 && a.lastChecksOK,
	})
}

func (a *App) renderSubTabs(names []string, active int) string {
	parts := make([]string, len(names))
	for i, n := range names {
		if i == active {
			parts[i] = a.theme.SubTabActive.Render(n)
		} else {
			parts[i] = a.theme.SubTabInactive.Render(n)
		}
	}
	return strings.Join(parts, "  ")
}

// --- Async Commands ---

func (a *App) cmdRefreshAll() tea.Cmd {
	cmds := []tea.Cmd{
		a.cmdLoadWorktrees(),
		a.cmdLoadWorkspaceTasks(),
		a.cmdLoadLocalChanges(),
		a.cmdLoadGitStatus(),
		a.cmdLoadChecksPlan(),
		a.cmdLoadHealth(),
	}
	if a.client != nil && !a.cfg.DisableSSE && a.sseState == ctxclient.SSEDisconnected {
		cmds = append(cmds, a.startSSE())
	}
	return tea.Batch(cmds...)
}

func (a *App) cmdRefreshActiveTask() tea.Cmd {
	return tea.Batch(
		a.cmdLoadWorktrees(),
		a.cmdLoadWorkspaceTasks(),
		a.cmdLoadLocalChanges(),
		a.cmdLoadGitStatus(),
		a.cmdLoadChecksPlan(),
	)
}

func (a *App) cmdLoadWorkspaceTasks() tea.Cmd {
	repos := append([]ctxclient.ManagedRepo(nil), a.effectiveManagedRepos()...)
	sock := a.cfg.SockPath
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		tasks := ctxclient.DiscoverManagedTasks(ctx, repos, sock)
		return workspaceTasksLoadedMsg{tasks: tasks}
	}
}

func (a *App) cmdCreateRepoTask(opts ctxclient.CreateRepoTaskOptions) tea.Cmd {
	cl := a.client
	if opts.ParentDir == "" {
		opts.ParentDir = a.cfg.WorktreeParentDir
	}
	if opts.Actor == "" {
		opts.Actor = "dev"
		if a.actor != nil && a.actor.ID != "" {
			opts.Actor = a.actor.ID
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := ctxclient.CreateRepoTask(ctx, cl, opts)
		return repoTaskCreatedMsg{res: res, err: err}
	}
}

func (a *App) cmdAddTaskItem(tasksPath, description string) tea.Cmd {
	return func() tea.Msg {
		tasks, err := ctxclient.AddTaskItem(tasksPath, description)
		return taskItemAddedMsg{tasks: tasks, err: err}
	}
}

func (a *App) cmdTransitionToImplement(opts ctxclient.TransitionTaskOptions) tea.Cmd {
	cl := a.client
	if opts.ParentDir == "" {
		opts.ParentDir = a.cfg.WorktreeParentDir
	}
	if opts.Actor == "" {
		opts.Actor = "dev"
		if a.actor != nil && a.actor.ID != "" {
			opts.Actor = a.actor.ID
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		res, err := ctxclient.TransitionTaskToImplement(ctx, cl, opts)
		return taskTransitionedMsg{res: res, err: err}
	}
}

func (a *App) cmdAddManagedRepo(entry ctxclient.ManagedRepo) tea.Cmd {
	repoDir := a.repoDir
	cpURL := a.cfg.ControlPlaneURL
	wtParent := a.cfg.WorktreeParentDir
	defaultAgent := a.defaultAgent()
	return func() tea.Msg {
		norm, err := ctxclient.NormalizeManagedRepo(entry)
		if err != nil {
			return managedRepoSavedMsg{err: err}
		}
		existing, _ := ctxclient.LoadUserConfig()
		if existing.DefaultAgent == "" {
			existing.DefaultAgent = defaultAgent
		}
		if existing.ControlPlaneURL == "" && cpURL != "" {
			existing.ControlPlaneURL = cpURL
		}
		if existing.WorktreeParentDir == "" && wtParent != "" {
			existing.WorktreeParentDir = wtParent
		}
		updated, err := ctxclient.UpsertManagedRepo(existing.ManagedRepos, norm)
		if err != nil {
			return managedRepoSavedMsg{err: err}
		}
		existing.ManagedRepos = updated
		if err := ctxclient.SaveUserConfig(existing); err != nil {
			return managedRepoSavedMsg{err: err}
		}
		resolved := ctxclient.ResolveManagedRepos(repoDir, existing)
		return managedRepoSavedMsg{repos: resolved, added: norm}
	}
}

func (a *App) cmdLoadHealth() tea.Cmd {
	cl := a.client
	if cl == nil {
		return func() tea.Msg {
			return healthLoadedMsg{err: errors.New("no control-plane configured")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		h, err := cl.Health(ctx)
		if err != nil {
			return healthLoadedMsg{err: err}
		}
		var actor *ctxclient.ActorInfo
		if cl.Token != "" {
			me, err := cl.Me(ctx)
			if err != nil {
				return healthLoadedMsg{err: err}
			}
			actor = me
		}
		return healthLoadedMsg{health: h, actor: actor}
	}
}

func (a *App) cmdLoadWorktrees() tea.Cmd {
	repo := a.repoDir
	sock := a.cfg.SockPath
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		list, err := ctxclient.ListWorktrees(ctx, repo, sock)
		return worktreesLoadedMsg{worktrees: list, err: err}
	}
}

func (a *App) cmdLoadLocalChanges() tea.Cmd {
	wt := a.activeWorktree
	return func() tea.Msg {
		changes, err := ctxclient.ListOpenSpecChanges(wt)
		return localChangesLoadedMsg{changes: changes, err: err}
	}
}

func (a *App) cmdLoadGitStatus() tea.Cmd {
	wt := a.activeWorktree
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		files, err := ctxclient.GitStatus(ctx, wt)
		return gitStatusLoadedMsg{files: files, err: err}
	}
}

func (a *App) cmdLoadGitDiff(path string) tea.Cmd {
	wt := a.activeWorktree
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		diff, err := ctxclient.GitDiff(ctx, wt, path)
		return gitDiffLoadedMsg{path: path, diff: diff, err: err}
	}
}

func (a *App) cmdMergeTreeCheck(baseRef string) tea.Cmd {
	wt := a.activeWorktree
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := ctxclient.GitMergeTreeCheck(ctx, wt, baseRef)
		return mergeTreeResultMsg{res: res, err: err}
	}
}

func (a *App) cmdGitCommit(stageAll bool, message string) tea.Cmd {
	wt := a.activeWorktree
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		sha, err := ctxclient.GitCommit(ctx, wt, stageAll, nil, message)
		return gitCommitResultMsg{sha: sha, err: err}
	}
}

func (a *App) cmdSwitchPhase(wtPath, phase string) tea.Cmd {
	return func() tea.Msg {
		b, err := ctxclient.UpdateWorktreePhase(wtPath, contracts.SDDPhase(phase))
		return phaseSwitchedMsg{binding: b, err: err}
	}
}

func (a *App) cmdAdvanceToImplement(wtPath, changeName string) tea.Cmd {
	return func() tea.Msg {
		if strings.TrimSpace(changeName) != "" {
			if issues := openspec.ValidateChange(wtPath, changeName); len(issues) > 0 {
				return advanceImplementMsg{changeName: changeName, issues: issues}
			}
		}
		b, err := ctxclient.UpdateWorktreePhase(wtPath, contracts.PhaseImplement)
		return advanceImplementMsg{binding: b, changeName: changeName, err: err}
	}
}

func (a *App) cmdSyncWorktreeContext(wtPath, specSlug string) tea.Cmd {
	cl := a.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		b, err := ctxclient.SyncWorktreeContext(ctx, cl, wtPath, specSlug)
		return contextSyncedMsg{binding: b, err: err}
	}
}

func (a *App) cmdToggleTask(tasksPath string, idx int) tea.Cmd {
	return func() tea.Msg {
		tasks, err := ctxclient.ToggleTaskFile(tasksPath, idx)
		return tasksToggledMsg{tasks: tasks, err: err}
	}
}

func (a *App) cmdStartFeature(name, why string) tea.Cmd {
	cl := a.client
	repo := a.mainRepoPath()
	parentDir := a.defaultWorktreeParent()
	actor := "dev"
	if a.actor != nil && a.actor.ID != "" {
		actor = a.actor.ID
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := ctxclient.StartFeature(ctx, cl, ctxclient.StartFeatureOptions{
			Repo:      repo,
			Name:      name,
			Why:       why,
			ParentDir: parentDir,
			Actor:     actor,
		})
		return featureStartedMsg{res: res, err: err}
	}
}

func (a *App) cmdSaveDefaultAgent(agent string) tea.Cmd {
	cpURL := a.cfg.ControlPlaneURL
	wtParent := a.cfg.WorktreeParentDir
	return func() tea.Msg {
		existing, _ := ctxclient.LoadUserConfig()
		existing.DefaultAgent = agent
		if existing.ControlPlaneURL == "" && cpURL != "" {
			existing.ControlPlaneURL = cpURL
		}
		if existing.WorktreeParentDir == "" && wtParent != "" {
			existing.WorktreeParentDir = wtParent
		}
		err := ctxclient.SaveUserConfig(existing)
		return defaultAgentSavedMsg{agent: agent, err: err}
	}
}

func (a *App) cmdScaffoldSpec(slug, capability, title, why string) tea.Cmd {
	wt := a.activeWorktree
	return func() tea.Msg {
		dir, err := ctxclient.ScaffoldOpenSpecChange(wt, slug, capability, title, why)
		return specScaffoldedMsg{slug: ctxclient.NormalizeSlug(slug), dir: dir, err: err}
	}
}

func (a *App) cmdValidateOpenSpec(changeName string) tea.Cmd {
	wt := a.activeWorktree
	return func() tea.Msg {
		var issues []openspec.Issue
		if changeName != "" {
			issues = openspec.ValidateChange(wt, changeName)
		} else {
			issues = openspec.ValidateAllActive(wt)
		}
		return specValidatedMsg{target: changeName, issues: issues}
	}
}

func (a *App) cmdArchiveSpec(changeName string) tea.Cmd {
	wt := a.activeWorktree
	return func() tea.Msg {
		dst, err := openspec.ArchiveChange(wt, changeName)
		return specArchivedMsg{change: changeName, dst: dst, err: err}
	}
}

func (a *App) cmdLoadRemoteSpecs() tea.Cmd {
	cl := a.client
	if cl == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		specs, err := cl.ListSpecs(ctx)
		return remoteSpecsLoadedMsg{specs: specs, err: err}
	}
}

func (a *App) cmdLoadRemoteSpecDetail(slug string) tea.Cmd {
	cl := a.client
	if cl == nil || slug == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		sp, err := cl.GetSpec(ctx, slug)
		return remoteSpecDetailMsg{spec: sp, err: err}
	}
}

func (a *App) cmdApproveSpec(slug, expectedSHA string, expectedRev int64) tea.Cmd {
	cl := a.client
	if cl == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		sp, err := cl.ApproveSpec(ctx, slug, expectedSHA, expectedRev)
		return specApprovedMsg{spec: sp, err: err}
	}
}

func (a *App) cmdLoadProposals() tea.Cmd {
	cl := a.client
	if cl == nil {
		return nil
	}
	status := a.currentProposalStatusFilter()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		items, err := cl.ListProposals(ctx, status)
		return proposalsLoadedMsg{status: status, proposals: items, err: err}
	}
}

func (a *App) cmdLoadPendingProposalCount() tea.Cmd {
	cl := a.client
	if cl == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		items, err := cl.ListProposals(ctx, contracts.ProposalPending)
		return pendingProposalsCountMsg{count: len(items), err: err}
	}
}

func (a *App) cmdCreateProposal(kind, title, body string) tea.Cmd {
	cl := a.client
	if cl == nil {
		return nil
	}
	specID := ""
	if wt := a.findWorktree(a.activeWorktree); wt != nil && wt.Session != nil {
		specID = wt.Session.SpecID
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		pr, err := cl.CreateProposal(ctx, ctxclient.CreateProposalRequest{
			SpecID: specID,
			Kind:   contracts.ProposalKind(kind),
			Title:  title,
			Body:   body,
		})
		return proposalCreatedMsg{proposal: pr, err: err}
	}
}

func (a *App) cmdApproveProposal(id, expectedSHA string) tea.Cmd {
	cl := a.client
	if cl == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		pr, err := cl.ApproveProposal(ctx, id, expectedSHA)
		return proposalApprovedMsg{proposal: pr, err: err}
	}
}

func (a *App) cmdRejectProposal(id, expectedSHA, reason string) tea.Cmd {
	cl := a.client
	if cl == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		pr, err := cl.RejectProposal(ctx, id, expectedSHA, reason)
		return proposalRejectedMsg{proposal: pr, err: err}
	}
}

func (a *App) cmdLoadChecksPlan() tea.Cmd {
	wt := a.activeWorktree
	return func() tea.Msg {
		plan, err := harness.LoadChecksPlan(wt)
		return checksPlanLoadedMsg{plan: plan, err: err}
	}
}

func (a *App) cmdRunChecks(stepIdx int) tea.Cmd {
	if a.checksPlan == nil || len(a.checksPlan.Steps) == 0 {
		a.setToast(ToastKindError, "No .harness/checks.json steps found in active worktree")
		return nil
	}
	a.checksRunning = true
	plan := *a.checksPlan
	if stepIdx >= 0 && stepIdx < len(plan.Steps) {
		plan.Steps = []contracts.CheckStep{plan.Steps[stepIdx]}
	}
	wt := a.activeWorktree
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		results, passed := harness.RunChecks(ctx, wt, &plan)
		head, _ := ctxclient.GitHeadSHA(ctx, wt)
		br, _ := ctxclient.GitCurrentBranch(ctx, wt)
		return checksFinishedMsg{results: results, passed: passed, headSHA: head, branch: br}
	}
}

func (a *App) cmdRecordAdmission() tea.Cmd {
	cl := a.client
	if cl == nil || !a.canMutate() {
		a.setToast(ToastKindError, "Recording admission requires online member/admin role")
		return nil
	}
	if len(a.lastChecksRun) == 0 {
		a.setToast(ToastKindError, "Run local checks (t) before recording an admission")
		return nil
	}
	adm := contracts.Admission{
		SessionID:    "tui",
		RepoName:     filepath.Base(a.mainRepoPath()),
		BranchName:   a.lastChecksBr,
		CommitSHA:    a.lastChecksHead,
		ChecksPassed: a.lastChecksOK,
		Checks:       a.lastChecksRun,
	}
	if wt := a.findWorktree(a.activeWorktree); wt != nil && wt.Session != nil {
		if wt.Session.SessionID != "" {
			adm.SessionID = wt.Session.SessionID
		}
		if wt.Session.RepoName != "" {
			adm.RepoName = wt.Session.RepoName
		}
		adm.SpecID = wt.Session.SpecID
		adm.SpecSHA256 = wt.Session.SpecSHA256
	}
	if a.actor != nil {
		adm.ActorID = a.actor.ID
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		saved, err := cl.RecordAdmission(ctx, adm)
		return admissionRecordedMsg{adm: saved, err: err}
	}
}

func (a *App) cmdLoadAdmissions() tea.Cmd {
	cl := a.client
	if cl == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		items, err := cl.ListAdmissions(ctx, "", 50)
		return admissionsLoadedMsg{admissions: items, err: err}
	}
}

func (a *App) cmdLoadAudit() tea.Cmd {
	cl := a.client
	if cl == nil {
		return nil
	}
	decision := a.currentAuditDecisionFilter()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		items, err := cl.ListAuditEvents(ctx, "", decision, 100)
		return auditLoadedMsg{events: items, err: err}
	}
}

func (a *App) cmdSearch(query string) tea.Cmd {
	cl := a.client
	if cl == nil || !a.online {
		a.setToast(ToastKindError, "Context search requires control-plane connection")
		return nil
	}
	zone := a.currentSearchZone()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		hits, err := cl.Search(ctx, query, zone, "", 30)
		return searchLoadedMsg{hits: hits, err: err}
	}
}

func (a *App) cmdLoadSources() tea.Cmd {
	cl := a.client
	if cl == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		srcs, err := cl.ListSources(ctx)
		return sourcesLoadedMsg{sources: srcs, err: err}
	}
}

func (a *App) cmdSyncSources(sourceName string, republish bool) tea.Cmd {
	cl := a.client
	if cl == nil || !a.canMutate() {
		a.setToast(ToastKindError, "Sync requires online member/admin role")
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := cl.SyncSources(ctx, ctxclient.SyncSourcesRequest{
			SourceName:          sourceName,
			RepublishOpenViking: republish,
		})
		return sourcesSyncedMsg{res: res, err: err}
	}
}

func (a *App) cmdPrepareWorktree(branch, baseRef, phase, specSlug, parentDir string) tea.Cmd {
	cl := a.client
	repo := a.mainRepoPath()
	actor := "dev"
	if a.actor != nil && a.actor.ID != "" {
		actor = a.actor.ID
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := ctxclient.PrepareWorktree(ctx, cl, ctxclient.PrepareWorktreeOptions{
			Repo:     repo,
			Branch:   branch,
			BaseRef:  baseRef,
			Dir:      parentDir,
			Phase:    contracts.SDDPhase(phase),
			SpecSlug: specSlug,
			Actor:    actor,
		})
		return worktreePreparedMsg{res: res, err: err}
	}
}

func (a *App) cmdRemoveWorktree(targetPath string, forceDirty bool) tea.Cmd {
	repo := a.mainRepoPath()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := ctxclient.RemoveWorktree(ctx, repo, targetPath, forceDirty)
		return worktreeRemovedMsg{path: targetPath, err: err}
	}
}

func (a *App) cmdLaunchAgent(agent, workDir string) tea.Cmd {
	cmd, err := ctxclient.BuildAgentCommand(ctxclient.AgentLaunchOptions{
		Agent:           agent,
		WorkDir:         workDir,
		SockPath:        a.cfg.SockPath,
		ControlPlaneURL: a.cfg.ControlPlaneURL,
		Token:           a.cfg.Token,
		HarnessDBin:     a.cfg.HarnessDBin,
		HookBin:         a.cfg.HookBin,
		NoAutoStart:     a.cfg.NoAutoDaemon,
	})
	if err != nil {
		a.setToast(ToastKindError, "Launch agent failed: "+err.Error())
		return nil
	}
	execFn := a.cfg.ExecProcess
	if execFn == nil {
		execFn = tea.ExecProcess
	}
	return execFn(cmd, func(runErr error) tea.Msg {
		return agentExitedMsg{agent: agent, err: runErr}
	})
}

// --- Shared Formatting Helpers ---

func clampIdx(idx, n int) int {
	if n <= 0 {
		return 0
	}
	if idx < 0 {
		return 0
	}
	if idx >= n {
		return n - 1
	}
	return idx
}

func shortID(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func truncateStr(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-3]) + "..."
}

func renderWindowedRows(rows []string, cursor, maxVisible int) string {
	if len(rows) == 0 {
		return ""
	}
	if maxVisible < 1 {
		maxVisible = 1
	}
	start := 0
	if cursor >= maxVisible {
		start = cursor - maxVisible + 1
	}
	end := min(len(rows), start+maxVisible)
	return strings.Join(rows[start:end], "\n")
}
