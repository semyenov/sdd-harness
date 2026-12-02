package tui

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

type taskState struct {
	item      ctxclient.WorkspaceTaskItem
	view      taskView
	scroll    [3]int
	snapshot  snapshot
	loaded    bool
	loading   bool
	load      uint64
	completed bool
	message   string
	checks    *checkRun
	chat      chatState
}

type snapshot struct {
	change      *ctxclient.OpenSpecChangeInfo
	files       []ctxclient.GitFileStatus
	plan        *contracts.ChecksPlan
	session     *harness.SessionBinding
	head        string
	branch      string
	fingerprint string
	drifted     bool
	err         error
}

type taskTarget struct {
	path   string
	change string
	view   taskView
}

type discoveredTasks struct {
	generation uint64
	repo       string
	launchTree string
	repos      []ctxclient.ManagedRepo
	items      []ctxclient.WorkspaceTaskItem
	target     *taskTarget
}

func (a *App) discover(target *taskTarget) tea.Cmd {
	a.discovery++
	generation, launch, sock := a.discovery, a.launchDir, a.cfg.SockPath
	configured := append([]ctxclient.ManagedRepo(nil), a.cfg.ManagedRepos...)
	a.discovering = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(a.ctx, 12*time.Second)
		defer cancel()
		repo, launchTree := launch, ""
		if trees, err := ctxclient.ListWorktrees(ctx, launch, sock); err == nil {
			for _, tree := range trees {
				path := canonicalPath(tree.Path)
				if tree.IsMain {
					repo = path
				}
				if len(path) > len(launchTree) && insidePath(path, launch) {
					launchTree = path
				}
			}
		}
		saved, _ := ctxclient.LoadUserConfig()
		saved.ManagedRepos = append(saved.ManagedRepos, configured...)
		repos := ctxclient.ResolveManagedRepos(repo, saved)
		items := ctxclient.DiscoverManagedTasks(ctx, repos, sock)
		for i := range items {
			items[i].WorkDir = canonicalPath(items[i].WorkDir)
		}
		return discoveredTasks{generation, repo, launchTree, repos, items, target}
	}
}

