package workbench

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type discoveredMsg struct {
	gen        uint64
	repoDir    string
	launchTree string
	repos      []ctxclient.ManagedRepo
	items      []ctxclient.WorkspaceTaskItem
	target     *openTarget
}

type originSnapshotMsg struct {
	origin TaskOrigin
	gen    uint64
	snap   TaskSnapshot
}

type checksResultMsg struct {
	origin      TaskOrigin
	gen         uint64
	fingerprint string
	full        bool
	results     []contracts.CheckResult
	passed      bool
	err         error
}

type opResultMsg struct {
	key     string
	origin  *TaskOrigin
	title   string
	err     error
	unknown bool
	apply   func(*Model) tea.Cmd
}

type clientPreparedMsg struct {
	origin TaskOrigin
	client string
	cmd    *exec.Cmd
	err    error
}

type clientExitedMsg struct {
	origin TaskOrigin
	client string
	err    error
}

type healthMsg struct {
	gen    uint64
	health *ctxclient.HealthStatus
	actor  *ctxclient.ActorInfo
}

type remoteTabMsg struct {
	bucketKey string
	gen       uint64
	value     any
	err       error
}

type sseEventMsg struct {
	event contracts.Event
}

type sseStateMsg struct {
	state ctxclient.SSEState
}

func (m *Model) discover(target *openTarget) tea.Cmd {
	m.discoveryGen++
	gen := m.discoveryGen
	launch := m.launchDir
	sock := m.cfg.SockPath
	configured := append([]ctxclient.ManagedRepo(nil), m.cfg.ManagedRepos...)
	m.discovering = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 12*time.Second)
		defer cancel()
		repo, launchTree := launch, ""
		if trees, err := ctxclient.ListWorktrees(ctx, launch, sock); err == nil {
			for _, tree := range trees {
				p := CanonicalPath(tree.Path)
				if tree.IsMain {
					repo = p
				}
				if len(p) > len(launchTree) && InsidePath(p, launch) {
					launchTree = p
				}
			}
		}
		saved, _ := ctxclient.LoadUserConfig()
		saved.ManagedRepos = append(saved.ManagedRepos, configured...)
		repos := ctxclient.ResolveManagedRepos(repo, saved)
		items := ctxclient.DiscoverManagedTasks(ctx, repos, sock)
		for i := range items {
			items[i].WorkDir = CanonicalPath(items[i].WorkDir)
			items[i].RepoPath = CanonicalPath(items[i].RepoPath)
		}
		return discoveredMsg{
			gen:        gen,
			repoDir:    repo,
			launchTree: launchTree,
			repos:      repos,
			items:      items,
			target:     target,
		}
	}
}

func (m *Model) handleDiscovered(msg discoveredMsg) tea.Cmd {
	if msg.gen != m.discoveryGen {
		return nil
	}
	initial := !m.discovered
	m.discovered = true
	m.discovering = false
	m.repoDir = msg.repoDir
	m.repos = msg.repos
	m.tasks = msg.items

	for _, item := range m.tasks {
		if e := m.entries[item.ID]; e != nil {
			e.Item = item
		} else {
			m.entries[item.ID] = &taskEntry{Item: item}
		}
	}

	if msg.target != nil {
		for _, item := range m.tasks {
			if item.WorkDir == msg.target.WorkDir && (msg.target.ChangeName == "" || item.ChangeName == msg.target.ChangeName) {
				m.previewTaskID = item.ID
				if msg.target.OpenDetail {
					return m.openTaskScreen(item.ID, msg.target.Tab)
				}
				return m.reloadOrigin(OriginFromItem(item))
			}
		}
	}

	var previewExists bool
	for _, item := range m.tasks {
		if item.ID == m.previewTaskID {
			previewExists = true
			break
		}
	}
	if !previewExists && len(m.tasks) > 0 {
		chosen := m.tasks[0]
		if initial && msg.launchTree != "" && msg.launchTree != msg.repoDir {
			for _, item := range m.tasks {
				if item.WorkDir == msg.launchTree {
					chosen = item
					break
				}
			}
		}
		m.previewTaskID = chosen.ID
		if m.top().Kind == ScreenHome {
			m.top().FocusID = "task:" + chosen.ID
		}
	}

	var cmds []tea.Cmd
	if e := m.previewEntry(); e != nil && !e.Loaded && !e.Loading {
		cmds = append(cmds, m.reloadOrigin(OriginFromItem(e.Item)))
	}
	if active := m.currentTaskEntry(); active != nil {
		cmds = append(cmds, m.reloadOrigin(OriginFromItem(active.Item)))
	}
	return tea.Batch(cmds...)
}

func (m *Model) reloadOrigin(origin TaskOrigin) tea.Cmd {
	e := m.entries[origin.TaskID]
	if e == nil {
		return nil
	}
	e.LoadGen++
	gen := e.LoadGen
	e.Loading = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		snap := loadOriginSnapshot(ctx, origin)
		return originSnapshotMsg{origin: origin, gen: gen, snap: snap}
	}
}

func loadOriginSnapshot(ctx context.Context, origin TaskOrigin) TaskSnapshot {
	snap := TaskSnapshot{}
	if origin.WorkDir == "" {
		snap.Err = errors.New("missing worktree directory")
		return snap
	}
	if sess, err := ctxclient.LoadSessionBinding(origin.WorkDir); err == nil {
		snap.Session = sess
	}
	_, snap.Drifted = worktreeBriefDrifted(origin.WorkDir, snap.Session)

	if branch, err := ctxclient.GitCurrentBranch(ctx, origin.WorkDir); err == nil {
		snap.Branch = branch
	}
	if head, err := ctxclient.GitHeadSHA(ctx, origin.WorkDir); err == nil {
		snap.Head = head
	}
	if files, err := ctxclient.GitStatus(ctx, origin.WorkDir); err == nil {
		snap.Files = files
	} else {
		snap.Err = err
	}
	snap.Fingerprint = computeFingerprint(snap.Head, snap.Files)

	if changes, err := ctxclient.ListOpenSpecChanges(origin.WorkDir); err == nil {
		if origin.ChangeName != "" {
			for i := range changes {
				if changes[i].Name == origin.ChangeName {
					c := changes[i]
					snap.Change = &c
					break
				}
			}
		} else if len(changes) == 1 {
			c := changes[0]
			snap.Change = &c
		}
	}
	if plan, err := harness.LoadChecksPlan(origin.WorkDir); err == nil {
		snap.Plan = plan
	}
	return snap
}

func (m *Model) handleOriginSnapshot(msg originSnapshotMsg) tea.Cmd {
	e := m.entries[msg.origin.TaskID]
	if e == nil || e.LoadGen != msg.gen {
		return nil
	}
	e.Loading = false
	e.Loaded = true
	e.Snapshot = msg.snap
	if msg.snap.Branch != "" {
		e.Item.Branch = msg.snap.Branch
	}
	e.Item.DirtyCount = len(msg.snap.Files)
	e.Item.Drifted = msg.snap.Drifted
	e.Item.Session = msg.snap.Session
	if msg.snap.Session != nil && msg.snap.Session.Phase != "" {
		e.Item.Phase = msg.snap.Session.Phase
	}
	if msg.snap.Change != nil {
		e.Item.ChangeName = msg.snap.Change.Name
		e.Item.ChangeDir = msg.snap.Change.Dir
		e.Item.DoneTasks = msg.snap.Change.DoneTasks
		e.Item.TotalTasks = msg.snap.Change.TotalTasks
		e.Item.SpecIssues = len(msg.snap.Change.Issues)
	}
	// If chooser is open for this exact origin, refresh its preflight report too.
	if f := m.top(); f.Chooser != nil && f.Chooser.Origin.TaskID == msg.origin.TaskID {
		f.Chooser.Report = PreflightLocalClients(f.Chooser.Origin, m.preflightOptions())
	}
	return nil
}

// operate runs a mutation guarded by worktree/key concurrency protection.
// On timeout or ambiguous failure it marks unknown=true and never replays.
func (m *Model) operate(key string, origin *TaskOrigin, title string, timeout time.Duration, fn func(context.Context) (func(*Model) tea.Cmd, error)) tea.Cmd {
	if existing, busy := m.pending[key]; busy {
		m.inform(fmt.Sprintf("%s is already running for this target.", existing))
		return nil
	}
	m.pending[key] = title
	if f := m.top(); f.Form != nil {
		f.Form.Pending = true
	}
	m.inform(title + "...")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, timeout)
		defer cancel()
		apply, err := fn(ctx)
		unknown := errors.Is(err, context.DeadlineExceeded)
		return opResultMsg{
			key:     key,
			origin:  origin,
			title:   title,
			err:     err,
			unknown: unknown,
			apply:   apply,
		}
	}
}

func (m *Model) handleOpResult(msg opResultMsg) tea.Cmd {
	delete(m.pending, msg.key)
	if f := m.top(); f.Form != nil && f.Form.Pending {
		f.Form.Pending = false
		if msg.err == nil {
			_ = m.pop()
		}
	}

	var status string
	switch {
	case msg.unknown:
		status = fmt.Sprintf("%s: outcome unknown (timed out); inspect state before retrying manually.", msg.title)
	case msg.err != nil:
		status = fmt.Sprintf("%s failed: %s", msg.title, m.safe(msg.err.Error()))
	default:
		status = msg.title + " completed."
	}

	if msg.origin != nil {
		if e := m.entries[msg.origin.TaskID]; e != nil {
			e.StatusNote = status
		}
		// Only show on screen notice if still looking at this origin or a form/dialog.
		if cur, ok := m.ActiveTaskOrigin(); ok && cur.TaskID == msg.origin.TaskID {
			m.inform(status)
		} else if m.top().Kind == ScreenForm || m.top().Kind == ScreenHome {
			m.inform(status)
		}
	} else {
		m.inform(status)
	}

	if msg.apply != nil {
		return msg.apply(m)
	}
	return nil
}

func (m *Model) runChecks(origin TaskOrigin, stepIndex int) tea.Cmd {
	e := m.entries[origin.TaskID]
	if e == nil || e.Snapshot.Plan == nil {
		m.inform("No checks plan configured for this worktree.")
		return nil
	}
	if busy, ok := m.pending[origin.WorkDir]; ok {
		m.inform(fmt.Sprintf("%s is already running for this worktree.", busy))
		return nil
	}
	plan := *e.Snapshot.Plan
	full := stepIndex < 0
	if !full {
		if stepIndex >= len(plan.Steps) {
			return nil
		}
		plan.Steps = []contracts.CheckStep{plan.Steps[stepIndex]}
	}
	var gen uint64 = 1
	if e.Checks != nil {
		gen = e.Checks.Generation + 1
	}
	fp := e.Snapshot.Fingerprint
	e.Checks = &CheckRun{
		Origin:      origin,
		Generation:  gen,
		Fingerprint: fp,
		Full:        full,
		Running:     true,
	}
	m.pending[origin.WorkDir] = "Run checks"
	m.inform("Running checks for " + taskHeading(e.Item) + "...")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 120*time.Second)
		defer cancel()
		results, passed := harness.RunChecks(ctx, origin.WorkDir, &plan)
		var err error
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return checksResultMsg{
			origin:      origin,
			gen:         gen,
			fingerprint: fp,
			full:        full,
			results:     results,
			passed:      passed,
			err:         err,
		}
	}
}

func (m *Model) handleChecksResult(msg checksResultMsg) tea.Cmd {
	delete(m.pending, msg.origin.WorkDir)
	e := m.entries[msg.origin.TaskID]
	if e == nil {
		return nil
	}
	if e.Checks != nil && e.Checks.Generation != msg.gen {
		return nil
	}
	e.Checks = &CheckRun{
		Origin:      msg.origin,
		Generation:  msg.gen,
		Fingerprint: msg.fingerprint,
		Full:        msg.full,
		Running:     false,
		Passed:      msg.passed && msg.err == nil,
		Results:     msg.results,
		Err:         msg.err,
	}
	if msg.err != nil {
		e.StatusNote = "Checks error: " + m.safe(msg.err.Error())
	} else if msg.passed {
		e.StatusNote = fmt.Sprintf("Checks passed (%d step(s)).", len(msg.results))
	} else {
		e.StatusNote = fmt.Sprintf("Checks failed (%d step(s)).", len(msg.results))
	}
	// Attach notice only if user is still viewing the originating task.
	if active := m.currentTaskEntry(); active != nil && active.Item.ID == msg.origin.TaskID {
		m.inform(e.StatusNote)
	}
	return m.reloadOrigin(msg.origin)
}

func (m *Model) launchSelectedClient(origin TaskOrigin, client string) tea.Cmd {
	if busy, ok := m.pending[origin.WorkDir]; ok {
		m.inform(fmt.Sprintf("%s is already running for this worktree.", busy))
		return nil
	}
	// Run immediate synchronous preflight so ineligible clients fail fast without suspending terminal.
	report := PreflightLocalClients(origin, m.preflightOptions())
	if f := m.top(); f.Chooser != nil && f.Chooser.Origin.TaskID == origin.TaskID {
		f.Chooser.Report = report
	}
	if !report.SessionOK {
		m.inform("Launch blocked: " + report.SessionReason)
		return nil
	}
	if !report.ContextFresh {
		m.inform("Launch blocked: " + report.ContextReason)
		return nil
	}
	for _, c := range report.Clients {
		if c.Client == client && !c.Eligible {
			m.inform("Launch blocked: " + c.Reason)
			return nil
		}
	}

	m.pending[origin.WorkDir] = "Local client (" + client + ")"
	if f := m.top(); f.Chooser != nil {
		f.Chooser.Launching = true
		f.Chooser.Outcome = "Preparing " + clientDisplayName(client) + " hooks and harness..."
	}
	preflightOpts := m.preflightOptions()
	launchOpts := ctxclient.AgentLaunchOptions{
		Agent:           client,
		WorkDir:         origin.WorkDir,
		SockPath:        m.cfg.SockPath,
		ControlPlaneURL: m.cfg.ControlPlaneURL,
		Token:           m.cfg.Token,
		HarnessDBin:     m.cfg.HarnessDBin,
		HookBin:         m.cfg.HookBin,
		NoAutoStart:     m.cfg.NoAutoDaemon,
	}
	return func() tea.Msg {
		cmd, err := PrepareClientLaunch(origin, client, preflightOpts, launchOpts)
		return clientPreparedMsg{
			origin: origin,
			client: client,
			cmd:    cmd,
			err:    err,
		}
	}
}