func insidePath(dir, target string) bool {
	rel, err := filepath.Rel(dir, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (a *App) receiveTasks(msg discoveredTasks) tea.Cmd {
	if msg.generation != a.discovery {
		return nil
	}
	initial := !a.discovered
	a.discovered, a.discovering = true, false
	a.repoDir, a.repos, a.tasks = msg.repo, msg.repos, msg.items
	for _, item := range a.tasks {
		if state := a.states[item.ID]; state != nil {
			state.item = item
		}
	}
	if msg.target != nil {
		for _, item := range a.tasks {
			if item.WorkDir == msg.target.path && (msg.target.change == "" || item.ChangeName == msg.target.change) {
				return a.activate(item, &msg.target.view)
			}
		}
	}
	var cursorFound bool
	for _, item := range a.tasks {
		cursorFound = cursorFound || a.cursor == item.ID
		if initial && msg.launchTree != a.repoDir && item.WorkDir == msg.launchTree {
			return a.activate(item, nil)
		}
	}
	if !cursorFound {
		a.cursor = ""
		if len(a.tasks) > 0 {
			a.cursor = a.tasks[0].ID
		}
	}
	if initial || a.activeTask() == nil {
		return a.focusTaskList()
	}
	state := a.activeTask()
	for _, item := range a.tasks {
		if item.ID == a.active {
			return a.loadTask(state)
		}
	}
	if state.completed {
		return nil
	}
	a.active = ""
	a.listOnly = true
	return a.focusTaskList()
}

func (a *App) focusTaskList() tea.Cmd {
	if a.cursor != "" {
		return a.focus("task:" + a.cursor)
	}
	return a.focus("new-task")
}

func (a *App) activate(item ctxclient.WorkspaceTaskItem, requested *taskView) tea.Cmd {
	a.blur()
	state := a.states[item.ID]
	if state == nil {
		view := specView
		switch item.Stage {
		case ctxclient.StageImpl:
			view = chatView
		case ctxclient.StageVerify, ctxclient.StageDone:
			view = filesView
		}
		state = &taskState{item: item, view: view, chat: newChat()}
		a.states[item.ID] = state
	}
	if requested != nil {
		state.view = *requested
	}
	a.active, a.cursor, a.listOnly, a.notice = item.ID, item.ID, false, ""
	a.resizeComposer()
	a.rootFocus = viewID(state.view)
	if a.currentPage() == nil {
		a.ensureFocusVisible()
	}
	return a.loadTask(state)
}

type loadedTask struct {
	id         string
	generation uint64
	snapshot   snapshot
}

func (a *App) loadTask(state *taskState) tea.Cmd {
	state.load++
	state.loading = true
	item, generation := state.item, state.load
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(a.ctx, 8*time.Second)
		defer cancel()
		return loadedTask{item.ID, generation, readSnapshot(ctx, item)}
	}
}

func (a *App) receiveTask(msg loadedTask) tea.Cmd {
	s := a.states[msg.id]
	if s == nil || s.load != msg.generation {
		return nil
	}
	s.snapshot, s.loaded, s.loading = msg.snapshot, true, false
	if msg.snapshot.change != nil {
		s.item.DoneTasks = msg.snapshot.change.DoneTasks
		s.item.TotalTasks = msg.snapshot.change.TotalTasks
	}
	return nil
}

func readSnapshot(ctx context.Context, item ctxclient.WorkspaceTaskItem) snapshot {
	dir := item.WorkDir
	files, err := ctxclient.GitStatus(ctx, dir)
	branch, _ := ctxclient.GitCurrentBranch(ctx, dir)
	head, _ := ctxclient.GitHeadSHA(ctx, dir)
	changes, changesErr := ctxclient.ListOpenSpecChanges(dir)
	if errors.Is(changesErr, os.ErrNotExist) {
		changesErr = nil
	}
	session, _ := ctxclient.LoadSessionBinding(dir)
	var change *ctxclient.OpenSpecChangeInfo
	if item.ChangeName != "" {
		for i := range changes {
			if changes[i].Name == item.ChangeName {
				change = &changes[i]
				break
			}
		}
	} else {
		change = ctxclient.ResolveActiveChange(dir, branch, session, changes)
	}
	plan, planErr := harness.LoadChecksPlan(dir)
	if errors.Is(planErr, os.ErrNotExist) {
		planErr = nil
	}
	drifted := session != nil && session.SpecDrifted
	if !drifted {
		if brief, err := os.ReadFile(filepath.Join(dir, ".context", "brief.md")); err == nil {
			drifted = strings.Contains(string(brief), "SPEC DRIFT DETECTED")
		}
	}
	result := snapshot{
		change: change, files: files, plan: plan, session: session, branch: branch, head: head,
		drifted: drifted, err: errors.Join(err, changesErr, planErr),
	}
	if err == nil && head != "" {
		result.fingerprint = snapshotFingerprint(dir, result)
	}
	return result
}

// The verification snapshot follows HEAD, the pinned spec, and the changed
// files (including untracked files). Git status alone cannot detect an edit
// that leaves a file in the same staged or unstaged state.
func snapshotFingerprint(dir string, s snapshot) string {
	hash := sha256.New()
	fmt.Fprintf(hash, "%s\x00%s\x00", s.head, s.branch)
	if s.session != nil {
		fmt.Fprintf(hash, "%s\x00%s\x00", s.session.SpecID, s.session.SpecSHA256)
	}
	if s.plan != nil {
		fmt.Fprintf(hash, "%#v\x00", s.plan)
	}
	for _, file := range s.files {
		fmt.Fprintf(hash, "%s\x00%s\x00%s\x00", file.Code, file.Path, file.OrigPath)
		info, err := os.Lstat(filepath.Join(dir, file.Path))
		if err == nil {
			fmt.Fprintf(hash, "%d\x00%d\x00%d\x00", info.Size(), info.Mode(), info.ModTime().UnixNano())
		}
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func (s *taskState) validChecks() bool {
	return s.checks != nil && s.checks.fingerprint != "" &&
		s.checks.fingerprint == s.snapshot.fingerprint
}

func (s *taskState) next() ctxclient.NextStep {
	var changes []ctxclient.OpenSpecChangeInfo
	if s.snapshot.change != nil {
		changes = append(changes, *s.snapshot.change)
	}
	sess := s.snapshot.session
	if sess == nil && s.item.Phase != "" {
		sess = &harness.SessionBinding{Phase: s.item.Phase}
	}
	return ctxclient.ComputeNextStep(ctxclient.NextStepInput{
		WorktreePath: s.item.WorkDir, Branch: s.snapshot.branch, Session: sess, Changes: changes,
		Drifted: s.snapshot.drifted, GitFiles: s.snapshot.files,
		ChecksPassed: s.validChecks() && s.checks.full && s.checks.passed,
	})
}

func (s *taskState) stage() string {
	if s.completed {
		return "Completed"
	}
	if s.loaded && s.next().ID == ctxclient.NextStepArchiveChange {
		return "Ready to Archive"
	}
	stage := s.item.Stage
	if s.loaded {
		phase := s.item.Phase
		if s.snapshot.session != nil {
			phase = s.snapshot.session.Phase
		}
		stage = ctxclient.ComputeTaskStage(s.item.RepoRole, phase, s.snapshot.change, len(s.snapshot.files), s.validChecks() && s.checks.passed)
	}
	switch stage {
	case ctxclient.StageSpec:
		return "Spec"
	case ctxclient.StageImpl:
		return "Implement"
	case ctxclient.StageVerify, ctxclient.StageDone:
		return "Verify"
	default:
		return "Task"
	}
}

func (a *App) primary(state *taskState) tea.Cmd {
	if !state.loaded || state.loading || state.completed || a.pending[state.item.WorkDir] {
		return nil
	}
	switch state.next().ID {
	case ctxclient.NextStepSyncDrift:
		return a.syncContext(state, "")
	case ctxclient.NextStepStartFeature:
		if state.item.RepoRole != ctxclient.RepoRoleCode {
			return a.scaffoldForm(state)
		}
		return a.newTaskForm()
	case ctxclient.NextStepFixSpec:
		return a.validation(state, false)
	case ctxclient.NextStepWriteSpec, ctxclient.NextStepLaunchAgent:
		return a.viewTask(chatView, "composer")
	case ctxclient.NextStepAdvanceImpl:
		return a.implementation(state)
	case ctxclient.NextStepRunChecks:
		return a.runChecks(state, -1)
	case ctxclient.NextStepCommitChanges:
		return a.commitForm(state)
	case ctxclient.NextStepArchiveChange:
		return a.archiveForm(state)
	}
	return nil
}

func (a *App) refreshWorkspace() tea.Cmd {
	return tea.Batch(a.discover(nil), a.refreshHealth())
}

func (a *App) reload(state *taskState) tea.Cmd {
	if state == nil {
		return nil
	}
	return a.loadTask(state)
}

func (a *App) syncContext(s *taskState, slug string) tea.Cmd {
	if !a.online() {
		a.inform("Context synchronization requires a control-plane connection.")
		return nil
	}
	dir, cl := s.item.WorkDir, a.client
	return a.operate(dir, "Sync context", 20*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
		_, err := ctxclient.SyncWorktreeContext(ctx, cl, dir, slug)
		return func(a *App) tea.Cmd { return a.reload(s) }, err
	})
}

func (a *App) openLocalDocument(root, path string) tea.Cmd {
	return a.loadDocument(path, "markdown", func() (string, error) {
		root, err := os.OpenRoot(root)
		if err != nil {
			return "", err
		}
		defer root.Close()
		file, err := root.Open(filepath.FromSlash(path))
		if err != nil {
			return "", err
		}
		defer file.Close()
		content, err := io.ReadAll(io.LimitReader(file, 512*1024+1))
		if len(content) > 512*1024 {
			content = append(content[:512*1024], []byte("\n\nDocument preview truncated.\n")...)
		}
		return string(content), err
	})
}

func (a *App) openDiff(s *taskState, path string) tea.Cmd {
	dir := s.item.WorkDir
	return a.loadDocument(path, "diff", func() (string, error) {
		ctx, cancel := context.WithTimeout(a.ctx, 8*time.Second)
		defer cancel()
		return ctxclient.GitDiff(ctx, dir, path)
	})
}

func (a *App) validation(s *taskState, all bool) tea.Cmd {
	dir := s.item.WorkDir
	change := s.snapshot.change
	var name string
	if change != nil && !all {
		name = change.Name
	}
	return a.operate("validate:"+s.item.ID, "Validate OpenSpec", 10*time.Second, func(context.Context) (func(*App) tea.Cmd, error) {
		var issues []openspec.Issue
		if name == "" {
			issues = openspec.ValidateAllActive(dir)
		} else {
			issues = openspec.ValidateChange(dir, name)
		}
		return func(a *App) tea.Cmd {
			a.showIssues(s, issues)
			return a.reload(s)
		}, nil
	})
}

func (a *App) showIssues(s *taskState, issues []openspec.Issue) {
	if a.active != s.item.ID || a.currentPage() != nil {
		s.message = fmt.Sprintf("OpenSpec validation found %d issue(s).", len(issues))
		return
	}
	s.view = specView
	if len(issues) == 0 {
		a.inform("OpenSpec validation passed.")
		return
	}
	var actions []control
	for i, issue := range issues {
		actions = append(actions, action(fmt.Sprintf("issue:%d", i), issue.String(), "issues", func() tea.Cmd {
			return a.openLocalDocument(s.item.WorkDir, issue.Path)
		}))
	}
	a.showDocument("OpenSpec validation", "", "", actions...)
}

func (a *App) allLocalSpecs(s *taskState) tea.Cmd {
	root := s.item.WorkDir
	dir := filepath.Join(root, "openspec", "specs")
	entries, err := os.ReadDir(dir)
	if err != nil {
		a.inform(err.Error())
		return nil
	}
	var actions []control
	for _, entry := range entries {
		if entry.IsDir() {
			path := filepath.ToSlash(filepath.Join("openspec", "specs", entry.Name(), "spec.md"))
			actions = append(actions, action(path, entry.Name(), "baseline", func() tea.Cmd {
				return a.openLocalDocument(root, path)
			}))
		}
	}
	a.showDocument("Baseline specs", "", "", actions...)
	return nil
}

func (a *App) toggleItem(s *taskState, index int, expected ctxclient.TaskItem) tea.Cmd {
	change := s.snapshot.change
	path := filepath.Join(change.Dir, "tasks.md")
	return a.operate(s.item.WorkDir, "Update checklist", 10*time.Second, func(context.Context) (func(*App) tea.Cmd, error) {
		items, err := ctxclient.ParseTasksFile(path)
		if err == nil && (index >= len(items) || items[index] != expected) {
			err = errors.New("checklist changed; review the refreshed items")
		}
		if err == nil {
			_, err = ctxclient.ToggleTaskFile(path, index)
		}
		return func(a *App) tea.Cmd { return a.reload(s) }, err
	})
}

func (a *App) addItemForm(s *taskState) tea.Cmd {
	path := filepath.Join(s.snapshot.change.Dir, "tasks.md")
	return a.showForm("Add checklist item", &form{
		fields: []field{textField("Description", "")}, confirm: "Add item",
		submit: func(v []string) tea.Cmd {
			return a.operate(s.item.WorkDir, "Add checklist item", 10*time.Second, func(context.Context) (func(*App) tea.Cmd, error) {
				_, err := ctxclient.AddTaskItem(path, v[0])
				return func(a *App) tea.Cmd { return a.reload(s) }, err
			})
		},
	})
}

func (a *App) commitForm(s *taskState) tea.Cmd {
	dir, branch, head := s.item.WorkDir, s.snapshot.branch, s.snapshot.head
	files := append([]ctxclient.GitFileStatus(nil), s.snapshot.files...)
	if len(files) == 0 {
		a.inform("No changed files to commit.")
		return nil
	}
	return a.showForm("Commit changes", &form{
		fields:  []field{textField("Commit message", ""), selectField("Files", choices("All displayed changes", "Already staged"), "")},
		confirm: "Commit",
		preview: func(v []string) string {
			lines := []string{"Branch: " + branch}
			for _, file := range files {
				if v[1] != "Already staged" || file.Staged {
					lines = append(lines, file.Code+" "+file.Path)
				}
			}
			return strings.Join(lines, "\n")
		},
		submit: func(v []string) tea.Cmd {
			message := strings.TrimSpace(v[0])
			if message == "" {
				a.inform("Enter a commit message.")
				return nil
			}
			return a.operate(dir, "Commit changes", 30*time.Second, func(ctx context.Context) (func(*App) tea.Cmd, error) {
				reload := func(a *App) tea.Cmd { return a.reload(s) }
				current, err := ctxclient.GitStatus(ctx, dir)
				if err != nil {
					return reload, err
				}
				currentBranch, _ := ctxclient.GitCurrentBranch(ctx, dir)
				currentHead, _ := ctxclient.GitHeadSHA(ctx, dir)
				if currentBranch != branch || currentHead != head || !reflect.DeepEqual(files, current) {
					return reload, errors.New("worktree changed; reopen the form to review current files")
				}
				var paths []string
				if v[1] != "Already staged" {
					for _, file := range files {
						if file.OrigPath != "" && file.Unstaged {
							paths = append(paths, file.OrigPath)
						}
						paths = append(paths, file.Path)
					}
				}
				_, err = ctxclient.GitCommit(ctx, dir, false, paths, message)
				return reload, err
			})
		},
	})
}

func (a *App) archiveForm(s *taskState) tea.Cmd {
	change := s.snapshot.change
	if change == nil {
		a.inform("Select a task with an active change.")
		return nil
	}
	dir, name := s.item.WorkDir, change.Name
	return a.confirm("Archive OpenSpec change", "Change: "+name+"\nWorktree: "+dir, "Archive", func() tea.Cmd {
		return a.operate(dir, "Archive OpenSpec change", 25*time.Second, func(context.Context) (func(*App) tea.Cmd, error) {
			_, err := openspec.ArchiveChange(dir, name)
			if err != nil {
				return func(a *App) tea.Cmd { return a.reload(s) }, err
			}
			return func(a *App) tea.Cmd {
				s.completed = true
				return a.discover(nil)
			}, nil
		})
	})
}

func (a *App) mergePreview(s *taskState) tea.Cmd {
	dir := s.item.WorkDir
	return a.loadDocument("Merge preview", "diff", func() (string, error) {
		ctx, cancel := context.WithTimeout(a.ctx, 12*time.Second)
		defer cancel()
		result, err := ctxclient.GitMergeTreeCheck(ctx, dir, "")
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s into %s - clean: %t\n%s", result.HeadRef, result.BaseRef, result.Clean, result.Output), nil
	})
}