func (m *Model) handleClientPrepared(msg clientPreparedMsg) tea.Cmd {
	if f := m.top(); f.Chooser != nil && f.Chooser.Origin.TaskID == msg.origin.TaskID {
		f.Chooser.Launching = false
	}
	if msg.err != nil {
		delete(m.pending, msg.origin.WorkDir)
		note := fmt.Sprintf("Failed to start %s: %s", msg.client, m.safe(msg.err.Error()))
		if e := m.entries[msg.origin.TaskID]; e != nil {
			e.StatusNote = note
		}
		if f := m.top(); f.Chooser != nil && f.Chooser.Origin.TaskID == msg.origin.TaskID {
			f.Chooser.Outcome = note
			f.Chooser.Report = PreflightLocalClients(msg.origin, m.preflightOptions())
		}
		m.inform(note)
		return nil
	}
	execFn := m.cfg.ExecProcess
	if execFn == nil {
		execFn = tea.ExecProcess
	}
	origin := msg.origin
	client := msg.client
	return execFn(msg.cmd, func(err error) tea.Msg {
		return clientExitedMsg{origin: origin, client: client, err: err}
	})
}

func (m *Model) handleClientExited(msg clientExitedMsg) tea.Cmd {
	delete(m.pending, msg.origin.WorkDir)
	var note string
	if msg.err != nil {
		note = fmt.Sprintf("%s exited with error: %s (terminal restored; not retried).", clientDisplayName(msg.client), m.safe(msg.err.Error()))
	} else {
		note = fmt.Sprintf("%s exited cleanly (terminal restored).", clientDisplayName(msg.client))
	}
	if e := m.entries[msg.origin.TaskID]; e != nil {
		e.StatusNote = note
		e.LastClient = msg.client
	}
	if f := m.top(); f.Chooser != nil && f.Chooser.Origin.TaskID == msg.origin.TaskID {
		f.Chooser.Launching = false
		f.Chooser.Outcome = note
		f.Chooser.Report = PreflightLocalClients(msg.origin, m.preflightOptions())
	}
	m.inform(note)
	// Always refresh originating task state regardless of current focus.
	return m.reloadOrigin(msg.origin)
}

// Local workflow actions bound to immutable TaskOrigin.

func (m *Model) repoOptions(role string) ([]formOption, map[string]ctxclient.ManagedRepo) {
	var opts []formOption
	byPath := make(map[string]ctxclient.ManagedRepo)
	for _, r := range m.repos {
		if role == "" || r.Role == role {
			opts = append(opts, formOption{Label: r.Name + " (" + r.Role + ")", Value: r.Path})
			byPath[r.Path] = r
		}
	}
	return opts, byPath
}

func (m *Model) preferredRepoPath() string {
	if o, ok := m.ActiveTaskOrigin(); ok && o.RepoPath != "" {
		return o.RepoPath
	}
	return m.repoDir
}

func (m *Model) openNewTaskForm() tea.Cmd {
	opts, byPath := m.repoOptions("")
	if len(opts) == 0 {
		m.inform("No managed repository found. Add a repository first.")
		return nil
	}
	return m.openForm("New task", &formState{
		Fields: []formField{
			textField("Title", ""),
			selectField("Repository", opts, m.preferredRepoPath()),
			textField("Ticket key (optional)", ""),
			multilineField("Summary (optional)", ""),
		},
		Confirm: "Create task",
		Preview: func(v []string) string {
			slug := ctxclient.NormalizeSlug(v[0])
			if slug == "" {
				return ""
			}
			repo := byPath[v[1]]
			if repo.Role == ctxclient.RepoRoleCode {
				parent := m.cfg.WorktreeParentDir
				if parent == "" {
					parent = filepath.Join(repo.Path, ".worktrees")
				} else if !filepath.IsAbs(parent) {
					parent = filepath.Join(repo.Path, parent)
				}
				return "Branch: feat/" + slug + "\nWorktree: " + filepath.Join(parent, "feat-"+slug)
			}
			return "Change: " + filepath.Join(repo.Path, "openspec", "changes", slug)
		},
		Submit: func(v []string) tea.Cmd {
			if strings.TrimSpace(v[0]) == "" {
				m.inform("Enter a task title.")
				return nil
			}
			repo := byPath[v[1]]
			createOpts := ctxclient.CreateRepoTaskOptions{
				Repo:      repo,
				Title:     v[0],
				TaskKey:   v[2],
				Why:       v[3],
				ParentDir: m.cfg.WorktreeParentDir,
				Actor:     m.actorID(),
			}
			cl := m.client
			return m.operate(repo.Path, nil, "Create task", 30*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
				res, err := ctxclient.CreateRepoTask(ctx, cl, createOpts)
				if err != nil {
					return func(m *Model) tea.Cmd { return m.discover(nil) }, err
				}
				target := &openTarget{
					WorkDir:    CanonicalPath(res.WorkDir),
					ChangeName: res.Slug,
					Tab:        TabSpec,
					OpenDetail: true,
				}
				return func(m *Model) tea.Cmd { return m.discover(target) }, nil
			})
		},
	})
}

func (m *Model) openAddRepoForm() tea.Cmd {
	roleOpts := []formOption{
		{Label: "code", Value: ctxclient.RepoRoleCode},
		{Label: "analytics", Value: ctxclient.RepoRoleAnalytics},
		{Label: "architecture", Value: ctxclient.RepoRoleArchitecture},
	}
	return m.openForm("Add managed repository", &formState{
		Fields: []formField{
			textField("Repository path", ""),
			textField("Display name (optional)", ""),
			selectField("Role", roleOpts, ctxclient.RepoRoleCode),
		},
		Confirm: "Save repository",
		Submit: func(v []string) tea.Cmd {
			entry, err := ctxclient.NormalizeManagedRepo(ctxclient.ManagedRepo{
				Path: v[0],
				Name: v[1],
				Role: v[2],
			})
			if err != nil {
				m.inform(err.Error())
				return nil
			}
			repoDir := m.repoDir
			return m.operate("repos", nil, "Add repository", 10*time.Second, func(context.Context) (func(*Model) tea.Cmd, error) {
				wsCfg, err := ctxclient.LoadWorkspaceConfig(repoDir)
				if err != nil {
					return nil, err
				}
				wsCfg.ManagedRepos, err = ctxclient.UpsertManagedRepo(wsCfg.ManagedRepos, entry)
				if err != nil {
					return nil, err
				}
				if err := ctxclient.SaveWorkspaceConfig(repoDir, wsCfg); err != nil {
					return nil, err
				}
				return func(m *Model) tea.Cmd { return m.discover(nil) }, nil
			})
		},
	})
}

func (m *Model) openDefaultAgentForm() tea.Cmd {
	opts := make([]formOption, 0, len(SupportedClients))
	for _, c := range SupportedClients {
		opts = append(opts, formOption{Label: clientDisplayName(c), Value: c})
	}
	return m.openForm("Default local client preference", &formState{
		Fields:  []formField{selectField("Client", opts, m.cfg.DefaultAgent)},
		Confirm: "Save preference",
		Preview: func([]string) string {
			return "Preference highlights your preferred client in the chooser; launch still requires installed executable, explicit session binding, and verified hooks."
		},
		Submit: func(v []string) tea.Cmd {
			agent := v[0]
			return m.operate("preferences", nil, "Save default agent", 10*time.Second, func(context.Context) (func(*Model) tea.Cmd, error) {
				prefs, err := ctxclient.LoadUserConfig()
				if err != nil {
					return nil, err
				}
				prefs.DefaultAgent = agent
				if err := ctxclient.SaveUserConfig(prefs); err != nil {
					return nil, err
				}
				return func(m *Model) tea.Cmd {
					m.cfg.DefaultAgent = agent
					return nil
				}, nil
			})
		},
	})
}

func (m *Model) openScaffoldForm(origin TaskOrigin) tea.Cmd {
	return m.openForm("Scaffold OpenSpec change", &formState{
		Fields: []formField{
			textField("Change slug", origin.ChangeName),
			textField("Capability name", ""),
			textField("Title", ""),
			multilineField("Why", ""),
		},
		Confirm: "Scaffold change",
		Submit: func(v []string) tea.Cmd {
			if strings.TrimSpace(v[0]) == "" {
				m.inform("Enter a change slug.")
				return nil
			}
			o := origin
			return m.operate(o.WorkDir, &o, "Scaffold change", 15*time.Second, func(context.Context) (func(*Model) tea.Cmd, error) {
				_, err := ctxclient.ScaffoldOpenSpecChange(o.WorkDir, v[0], v[1], v[2], v[3])
				if err != nil {
					return nil, err
				}
				return func(m *Model) tea.Cmd { return tea.Batch(m.discover(nil), m.reloadOrigin(o)) }, nil
			})
		},
	})
}

func (m *Model) validateChange(origin TaskOrigin, all bool) tea.Cmd {
	o := origin
	return m.operate(o.WorkDir, &o, "Validate OpenSpec", 15*time.Second, func(context.Context) (func(*Model) tea.Cmd, error) {
		var issues []openspec.Issue
		if all || o.ChangeName == "" {
			issues = openspec.ValidateAllActive(o.WorkDir)
		} else {
			issues = openspec.ValidateChange(o.WorkDir, o.ChangeName)
		}
		return func(m *Model) tea.Cmd {
			if len(issues) == 0 {
				m.inform("OpenSpec validation passed.")
				return m.reloadOrigin(o)
			}
			var lines []string
			for _, iss := range issues {
				lines = append(lines, "- "+iss.String())
			}
			m.openDocument(fmt.Sprintf("Validation issues (%d)", len(issues)), strings.Join(lines, "\n"), "")
			return m.reloadOrigin(o)
		}, nil
	})
}

func (m *Model) toggleChecklist(origin TaskOrigin, tasksPath string, index int) tea.Cmd {
	o := origin
	return m.operate(o.WorkDir, &o, "Update checklist", 10*time.Second, func(context.Context) (func(*Model) tea.Cmd, error) {
		if _, err := ctxclient.ToggleTaskFile(tasksPath, index); err != nil {
			return nil, err
		}
		return func(m *Model) tea.Cmd { return m.reloadOrigin(o) }, nil
	})
}

func (m *Model) openAddChecklistForm(origin TaskOrigin, tasksPath string) tea.Cmd {
	return m.openForm("Add checklist item", &formState{
		Fields:  []formField{textField("Item description", "")},
		Confirm: "Add item",
		Submit: func(v []string) tea.Cmd {
			if strings.TrimSpace(v[0]) == "" {
				m.inform("Enter checklist text.")
				return nil
			}
			o := origin
			return m.operate(o.WorkDir, &o, "Add checklist item", 10*time.Second, func(context.Context) (func(*Model) tea.Cmd, error) {
				if _, err := ctxclient.AddTaskItem(tasksPath, strings.TrimSpace(v[0])); err != nil {
					return nil, err
				}
				return func(m *Model) tea.Cmd { return m.reloadOrigin(o) }, nil
			})
		},
	})
}

func (m *Model) openLocalDocument(origin TaskOrigin, relPath string) tea.Cmd {
	abs := filepath.Join(origin.WorkDir, filepath.FromSlash(relPath))
	raw, err := os.ReadFile(abs)
	if err != nil {
		m.inform("Read document failed: " + err.Error())
		return nil
	}
	format := ""
	if strings.HasSuffix(strings.ToLower(relPath), ".md") {
		format = "markdown"
	}
	m.openDocument(relPath, string(raw), format)
	return nil
}

func (m *Model) browseBaselineSpecs(origin TaskOrigin) tea.Cmd {
	specsDir := filepath.Join(origin.WorkDir, "openspec", "specs")
	entries, err := os.ReadDir(specsDir)
	if err != nil {
		m.inform("No baseline specs found under openspec/specs/.")
		return nil
	}
	var lines []string
	var ctrls []control
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		rel := filepath.ToSlash(filepath.Join("openspec", "specs", ent.Name(), "spec.md"))
		if _, statErr := os.Stat(filepath.Join(origin.WorkDir, filepath.FromSlash(rel))); statErr == nil {
			name := ent.Name()
			lines = append(lines, "- "+name+": "+rel)
			ctrls = append(ctrls, control{
				id:    "baseline:" + name,
				label: "Open " + name,
				run:   func() tea.Cmd { return m.openLocalDocument(origin, rel) },
			})
		}
	}
	if len(lines) == 0 {
		m.inform("No baseline specs found.")
		return nil
	}
	m.openDocument("Baseline specs", strings.Join(lines, "\n"), "", ctrls...)
	return nil
}

func (m *Model) startImplementation(origin TaskOrigin) tea.Cmd {
	e := m.entries[origin.TaskID]
	if e == nil || e.Snapshot.Change == nil {
		m.inform("Create and validate an OpenSpec change first.")
		return nil
	}
	opts := ctxclient.TransitionTaskOptions{
		SourceDir:     origin.WorkDir,
		ChangeName:    e.Snapshot.Change.Name,
		TargetPhase:   contracts.PhaseImplement,
		ParentDir:     m.cfg.WorktreeParentDir,
		Actor:         m.actorID(),
		ValidateFirst: true,
	}
	if origin.RepoRole == ctxclient.RepoRoleCode {
		return m.runTransition(origin, opts)
	}
	codeOpts, byPath := m.repoOptions(ctxclient.RepoRoleCode)
	if len(codeOpts) == 0 {
		m.inform("Add a managed code repository before transitioning this task.")
		return nil
	}
	return m.openForm("Start implementation", &formState{
		Fields:  []formField{selectField("Code repository", codeOpts, e.Item.TargetRepoPath)},
		Confirm: "Start implementation",
		Preview: func(v []string) string {
			return fmt.Sprintf("Source: %s\nDestination: %s\nBranch: feat/%s", taskHeading(e.Item), byPath[v[0]].Path, opts.ChangeName)
		},
		Submit: func(v []string) tea.Cmd {
			sel := opts
			sel.TargetRepo = byPath[v[0]]
			return m.runTransition(origin, sel)
		},
	})
}

func (m *Model) runTransition(origin TaskOrigin, opts ctxclient.TransitionTaskOptions) tea.Cmd {
	cl := m.client
	o := origin
	return m.operate(o.WorkDir, &o, "Start implementation", 30*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
		issues := openspec.ValidateChange(opts.SourceDir, opts.ChangeName)
		if len(issues) > 0 {
			return func(m *Model) tea.Cmd {
				var lines []string
				for _, iss := range issues {
					lines = append(lines, "- "+iss.String())
				}
				m.openDocument(fmt.Sprintf("Validation issues (%d)", len(issues)), strings.Join(lines, "\n"), "")
				return m.reloadOrigin(o)
			}, nil
		}
		res, err := ctxclient.TransitionTaskToImplement(ctx, cl, opts)
		if err != nil {
			return func(m *Model) tea.Cmd { return m.reloadOrigin(o) }, err
		}
		return func(m *Model) tea.Cmd {
			if res != nil && len(res.ValidationIssues) > 0 {
				var lines []string
				for _, iss := range res.ValidationIssues {
					lines = append(lines, "- "+iss.String())
				}
				m.openDocument(fmt.Sprintf("Validation issues (%d)", len(res.ValidationIssues)), strings.Join(lines, "\n"), "")
				return m.reloadOrigin(o)
			}
			if res != nil {
				// Route directly to destination task detail (never embedded chat).
				target := &openTarget{
					WorkDir:    CanonicalPath(res.WorktreeDir),
					ChangeName: res.ChangeName,
					Tab:        TabSpec,
					OpenDetail: true,
				}
				return m.discover(target)
			}
			return tea.Batch(m.discover(nil), m.reloadOrigin(o))
		}, nil
	})
}

func (m *Model) openSwitchPhaseForm(origin TaskOrigin) tea.Cmd {
	cur := string(contracts.PhaseSpec)
	if e := m.entries[origin.TaskID]; e != nil && e.Snapshot.Session != nil && e.Snapshot.Session.Phase != "" {
		cur = string(e.Snapshot.Session.Phase)
	}
	opts := []formOption{
		{Label: "spec", Value: string(contracts.PhaseSpec)},
		{Label: "implement", Value: string(contracts.PhaseImplement)},
		{Label: "review", Value: string(contracts.PhaseReview)},
	}
	return m.openForm("Switch SDD phase", &formState{
		Fields:  []formField{selectField("Phase", opts, cur)},
		Confirm: "Switch phase",
		Submit: func(v []string) tea.Cmd {
			o := origin
			phase := contracts.SDDPhase(v[0])
			return m.operate(o.WorkDir, &o, "Switch phase", 15*time.Second, func(context.Context) (func(*Model) tea.Cmd, error) {
				if _, err := ctxclient.UpdateWorktreePhase(o.WorkDir, phase); err != nil {
					return nil, err
				}
				return func(m *Model) tea.Cmd { return m.reloadOrigin(o) }, nil
			})
		},
	})
}

func (m *Model) syncContext(origin TaskOrigin) tea.Cmd {
	o := origin
	cl := m.client
	return m.operate(o.WorkDir, &o, "Sync context", 20*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
		if _, err := ctxclient.SyncWorktreeContext(ctx, cl, o.WorkDir, o.ChangeName); err != nil {
			return nil, err
		}
		return func(m *Model) tea.Cmd { return m.reloadOrigin(o) }, nil
	})
}

func (m *Model) openArchiveConfirm(origin TaskOrigin) tea.Cmd {
	if origin.ChangeName == "" {
		m.inform("No exact OpenSpec change selected to archive.")
		return nil
	}
	preview := fmt.Sprintf("Archive OpenSpec change %q in %s into openspec/specs/?\nArchive is distinct from verification.", origin.ChangeName, origin.WorkDir)
	return m.openConfirm("Archive OpenSpec change", preview, "Archive change", func() tea.Cmd {
		o := origin
		return m.operate(o.WorkDir, &o, "Archive change", 20*time.Second, func(context.Context) (func(*Model) tea.Cmd, error) {
			if _, err := openspec.ArchiveChange(o.WorkDir, o.ChangeName); err != nil {
				return nil, err
			}
			return func(m *Model) tea.Cmd {
				if e := m.entries[o.TaskID]; e != nil {
					e.Archived = true
				}
				return tea.Batch(m.discover(nil), m.reloadOrigin(o))
			}, nil
		})
	})
}

func (m *Model) openDiff(origin TaskOrigin, filePath string) tea.Cmd {
	o := origin
	return m.operate(o.WorkDir+":diff", &o, "Load diff", 10*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
		diff, err := ctxclient.GitDiff(ctx, o.WorkDir, filePath)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(diff) == "" {
			diff = "No diff output for " + filePath
		}
		title := "Git diff"
		if filePath != "" {
			title = "Diff: " + filePath
		}
		return func(m *Model) tea.Cmd {
			m.openDocument(title, diff, "diff")
			return nil
		}, nil
	})
}

func (m *Model) openCommitForm(origin TaskOrigin) tea.Cmd {
	e := m.entries[origin.TaskID]
	var files []string
	if e != nil {
		for _, f := range e.Snapshot.Files {
			files = append(files, f.Code+" "+f.Path)
		}
	}
	return m.openForm("Commit changes", &formState{
		Fields: []formField{
			textField("Commit message", ""),
		},
		Confirm: "Commit staged/modified files",
		Preview: func([]string) string {
			if len(files) == 0 {
				return "Working tree is clean."
			}
			return "Worktree: " + origin.WorkDir + "\nFiles:\n" + strings.Join(files, "\n")
		},
		Submit: func(v []string) tea.Cmd {
			msg := strings.TrimSpace(v[0])
			if msg == "" {
				m.inform("Enter a commit message.")
				return nil
			}
			o := origin
			return m.operate(o.WorkDir, &o, "Commit changes", 20*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
				if _, err := ctxclient.GitCommit(ctx, o.WorkDir, true, nil, msg); err != nil {
					return nil, err
				}
				return func(m *Model) tea.Cmd { return m.reloadOrigin(o) }, nil
			})
		},
	})
}

func (m *Model) openMergePreviewForm(origin TaskOrigin) tea.Cmd {
	return m.openForm("Preview merge conflicts", &formState{
		Fields:  []formField{textField("Base ref", "main")},
		Confirm: "Run merge-tree preview",
		Submit: func(v []string) tea.Cmd {
			base := strings.TrimSpace(v[0])
			if base == "" {
				base = "main"
			}
			o := origin
			return m.operate(o.WorkDir+":merge", &o, "Merge preview", 15*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
				res, err := ctxclient.GitMergeTreeCheck(ctx, o.WorkDir, base)
				if err != nil {
					return nil, err
				}
				var b strings.Builder
				fmt.Fprintf(&b, "Base ref: %s\nClean merge: %t\nTree SHA: %s\n", base, res.Clean, res.TreeSHA)
				if strings.TrimSpace(res.Output) != "" {
					b.WriteString("\n" + res.Output)
				}
				return func(m *Model) tea.Cmd {
					m.openDocument("Merge preview vs "+base, b.String(), "")
					return nil
				}, nil
			})
		},
	})
}

func (m *Model) recordAdmission(origin TaskOrigin) tea.Cmd {
	if !m.requireRole(false) {
		return nil
	}
	e := m.entries[origin.TaskID]
	if e == nil || e.Checks == nil || e.Checks.Running || !e.Checks.Full || !e.Checks.Passed || e.Checks.Fingerprint != e.Snapshot.Fingerprint {
		m.inform("Run and pass the full checks plan for the current files before recording admission.")
		return nil
	}
	adm := contracts.Admission{
		SpecID:       origin.ChangeName,
		ActorID:      m.actorID(),
		RepoName:     origin.RepoName,
		BranchName:   nonEmpty(e.Snapshot.Branch, origin.Branch),
		CommitSHA:    e.Snapshot.Head,
		Checks:       e.Checks.Results,
		ChecksPassed: true,
	}
	if e.Snapshot.Session != nil {
		adm.SessionID = e.Snapshot.Session.SessionID
		adm.SpecSHA256 = e.Snapshot.Session.SpecSHA256
		if e.Snapshot.Session.SpecID != "" {
			adm.SpecID = e.Snapshot.Session.SpecID
		}
	}
	cl := m.client
	o := origin
	return m.operate(o.WorkDir, &o, "Record admission", 15*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
		if _, err := cl.RecordAdmission(ctx, adm); err != nil {
			return nil, err
		}
		return func(m *Model) tea.Cmd { return m.reloadOrigin(o) }, nil
	})
}

func (m *Model) openPrepareWorktreeForm() tea.Cmd {
	opts, byPath := m.repoOptions(ctxclient.RepoRoleCode)
	if len(opts) == 0 {
		m.inform("No managed code repository found.")
		return nil
	}
	return m.openForm("Prepare worktree", &formState{
		Fields: []formField{
			selectField("Repository", opts, m.preferredRepoPath()),
			textField("Branch name", ""),
			textField("Base ref", "HEAD"),
			textField("Spec slug (optional)", ""),
		},
		Confirm: "Prepare worktree",
		Submit: func(v []string) tea.Cmd {
			branch := strings.TrimSpace(v[1])
			if branch == "" {
				m.inform("Enter a branch name.")
				return nil
			}
			repo := byPath[v[0]]
			cl := m.client
			prepOpts := ctxclient.PrepareWorktreeOptions{
				Repo:     repo.Path,
				Branch:   branch,
				BaseRef:  strings.TrimSpace(v[2]),
				Dir:      m.cfg.WorktreeParentDir,
				Phase:    contracts.PhaseImplement,
				SpecSlug: strings.TrimSpace(v[3]),
				Actor:    m.actorID(),
			}
			return m.operate(repo.Path, nil, "Prepare worktree", 25*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
				res, err := ctxclient.PrepareWorktree(ctx, cl, prepOpts)
				if err != nil {
					return nil, err
				}
				target := &openTarget{WorkDir: CanonicalPath(res.TargetDir), ChangeName: prepOpts.SpecSlug, Tab: TabSpec, OpenDetail: true}
				return func(m *Model) tea.Cmd { return m.discover(target) }, nil
			})
		},
	})
}

func (m *Model) openRemoveWorktreeForm(item ctxclient.WorkspaceTaskItem) tea.Cmd {
	if item.IsMain {
		m.inform("Cannot remove the main git worktree.")
		return nil
	}
	preview := fmt.Sprintf("Remove linked worktree:\nPath: %s\nBranch: %s\nDirty files: %d", item.WorkDir, item.Branch, item.DirtyCount)
	return m.openConfirm("Remove worktree", preview, "Remove worktree", func() tea.Cmd {
		repoPath, targetPath := item.RepoPath, item.WorkDir
		return m.operate(targetPath, nil, "Remove worktree", 20*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
			if err := ctxclient.RemoveWorktree(ctx, repoPath, targetPath, false); err != nil {
				return nil, err
			}
			return func(m *Model) tea.Cmd { return m.discover(nil) }, nil
		})
	})
}

// Remote control-plane operations (Health, Team, System, SSE).

func (m *Model) refreshHealth() tea.Cmd {
	if m.client == nil {
		return nil
	}
	m.healthGen++
	gen, cl := m.healthGen, m.client
	m.connecting = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
		defer cancel()
		health, err := cl.Health(ctx)
		out := healthMsg{gen: gen}
		if err == nil {
			out.health = health
			if cl.Token != "" {
				out.actor, _ = cl.Me(ctx)
			}
		}
		return out
	}
}

func (m *Model) handleHealth(msg healthMsg) tea.Cmd {
	if msg.gen != m.healthGen {
		return nil
	}
	wasOnline := m.online()
	m.health = msg.health
	m.actor = msg.actor
	m.connecting = false
	if !wasOnline && m.online() {
		if m.top().Kind == ScreenTeam {
			return m.refreshTeamTab(m.top().TeamTab)
		}
		if m.top().Kind == ScreenSystem {
			return m.refreshSystemTab(m.top().SystemTab)
		}
	}
	return nil
}

func (m *Model) refreshTeamTab(tab TeamTab) tea.Cmd {
	if !m.online() || m.client == nil {
		return nil
	}
	key := string(tab)
	b := m.bucket(key)
	b.Gen++
	b.Loading = true
	gen, cl := b.Gen, m.client
	filter, query := b.Filter, b.Query
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		var val any
		var err error
		switch tab {
		case TeamSpecs:
			val, err = cl.ListSpecs(ctx)
		case TeamProposals:
			val, err = cl.ListProposals(ctx, contracts.ProposalStatus(filter))
		case TeamSearch:
			if strings.TrimSpace(query) != "" {
				val, err = cl.Search(ctx, query, "", "", 20)
			}
		case TeamSources:
			val, err = cl.ListSources(ctx)
		}
		return remoteTabMsg{bucketKey: key, gen: gen, value: val, err: err}
	}
}

func (m *Model) refreshSystemTab(tab SystemTab) tea.Cmd {
	if tab == SystemHealth {
		return m.refreshHealth()
	}
	if tab == SystemWorktrees || tab == SystemEvents {
		return nil
	}
	if !m.online() || m.client == nil {
		return nil
	}
	key := string(tab)
	b := m.bucket(key)
	b.Gen++
	b.Loading = true
	gen, cl := b.Gen, m.client
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Second)
		defer cancel()
		var val any
		var err error
		switch tab {
		case SystemAdmissions:
			val, err = cl.ListAdmissions(ctx, "", 30)
		case SystemAudit:
			val, err = cl.ListAuditEvents(ctx, "", "", 40)
		}
		return remoteTabMsg{bucketKey: key, gen: gen, value: val, err: err}
	}
}

func (m *Model) handleRemoteTab(msg remoteTabMsg) tea.Cmd {
	b := m.bucket(msg.bucketKey)
	if b.Gen != msg.gen {
		return nil
	}
	b.Loading = false
	b.Loaded = true
	b.Value = msg.value
	b.Err = msg.err
	return nil
}

func (m *Model) openRemoteSpec(spec store.SpecRecord) tea.Cmd {
	var ctrls []control
	if spec.Status != contracts.SpecApproved {
		ctrls = append(ctrls, control{
			id:    "approve-spec",
			label: fmt.Sprintf("Approve r%d (%s)", spec.Revision, shortHash(spec.CurrentSHA256)),
			run:   func() tea.Cmd { return m.approveRemoteSpec(spec) },
		})
	}
	body := fmt.Sprintf("Slug: %s\nStatus: %s\nRevision: %d\nSHA-256: %s\n\n%s", spec.Slug, spec.Status, spec.Revision, spec.CurrentSHA256, spec.BodyText)
	m.openDocument(spec.Title, body, "markdown", ctrls...)
	return nil
}

func (m *Model) approveRemoteSpec(spec store.SpecRecord) tea.Cmd {
	if !m.requireRole(true) {
		return nil
	}
	preview := fmt.Sprintf("Approve specification %q\nExact revision: %d\nExact SHA-256: %s", spec.Slug, spec.Revision, spec.CurrentSHA256)
	return m.openConfirm("Approve specification", preview, "Approve exact revision", func() tea.Cmd {
		cl := m.client
		return m.operate("spec:"+spec.Slug, nil, "Approve spec", 15*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
			_, err := cl.ApproveSpec(ctx, spec.Slug, spec.CurrentSHA256, spec.Revision)
			if err != nil {
				if ctxclient.IsStatus(err, http.StatusConflict) {
					return func(m *Model) tea.Cmd { return m.refreshTeamTab(TeamSpecs) }, errors.New("stale revision or hash conflict (HTTP 409); specs refreshed, review latest revision before approving")
				}
				return nil, err
			}
			return func(m *Model) tea.Cmd { return m.refreshTeamTab(TeamSpecs) }, nil
		})
	})
}

func (m *Model) openCreateProposalForm() tea.Cmd {
	if !m.requireRole(false) {
		return nil
	}
	kindOpts := []formOption{
		{Label: "Decision", Value: string(contracts.ProposalDecision)},
		{Label: "Note", Value: string(contracts.ProposalNote)},
		{Label: "Spec delta", Value: string(contracts.ProposalSpecDelta)},
	}
	return m.openForm("New team proposal", &formState{
		Fields: []formField{
			textField("Title", ""),
			selectField("Kind", kindOpts, string(contracts.ProposalDecision)),
			textField("Spec ID (optional)", ""),
			multilineField("Body", ""),
		},
		Confirm: "Submit proposal",
		Submit: func(v []string) tea.Cmd {
			if strings.TrimSpace(v[0]) == "" || strings.TrimSpace(v[3]) == "" {
				m.inform("Enter both title and body.")
				return nil
			}
			req := ctxclient.CreateProposalRequest{
				Title:  strings.TrimSpace(v[0]),
				Kind:   contracts.ProposalKind(v[1]),
				SpecID: strings.TrimSpace(v[2]),
				Body:   v[3],
			}
			cl := m.client
			return m.operate("proposal:new", nil, "Submit proposal", 15*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
				if _, err := cl.CreateProposal(ctx, req); err != nil {
					// Keep form open so draft survives secret scan or validation failure.
					return nil, err
				}
				return func(m *Model) tea.Cmd { return m.refreshTeamTab(TeamProposals) }, nil
			})
		},
	})
}

func (m *Model) openProposalDetail(p store.ProposalRecord) tea.Cmd {
	var ctrls []control
	if p.Status == contracts.ProposalPending {
		ctrls = append(ctrls,
			control{
				id:    "approve-proposal",
				label: fmt.Sprintf("Approve (%s)", shortHash(p.BlobSHA256)),
				run:   func() tea.Cmd { return m.approveProposal(p) },
			},
			control{
				id:    "reject-proposal",
				label: "Reject",
				run:   func() tea.Cmd { return m.rejectProposalForm(p) },
			},
		)
	}
	body := fmt.Sprintf("ID: %s\nKind: %s\nStatus: %s\nAuthor: %s\nSHA-256: %s\n\n%s", p.ID, p.Kind, p.Status, p.AuthorActorID, p.BlobSHA256, p.BodyText)
	m.openDocument(p.Title, body, "markdown", ctrls...)
	return nil
}

func (m *Model) approveProposal(p store.ProposalRecord) tea.Cmd {
	if !m.requireRole(true) {
		return nil
	}
	preview := fmt.Sprintf("Approve proposal %q\nExact SHA-256: %s", p.Title, p.BlobSHA256)
	return m.openConfirm("Approve proposal", preview, "Approve exact hash", func() tea.Cmd {
		cl := m.client
		return m.operate("proposal:"+p.ID, nil, "Approve proposal", 15*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
			if _, err := cl.ApproveProposal(ctx, p.ID, p.BlobSHA256); err != nil {
				if ctxclient.IsStatus(err, http.StatusConflict) {
					return func(m *Model) tea.Cmd { return m.refreshTeamTab(TeamProposals) }, errors.New("stale proposal hash conflict (HTTP 409); proposals refreshed")
				}
				return nil, err
			}
			return func(m *Model) tea.Cmd { return m.refreshTeamTab(TeamProposals) }, nil
		})
	})
}

func (m *Model) rejectProposalForm(p store.ProposalRecord) tea.Cmd {
	if !m.requireRole(true) {
		return nil
	}
	return m.openForm("Reject proposal", &formState{
		Fields:  []formField{textField("Rejection reason", "")},
		Confirm: "Reject exact hash",
		Preview: func([]string) string { return fmt.Sprintf("Proposal: %s\nSHA-256: %s", p.Title, p.BlobSHA256) },
		Submit: func(v []string) tea.Cmd {
			reason := strings.TrimSpace(v[0])
			if reason == "" {
				m.inform("Enter a rejection reason.")
				return nil
			}
			cl := m.client
			return m.operate("proposal:"+p.ID, nil, "Reject proposal", 15*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
				if _, err := cl.RejectProposal(ctx, p.ID, p.BlobSHA256, reason); err != nil {
					return nil, err
				}
				return func(m *Model) tea.Cmd { return m.refreshTeamTab(TeamProposals) }, nil
			})
		},
	})
}

func (m *Model) openSearchForm() tea.Cmd {
	b := m.bucket(string(TeamSearch))
	return m.openForm("Search team context", &formState{
		Fields:  []formField{textField("Query", b.Query)},
		Confirm: "Search",
		Submit: func(v []string) tea.Cmd {
			q := strings.TrimSpace(v[0])
			if q == "" {
				m.inform("Enter a search query.")
				return nil
			}
			if !m.online() {
				m.inform("Offline: team search requires a control-plane connection.")
				return nil
			}
			b.Query = q
			_ = m.pop()
			return m.refreshTeamTab(TeamSearch)
		},
	})
}

func (m *Model) syncSources() tea.Cmd {
	if !m.requireRole(true) {
		return nil
	}
	cl := m.client
	return m.operate("sources:sync", nil, "Sync sources", 20*time.Second, func(ctx context.Context) (func(*Model) tea.Cmd, error) {
		if _, err := cl.SyncSources(ctx, ctxclient.SyncSourcesRequest{}); err != nil {
			return nil, err
		}
		return func(m *Model) tea.Cmd { return m.refreshTeamTab(TeamSources) }, nil
	})
}

func (m *Model) startEvents() tea.Cmd {
	if m.cfg.DisableSSE || m.client == nil || m.sseStarted {
		return nil
	}
	m.sseStarted = true
	ch := make(chan tea.Msg, 64)
	m.sseCh = ch
	cl := m.client
	go func() {
		cl.StreamEvents(m.ctx, ctxclient.SSEOptions{
			Since: m.lastEvent,
			OnEvent: func(ev contracts.Event) {
				select {
				case ch <- sseEventMsg{event: ev}:
				case <-m.ctx.Done():
				}
			},
			OnState: func(st ctxclient.SSEState, _ error) {
				select {
				case ch <- sseStateMsg{state: st}:
				case <-m.ctx.Done():
				}
			},
		})
	}()
	return m.waitNextEvent()
}

func (m *Model) waitNextEvent() tea.Cmd {
	ch := m.sseCh
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case msg := <-ch:
			return msg
		case <-m.ctx.Done():
			return nil
		}
	}
}

func (m *Model) handleSSEEvent(msg sseEventMsg) tea.Cmd {
	ev := msg.event
	if ev.Seq > 0 {
		if m.seenEvents[ev.Seq] {
			return m.waitNextEvent()
		}
		m.seenEvents[ev.Seq] = true
		if ev.Seq > m.lastEvent {
			m.lastEvent = ev.Seq
		}
	}
	m.events = append([]contracts.Event{ev}, m.events...)
	if len(m.events) > 100 {
		m.events = m.events[:100]
	}
	// Never steal task focus on incoming SSE events.
	cmds := []tea.Cmd{m.waitNextEvent()}
	if m.top().Kind == ScreenTeam {
		cmds = append(cmds, m.refreshTeamTab(m.top().TeamTab))
	}
	return tea.Batch(cmds...)
}

func shortHash(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

func nextActionFor(e *taskEntry) (label string, reason string, run func(*Model) tea.Cmd) {
	origin := OriginFromItem(e.Item)
	checksPassed := e.Checks != nil && !e.Checks.Running && e.Checks.Full && e.Checks.Passed && e.Checks.Fingerprint == e.Snapshot.Fingerprint
	var changes []ctxclient.OpenSpecChangeInfo
	if e.Snapshot.Change != nil {
		changes = []ctxclient.OpenSpecChangeInfo{*e.Snapshot.Change}
	}
	in := ctxclient.NextStepInput{
		WorktreePath: origin.WorkDir,
		Branch:       nonEmpty(e.Snapshot.Branch, origin.Branch),
		Session:      e.Snapshot.Session,
		Drifted:      e.Snapshot.Drifted,
		Changes:      changes,
		GitFiles:     e.Snapshot.Files,
		ChecksPassed: checksPassed,
	}
	step := ctxclient.ComputeNextStep(in)
	switch step.ID {
	case ctxclient.NextStepSyncDrift:
		return "Sync context", step.Reason, func(m *Model) tea.Cmd { return m.syncContext(origin) }
	case ctxclient.NextStepStartFeature:
		return "Scaffold change", step.Reason, func(m *Model) tea.Cmd { return m.openScaffoldForm(origin) }
	case ctxclient.NextStepFixSpec:
		return "Review validation issues", step.Reason, func(m *Model) tea.Cmd { return m.validateChange(origin, false) }
	case ctxclient.NextStepWriteSpec:
		return "Launch local client (draft spec)", step.Reason, func(m *Model) tea.Cmd { return m.openChooser(origin) }
	case ctxclient.NextStepAdvanceImpl:
		return "Start implementation", step.Reason, func(m *Model) tea.Cmd { return m.startImplementation(origin) }
	case ctxclient.NextStepLaunchAgent:
		return "Launch local client", step.Reason, func(m *Model) tea.Cmd { return m.openChooser(origin) }
	case ctxclient.NextStepRunChecks:
		return "Run checks", step.Reason, func(m *Model) tea.Cmd { return m.runChecks(origin, -1) }
	case ctxclient.NextStepCommitChanges:
		return "Commit changes", step.Reason, func(m *Model) tea.Cmd { return m.openCommitForm(origin) }
	case ctxclient.NextStepArchiveChange:
		return "Archive change", step.Reason, func(m *Model) tea.Cmd { return m.openArchiveConfirm(origin) }
	default:
		return "Launch local client", step.Reason, func(m *Model) tea.Cmd { return m.openChooser(origin) }
	}
}

func sortTasksStable(items []ctxclient.WorkspaceTaskItem) {
	slices.SortStableFunc(items, func(a, b ctxclient.WorkspaceTaskItem) int {
		if a.RepoName != b.RepoName {
			return strings.Compare(a.RepoName, b.RepoName)
		}
		return strings.Compare(a.ID, b.ID)
	})
}
