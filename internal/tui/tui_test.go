package tui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func testRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "tester@example.test")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "tester@example.test")
	t.Setenv("SDD_DEFAULT_AGENT", "")
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	git(t, root, "init", "-b", "main")
	write(t, root, "openspec/config.yaml", "schema: spec-driven\n")
	write(t, root, "README.md", "# Test repository\n")
	write(t, root, ".gitignore", ".worktrees/\n")
	write(t, root, ".harness/checks.json", `{"steps":[{"name":"checks","command":["sh","-c","echo check-output; exit 1"]}]}`)
	git(t, root, "add", ".")
	git(t, root, "commit", "-m", "initial")
	return root
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, root, path, text string) {
	t.Helper()
	full := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func create(t *testing.T, repo, name string) *ctxclient.CreateRepoTaskResult {
	t.Helper()
	result, err := ctxclient.CreateRepoTask(context.Background(), nil, ctxclient.CreateRepoTaskOptions{
		Repo: ctxclient.ManagedRepo{Path: repo, Name: "demo", Role: "code"}, Title: name, Why: "Author behavior",
	})
	if err != nil {
		t.Fatal(err)
	}
	write(t, result.ChangeDir, "design.md", "# Design\n\nAuthored behavior.\n")
	return result
}

func model(t *testing.T, cfg Config) *App {
	t.Helper()
	cfg.DisableSSE = true
	app := NewApp(cfg)
	t.Cleanup(app.Close)
	drive(t, app, app.discover(nil), app.refreshHealth())
	return app
}

func drive(t *testing.T, a *App, cmds ...tea.Cmd) {
	t.Helper()
	for _, cmd := range cmds {
		if cmd == nil {
			continue
		}
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			drive(t, a, msg...)
		case discoveredTasks, loadedTask, operationResult, openedDocument, healthResult, remoteResult:
			_, next := a.Update(msg)
			drive(t, a, next)
		}
	}
}

func key(a *App, code rune, mods ...tea.KeyMod) tea.Cmd {
	m := tea.KeyPressMsg{Code: code}
	if len(mods) > 0 {
		m.Mod = mods[0]
	}
	if code >= ' ' && code <= '~' && m.Mod == 0 {
		m.Text = string(code)
	}
	_, cmd := a.Update(m)
	return cmd
}

func commandNamed(t *testing.T, a *App, name string) tea.Cmd {
	t.Helper()
	key(a, 'k', tea.ModCtrl)
	for _, r := range name {
		key(a, r)
	}
	p := a.currentPage()
	if p == nil || p.palette == nil {
		t.Fatal("command palette did not open")
	}
	results := a.matches(p.palette)
	if len(results) != 1 || results[0].label != name {
		t.Fatalf("query %q returned %+v", name, results)
	}
	return key(a, tea.KeyEnter)
}

func activateControl(t *testing.T, a *App, id string) tea.Cmd {
	t.Helper()
	c, ok := a.scene().control(id)
	if !ok || c.run == nil {
		t.Fatalf("control %q unavailable\n%s", id, content(a))
	}
	a.focus(id)
	return key(a, tea.KeyEnter)
}

func content(a *App) string { return ansi.Strip(a.View().Content) }

func assertText(t *testing.T, a *App, texts ...string) {
	t.Helper()
	screen := content(a)
	for _, text := range texts {
		if !strings.Contains(screen, text) {
			t.Fatalf("missing %q in screen:\n%s", text, screen)
		}
	}
}

func TestWorkspaceKeyboardMouseCompactAndOffline(t *testing.T) {
	root := testRepo(t)
	taskA := create(t, root, "Alpha")
	taskB := create(t, root, "Beta")
	a := model(t, Config{RepoDir: taskA.WorkDir})
	active := a.active
	if a.activeTask().item.WorkDir != canonicalPath(taskA.WorkDir) {
		t.Fatal("launch did not open the linked worktree")
	}
	assertText(t, a, "Alpha", "Beta", "Start implementation", "Spec & Tasks", "Offline")
	a.focus("task:" + active)
	key(a, tea.KeyDown)
	if a.active != active || a.cursor == active {
		t.Fatal("arrow changed the active task instead of the cursor")
	}
	drive(t, a, key(a, tea.KeyEnter))
	if a.activeTask().item.WorkDir != canonicalPath(taskB.WorkDir) {
		t.Fatal("Enter did not open the focused task")
	}
	_, hits := a.render(a.scene(), true)
	for _, hit := range hits {
		if hit.id == "task:"+active {
			_, cmd := a.Update(tea.MouseClickMsg{X: hit.x, Y: hit.y, Button: tea.MouseLeft})
			drive(t, a, cmd)
		}
	}
	if a.active != active {
		t.Fatal("mouse did not open the same task as the keyboard")
	}
	a.viewTask(filesView, "view:files")
	a.activeTask().scroll[filesView] = 2
	_, _ = a.Update(tea.WindowSizeMsg{Width: 60, Height: 18})
	if a.wide() || len(a.scene().panes) != 1 {
		t.Fatal("compact layout should contain one pane")
	}
	activateControl(t, a, "tasks")
	drive(t, a, activateControl(t, a, "task:"+active))
	if a.activeTask().view != filesView || a.activeTask().scroll[filesView] != 2 {
		t.Fatal("compact return lost the task view or scroll position")
	}
	_, _ = a.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if !a.wide() || len(a.scene().panes) != 2 {
		t.Fatal("wide layout should contain both panes")
	}
	for i, line := range strings.Split(content(a), "\n") {
		if ansi.StringWidth(line) > 120 || i >= 30 {
			t.Fatalf("frame overflow at line %d: %s", i, line)
		}
	}
	rootApp := model(t, Config{RepoDir: root})
	if !rootApp.listOnly || rootApp.activeTask() != nil {
		t.Fatal("root launch should focus the task list")
	}
	if err := Run(Config{}, nil, nil, false); !errors.Is(err, ErrNoTTY) {
		t.Fatalf("expected guidance for missing TTY, got %v", err)
	}
}

func TestWorkspaceToolbarAndSpecDocuments(t *testing.T) {
	root := testRepo(t)
	task := create(t, root, "Alpha")
	a := model(t, Config{RepoDir: task.WorkDir})
	for _, width := range []int{120, 80, 60} {
		a.Update(tea.WindowSizeMsg{Width: width, Height: 18})
		screen, hits := a.render(a.scene(), false)
		bar := ansi.Strip(strings.SplitN(screen, "\n", 2)[0])
		if !strings.HasPrefix(bar, "ctx  Offline") || !strings.HasSuffix(bar, "[Commands Ctrl+K]") ||
			strings.Contains(bar, "[Tasks]") == a.wide() || ansi.StringWidth(bar) != width {
			t.Fatalf("unexpected toolbar at %d columns: %q", width, bar)
		}
		documents := make(map[int]int)
		for _, hit := range hits {
			switch {
			case hit.id == "commands":
				if hit.x != strings.Index(bar, "[Commands Ctrl+K]") || hit.end != width {
					t.Fatalf("command mouse target does not match label at width %d", width)
				}
			case strings.HasPrefix(hit.id, "document:"):
				documents[hit.y]++
			}
		}
		grouped := false
		for _, count := range documents {
			grouped = grouped || count == 3
		}
		if !grouped {
			t.Fatalf("expected a single row of three core documents at width %d", width)
		}
	}
}

func TestPaletteReturnsToOriginAndFormOwnsText(t *testing.T) {
	root := testRepo(t)
	task := create(t, root, "Alpha")
	a := model(t, Config{RepoDir: task.WorkDir})
	a.viewTask(filesView, "view:files")
	a.activeTask().scroll[filesView] = 2
	drive(t, a, commandNamed(t, a, "Audit"))
	assertText(t, a, "Audit", "requires a control-plane connection")
	key(a, tea.KeyEscape)
	if a.focusID() != "view:files" || a.activeTask().view != filesView || a.activeTask().scroll[filesView] != 2 {
		t.Fatal("back navigation changed the originating view")
	}
	commandNamed(t, a, "New Task")
	for _, r := range "q123w" {
		key(a, r)
	}
	p := a.currentPage()
	if p.form.fields[0].input.Value() != "q123w" {
		t.Fatal("form input was not routed to the text field")
	}
	key(a, tea.KeyEnter)
	if p.focus != "field:1" {
		t.Fatalf("Enter should move between fields, focus %q", p.focus)
	}
	key(a, tea.KeyEscape)
	if a.currentPage() != nil {
		t.Fatal("Escape should dismiss the form")
	}
}

func TestCreateCyrillicTaskAndEditChecklist(t *testing.T) {
	root := testRepo(t)
	a := model(t, Config{RepoDir: root})
	commandNamed(t, a, "New Task")
	f := a.currentPage().form
	if cmd := activateControl(t, a, "submit"); cmd != nil || a.currentPage().form != f {
		t.Fatal("empty task title did not preserve the form")
	}
	assertText(t, a, "Enter a task title")
	f.fields[0].input.SetValue("Проверка задачи")
	f.fields[2].input.SetValue("RISKINT-168")
	assertText(t, a, "Branch: feat/proverka-zadachi")
	drive(t, a, activateControl(t, a, "submit"))
	task := a.activeTask()
	if task == nil || a.currentPage() != nil || task.view != specView ||
		task.item.Branch != "feat/proverka-zadachi" || task.item.TaskKey != "RISKINT-168" {
		t.Fatalf("wrong created task: %+v", task)
	}
	if issues := openspec.ValidateChange(task.item.WorkDir, task.item.ChangeName); len(issues) != 0 {
		t.Fatal(issues)
	}
	activateControl(t, a, "add-item")
	a.currentPage().form.fields[0].input.SetValue("Inspect task workspace")
	drive(t, a, activateControl(t, a, "submit"))
	index := len(task.snapshot.change.Tasks) - 1
	item := task.snapshot.change.Tasks[index]
	drive(t, a, a.toggleItem(task, index, item))
	if !task.snapshot.change.Tasks[index].Checked || task.item.DoneTasks != 1 {
		t.Fatal("checklist mutation did not refresh progress")
	}
	document := "openspec/changes/proverka-zadachi/proposal.md"
	drive(t, a, activateControl(t, a, "document:"+document))
	assertText(t, a, "RISKINT-168")
}

func TestBranchAwareRecommendationAndDelayedResults(t *testing.T) {
	root := testRepo(t)
	taskA := create(t, root, "Alpha")
	taskB := create(t, root, "Beta")
	if _, err := ctxclient.ScaffoldOpenSpecChange(taskA.WorkDir, "other", "other", "Other", "Older task"); err != nil {
		t.Fatal(err)
	}
	binding := taskA.Binding
	binding.SpecSlug, binding.SpecDrifted = "", true
	if err := ctxclient.SaveSessionBinding(taskA.WorkDir, binding); err != nil {
		t.Fatal(err)
	}
	a := model(t, Config{RepoDir: taskA.WorkDir})
	alpha := a.activeTask()
	if alpha.snapshot.change.Name != "alpha" || alpha.next().ID != ctxclient.NextStepSyncDrift {
		t.Fatal("branch lookup or drift priority is wrong")
	}
	late := a.loadTask(alpha)
	other := a.tasks[1]
	if other.WorkDir != canonicalPath(taskB.WorkDir) {
		t.Fatalf("unexpected second task %+v", other)
	}
	drive(t, a, a.activate(other, nil), late)
	if a.activeTask().item.WorkDir != canonicalPath(taskB.WorkDir) || a.activeTask().next().ID != ctxclient.NextStepAdvanceImpl {
		t.Fatal("late Alpha results changed Beta")
	}
	drive(t, a, activateControl(t, a, "primary"))
	s, err := ctxclient.LoadSessionBinding(taskB.WorkDir)
	if err != nil || s.Phase != contracts.PhaseImplement || a.activeTask().view != chatView {
		t.Fatalf("implementation did not advance: %+v, %v", s, err)
	}
}

func TestInvalidSpecAndFailedCheckDetails(t *testing.T) {
	root := testRepo(t)
	result := create(t, root, "Alpha")
	a := model(t, Config{RepoDir: result.WorkDir})
	s := a.activeTask()
	write(t, s.item.WorkDir, "openspec/changes/alpha/specs/alpha/spec.md", "Malformed specification\n")
	drive(t, a, activateControl(t, a, "primary"))
	binding, err := ctxclient.LoadSessionBinding(result.WorkDir)
	if err != nil || binding.Phase != contracts.PhaseSpec {
		t.Fatalf("invalid spec advanced the phase: %+v, %v", binding, err)
	}
	assertText(t, a, "OpenSpec validation")
	drive(t, a, activateControl(t, a, "issue:0"))
	assertText(t, a, "Malformed specification")
	key(a, tea.KeyEscape)
	key(a, tea.KeyEscape)
	write(t, s.item.WorkDir, "имя файла.txt", "untracked preview\n")
	drive(t, a, a.loadTask(s))
	a.viewTask(filesView, "view:files")
	drive(t, a, activateControl(t, a, "file:имя файла.txt"))
	assertText(t, a, "untracked preview")
	key(a, tea.KeyEscape)
	drive(t, a, activateControl(t, a, "run-checks"))
	if s.checks == nil || s.checks.passed || a.focusID() != "result:0" {
		t.Fatalf("failed check not focused: %+v, %s", s.checks, a.focusID())
	}
	activateControl(t, a, "result:0")
	assertText(t, a, "FAIL", "check-output")
}

func TestVerificationAndArchiveAreDistinct(t *testing.T) {
	root := testRepo(t)
	feature := create(t, root, "Finish")
	write(t, feature.ChangeDir, "tasks.md", "# Tasks\n\n- [x] Complete implementation\n")
	write(t, feature.WorkDir, ".harness/checks.json", `{"steps":[{"name":"pass","command":["true"]}]}`)
	phase, err := ctxclient.UpdateWorktreePhase(feature.WorkDir, contracts.PhaseImplement)
	if err != nil || phase.Phase != contracts.PhaseImplement {
		t.Fatalf("set phase: %v", err)
	}
	git(t, feature.WorkDir, "add", ".")
	git(t, feature.WorkDir, "commit", "-m", "implementation")
	a := model(t, Config{RepoDir: feature.WorkDir})
	s := a.activeTask()
	drive(t, a, a.runChecks(s, -1))
	if s.stage() != "Ready to Archive" {
		t.Fatalf("expected ready to archive, got %q", s.stage())
	}
	activateControl(t, a, "primary")
	assertText(t, a, "Change: finish", "Worktree:")
	drive(t, a, activateControl(t, a, "submit"))
	if !s.completed || s.stage() != "Completed" || a.activeTask() != s {
		t.Fatal("successful archive did not mark the originating task complete")
	}
}

func TestAnalyticsTaskTransitionsIntoCode(t *testing.T) {
	code, analytics := testRepo(t), testRepo(t)
	source := ctxclient.ManagedRepo{Path: analytics, Name: "analysis", Role: "analytics"}
	result, err := ctxclient.CreateRepoTask(context.Background(), nil, ctxclient.CreateRepoTaskOptions{
		Repo: source, Title: "Model sync", TaskKey: "TRACK-1", Why: "Document the change",
	})
	if err != nil {
		t.Fatal(err)
	}
	write(t, result.ChangeDir, "design.md", "# Design\n\nAuthor design.\n")
	a := model(t, Config{RepoDir: code, ManagedRepos: []ctxclient.ManagedRepo{source}})
	for _, item := range a.tasks {
		if item.ChangeName == result.Slug {
			drive(t, a, a.activate(item, nil))
			break
		}
	}
	if a.activeTask() == nil || a.activeTask().item.WorkDir != canonicalPath(analytics) {
		t.Fatal("analytics task was not discovered")
	}
	activateControl(t, a, "primary")
	assertText(t, a, "Start implementation", "Destination:")
	drive(t, a, activateControl(t, a, "submit"))
	impl := a.activeTask()
	if impl.item.WorkDir == canonicalPath(analytics) || impl.view != chatView {
		t.Fatalf("did not open the code worktree: %+v", impl.item)
	}
	binding, err := ctxclient.LoadSessionBinding(impl.item.WorkDir)
	if err != nil || binding.TaskKey != "TRACK-1" || binding.TaskRepoRole != "analytics" || binding.Phase != contracts.PhaseImplement {
		t.Fatalf("lost task linkage: %+v, %v", binding, err)
	}
	materials, err := os.ReadDir(filepath.Join(impl.item.WorkDir, ".context", "materials"))
	if err != nil || len(materials) == 0 {
		t.Fatalf("task documentation was not materialized: %v", err)
	}
}

func TestChatStreamsAcrossTasksAndCanCancelStartup(t *testing.T) {
	root := testRepo(t)
	alpha, beta := create(t, root, "Alpha"), create(t, root, "Beta")
	events := make(chan ctxclient.AgentStreamEvent, 4)
	started := make(chan context.Context, 2)
	opts := make(chan ctxclient.AgentTurnOptions, 2)
	a := model(t, Config{
		RepoDir: alpha.WorkDir, DefaultAgent: "codex",
		StartAgentTurn: func(ctx context.Context, opt ctxclient.AgentTurnOptions) (*ctxclient.AgentTurnStream, error) {
			opts <- opt
			started <- ctx
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return &ctxclient.AgentTurnStream{Events: events}, nil
		},
	})
	task := a.activeTask()
	a.viewTask(chatView, "composer")
	task.chat.composer.SetValue("Review the spec")
	cmd := a.sendPrompt(task)
	if a.focusID() != "stop-turn" {
		t.Fatal("cancellation was unavailable during startup")
	}
	_, wait := a.Update(cmd())
	options := <-opts
	<-started
	if options.WorkDir != canonicalPath(alpha.WorkDir) || options.Agent != "codex" || options.Prompt != "Review the spec" {
		t.Fatalf("incorrect agent options: %+v", options)
	}
	for _, item := range a.tasks {
		if item.WorkDir == canonicalPath(beta.WorkDir) {
			drive(t, a, a.activate(item, nil))
			break
		}
	}
	events <- ctxclient.AgentStreamEvent{Kind: ctxclient.AgentEventAssistantDelta, Text: "Answer in Alpha", ConversationID: "conv"}
	_, wait = a.Update(wait())
	if len(a.activeTask().chat.entries) != 0 {
		t.Fatal("agent output landed in a different task")
	}
	events <- ctxclient.AgentStreamEvent{Kind: ctxclient.AgentEventDone}
	_, done := a.Update(wait())
	drive(t, a, done)
	if task.chat.turn != nil || task.chat.conversations["codex"] != "conv" ||
		!strings.Contains(task.chat.entries[1].text, "Answer in Alpha") {
		t.Fatalf("lost streamed output: %+v", task.chat)
	}
	drive(t, a, a.activate(task.item, nil))
	task.chat.composer.SetValue("Send again")
	cmd = a.sendPrompt(task)
	a.stopTurn(task)
	message := cmd()
	if (<-started).Err() == nil || (<-opts).ConversationID != "conv" {
		t.Fatal("startup cancellation or same-agent resume failed")
	}
	_, done = a.Update(message)
	drive(t, a, done)
	if task.chat.turn != nil || task.chat.status != "Turn stopped" || task.chat.composer.Value() != "Send again" {
		t.Fatal("startup cancellation lost state")
	}
}

func TestChatResumesOnlyAnOwnedConversation(t *testing.T) {
	root := testRepo(t)
	feature := create(t, root, "Alpha")
	a := model(t, Config{RepoDir: feature.WorkDir, DefaultAgent: "agy"})
	s := a.activeTask()
	b := feature.Binding
	b.AgentConversationID = "known-id"
	b.AgentConversationOwner = s.item.ID + "::agy"
	if err := ctxclient.SaveSessionBinding(feature.WorkDir, b); err != nil {
		t.Fatal(err)
	}
	var observed ctxclient.AgentTurnOptions
	a.cfg.StartAgentTurn = func(_ context.Context, opts ctxclient.AgentTurnOptions) (*ctxclient.AgentTurnStream, error) {
		observed = opts
		return nil, errors.New("test startup stopped")
	}
	a.viewTask(chatView, "composer")
	s.chat.composer.SetValue("Continue")
	_, cmd := a.Update(a.sendPrompt(s)())
	drive(t, a, cmd)
	if observed.ConversationID != "known-id" {
		t.Fatal("matching conversation was not resumed")
	}
	a.cfg.DefaultAgent = "codex"
	_, cmd = a.Update(a.sendPrompt(s)())
	drive(t, a, cmd)
	if observed.ConversationID != "" {
		t.Fatal("different agent inherited the prior conversation")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func reply(req *http.Request, code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}
}

func TestGovernanceExactHashConflictAndRoles(t *testing.T) {
	root := testRepo(t)
	hash := strings.Repeat("a", 64)
	var role = "admin"
	var approvals int
	cl := ctxclient.New("http://control-plane.test", "bearer-token")
	cl.HTTP.Transport = transport(func(req *http.Request) (*http.Response, error) {
		path := req.URL.Path
		switch path {
		case "/health":
			return reply(req, 200, `{"status":"ok","postgres_ok":true,"openviking_ok":true}`), nil
		case "/api/v1/me":
			return reply(req, 200, `{"id":"actor","role":"`+role+`"}`), nil
		case "/api/v1/specs":
			return reply(req, 200, `{"specs":[{"slug":"demo","title":"Demo","status":"draft","revision":3}]}`), nil
		case "/api/v1/specs/demo":
			return reply(req, 200, `{"slug":"demo","title":"Demo","status":"draft","revision":3,"current_sha256":"`+hash+`"}`), nil
		case "/api/v1/specs/demo/approve":
			var body struct {
				Hash string `json:"expected_sha256"`
				Rev  int    `json:"expected_revision"`
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Hash != hash || body.Rev != 3 {
				t.Fatalf("wrong confirmation payload: %+v, %v", body, err)
			}
			approvals++
			return reply(req, http.StatusConflict, `{"detail":"stale revision"}`), nil
		default:
			return nil, errors.New("unexpected request " + path)
		}
	})
	a := model(t, Config{RepoDir: root, Client: cl})
	drive(t, a, commandNamed(t, a, "Remote Specs"))
	drive(t, a, activateControl(t, a, "spec:demo"))
	activateControl(t, a, "approve")
	assertText(t, a, hash, "Revision: 3")
	drive(t, a, activateControl(t, a, "submit"))
	if approvals != 1 || a.currentPage().section != specsSection {
		t.Fatal("conflict did not return to a fresh record list")
	}
	assertText(t, a, "review it again")
	role = "member"
	drive(t, a, a.refreshHealth(), activateControl(t, a, "spec:demo"))
	if _, ok := a.scene().control("approve"); ok || approvals != 1 {
		t.Fatal("member can access spec approval")
	}
	if strings.Contains(content(a), cl.Token) {
		t.Fatal("bearer token is visible")
	}
}

func TestProposalDraftSurvivesSecretScan(t *testing.T) {
	root := testRepo(t)
	cl := ctxclient.New("http://control-plane.test", "bearer-token")
	cl.HTTP.Transport = transport(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Path == "/health":
			return reply(req, 200, `{"postgres_ok":true,"openviking_ok":true}`), nil
		case req.URL.Path == "/api/v1/me":
			return reply(req, 200, `{"id":"member","role":"member"}`), nil
		case req.Method == http.MethodGet:
			return reply(req, 200, `{"proposals":[]}`), nil
		default:
			return reply(req, 422, `{"detail":"secret: bearer-token"}`), nil
		}
	})
	a := model(t, Config{RepoDir: root, Client: cl})
	drive(t, a, commandNamed(t, a, "Proposals"))
	activateControl(t, a, "new-proposal")
	f := a.currentPage().form
	f.fields[1].input.SetValue("Review this note")
	f.fields[2].area.SetValue("Draft paragraph")
	drive(t, a, activateControl(t, a, "submit"))
	if a.currentPage().form != f || f.fields[2].value() != "Draft paragraph" || f.pending {
		t.Fatal("proposal rejection lost the draft")
	}
	assertText(t, a, "HTTP 422")
	if strings.Contains(content(a), cl.Token) {
		t.Fatal("bearer token is visible")
	}
}

func TestEventRefreshLeavesTaskFocusAndDeduplicates(t *testing.T) {
	root := testRepo(t)
	feature := create(t, root, "Events")
	a := model(t, Config{RepoDir: feature.WorkDir})
	a.health = &ctxclient.HealthStatus{}
	a.client = ctxclient.New("http://control-plane.test", "")
	s := a.remoteStateFor(specsSection)
	s.loaded = true
	focus := a.focusID()
	ev := contracts.Event{Seq: 11, Kind: "spec.updated", Summary: "Change applied", CreatedAt: time.Now()}
	a.receiveEvent(eventUpdate{event: &ev})
	a.receiveEvent(eventUpdate{event: &ev})
	if a.focusID() != focus || a.currentPage() != nil || s.gen != 1 {
		t.Fatal("event moved task focus or refreshed a duplicate")
	}
	a.showSection(eventsSection)
	assertText(t, a, "Change applied")
}

func TestSaveDefaultAgentWithoutSecrets(t *testing.T) {
	root := testRepo(t)
	feature := create(t, root, "Preferences")
	var observed ctxclient.AgentTurnOptions
	a := model(t, Config{
		RepoDir: feature.WorkDir, Token: "token-that-must-not-be-saved",
		StartAgentTurn: func(_ context.Context, opts ctxclient.AgentTurnOptions) (*ctxclient.AgentTurnStream, error) {
			observed = opts
			return nil, errors.New("test startup stopped")
		},
	})
	commandNamed(t, a, "Default Agent")
	f := a.currentPage().form
	f.fields[0].index = 2
	drive(t, a, activateControl(t, a, "submit"))
	prefs, err := ctxclient.LoadUserConfig()
	if err != nil || prefs.DefaultAgent != "pigo" || a.cfg.DefaultAgent != "pigo" {
		t.Fatalf("default agent was not saved: %+v, %v", prefs, err)
	}
	raw, err := os.ReadFile(os.Getenv("SDD_CONFIG_PATH"))
	if err != nil || strings.Contains(string(raw), a.cfg.Token) {
		t.Fatal("non-secret preferences include a bearer token")
	}
	a.viewTask(chatView, "composer")
	a.activeTask().chat.composer.SetValue("Use saved preferences")
	_, refresh := a.Update(a.sendPrompt(a.activeTask())())
	drive(t, a, refresh)
	if observed.Agent != "pigo" || observed.WorkDir != canonicalPath(feature.WorkDir) {
		t.Fatal("chat did not use the saved agent in the correct worktree")
	}
}

func TestWorktreeRemovalProtectsMainAndRequiresConfirmation(t *testing.T) {
	root := testRepo(t)
	feature := create(t, root, "Unneeded")
	a := model(t, Config{RepoDir: feature.WorkDir})
	drive(t, a, commandNamed(t, a, "Worktrees"))
	activateControl(t, a, "worktree:"+canonicalPath(root))
	if _, ok := a.scene().control("remove"); ok {
		t.Fatal("main worktree exposes removal")
	}
	key(a, tea.KeyEscape)
	activateControl(t, a, "worktree:"+canonicalPath(feature.WorkDir))
	drive(t, a, activateControl(t, a, "remove"))
	assertText(t, a, "uncommitted file(s) will be removed")
	write(t, feature.WorkDir, "new-after-confirmation.txt", "a new uncommitted file")
	drive(t, a, activateControl(t, a, "submit"))
	assertText(t, a, "worktree changed")
	key(a, tea.KeyEscape)
	drive(t, a, activateControl(t, a, "remove"))
	drive(t, a, activateControl(t, a, "submit"))
	if _, err := os.Stat(feature.WorkDir); !os.IsNotExist(err) {
		t.Fatal("confirmed linked worktree was not removed")
	}
}

func TestGitStatusAndConfirmationUseLiteralPaths(t *testing.T) {
	root := testRepo(t)
	feature := create(t, root, "Literal")
	write(t, feature.WorkDir, "a -> b.txt", "content")
	write(t, feature.WorkDir, "тест.txt", "content")
	a := model(t, Config{RepoDir: feature.WorkDir})
	s := a.activeTask()
	drive(t, a, commandNamed(t, a, "Commit Changes"))
	assertText(t, a, "a -> b.txt", "тест.txt")
	a.currentPage().form.fields[0].input.SetValue("Commit reviewed files")
	commit := activateControl(t, a, "submit")
	if next := key(a, tea.KeyEnter); next != nil {
		t.Fatal("pending commit accepted a duplicate submission")
	}
	drive(t, a, commit)
	if len(s.snapshot.files) != 0 || !strings.Contains(git(t, feature.WorkDir, "log", "-1", "--format=%s"), "Commit reviewed files") {
		t.Fatal("commit did not use the literal displayed files")
	}
}

func TestReadLegacySessionAndRewritesWithoutLosingTaskMetadata(t *testing.T) {
	root := testRepo(t)
	b := harness.SessionBinding{TaskKey: "TRACK-1", AgentConversationID: "legacy-id", Phase: contracts.PhaseSpec}
	if err := ctxclient.SaveSessionBinding(root, b); err != nil {
		t.Fatal(err)
	}
	if err := ctxclient.PersistAgentConversationID(root, "refreshed-id"); err != nil {
		t.Fatal(err)
	}
	loaded, err := ctxclient.LoadSessionBinding(root)
	if err != nil || loaded.TaskKey != "TRACK-1" || loaded.AgentConversationOwner != "" || loaded.AgentConversationID != "refreshed-id" {
		t.Fatalf("legacy session no longer readable: %+v, %v", loaded, err)
	}
}

func TestQuickSwitcherAndLaunchFromSubdirectory(t *testing.T) {
	root := testRepo(t)
	alpha, beta := create(t, root, "Alpha"), create(t, root, "Beta")
	inside := filepath.Join(alpha.WorkDir, "openspec", "changes", alpha.Slug)
	a := model(t, Config{RepoDir: inside})
	if a.activeTask() == nil || a.activeTask().item.WorkDir != canonicalPath(alpha.WorkDir) {
		t.Fatal("launch from a subdirectory did not resolve its worktree")
	}
	drive(t, a, commandNamed(t, a, "Audit"))
	drive(t, a, commandNamed(t, a, "Switch Worktree"))
	key(a, tea.KeyDown)
	drive(t, a, key(a, tea.KeyEnter))
	if a.currentPage() != nil || a.activeTask().item.WorkDir != canonicalPath(beta.WorkDir) ||
		a.activeTask().snapshot.plan == nil || a.activeTask().snapshot.change.Name != "beta" {
		t.Fatal("switching worktree did not open a refreshed task")
	}
}

func TestStreamingCancellationKeepsReceivedOutput(t *testing.T) {
	root := testRepo(t)
	feature := create(t, root, "Alpha")
	events := make(chan ctxclient.AgentStreamEvent, 2)
	var cancelled bool
	app := model(t, Config{RepoDir: feature.WorkDir, StartAgentTurn: func(_ context.Context, _ ctxclient.AgentTurnOptions) (*ctxclient.AgentTurnStream, error) {
		return &ctxclient.AgentTurnStream{Events: events, Cancel: func() { cancelled = true }}, nil
	}})
	task := app.activeTask()
	app.viewTask(chatView, "composer")
	task.chat.composer.SetValue("Describe the proposed change")
	_, next := app.Update(activateControl(t, app, "send")())
	events <- ctxclient.AgentStreamEvent{Kind: ctxclient.AgentEventAssistantDelta, Text: "Partial response"}
	_, next = app.Update(next())
	activateControl(t, app, "stop-turn")
	if !cancelled {
		t.Fatal("Stop did not request cancellation of the streaming process")
	}
	close(events)
	_, done := app.Update(next())
	drive(t, app, done)
	assertText(t, app, "Partial response", "Turn stopped")
	if task.chat.turn != nil {
		t.Fatal("turn was still active after cancellation and cleanup")
	}
}

func TestExternalAgentUsesExplicitTerminalHandoff(t *testing.T) {
	root := testRepo(t)
	feature := create(t, root, "Alpha")
	bin := filepath.Join(t.TempDir(), "agy")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	handoffs := 0
	a := model(t, Config{
		RepoDir: feature.WorkDir, DefaultAgent: "agy", NoAutoDaemon: true, HookBin: "/bin/true",
		ExecProcess: func(cmd *exec.Cmd, done tea.ExecCallback) tea.Cmd {
			if cmd.Dir != canonicalPath(feature.WorkDir) || cmd.Path != bin {
				t.Fatalf("wrong terminal handoff: %+v", cmd)
			}
			handoffs++
			return func() tea.Msg { return done(nil) }
		},
	})
	if handoffs != 0 {
		t.Fatal("workspace startup launched a terminal agent")
	}
	cmd := commandNamed(t, a, "Open External Agent Terminal")
	_, done := a.Update(cmd())
	drive(t, a, done)
	if handoffs != 1 || a.pending[canonicalPath(feature.WorkDir)] {
		t.Fatal("hand-off did not resume and reload the task")
	}
	if ignored := git(t, feature.WorkDir, "check-ignore", ".agents/hooks.json"); ignored != ".agents/hooks.json" {
		t.Fatalf("hook config is not excluded: %q", ignored)
	}
}

func TestSSEReplayWithoutSocket(t *testing.T) {
	root := testRepo(t)
	client := ctxclient.New("http://control-plane.test", "")
	headers := make(chan string, 8)
	client.HTTP.Transport = transport(func(req *http.Request) (*http.Response, error) {
		last := req.Header.Get("Last-Event-ID")
		headers <- last
		data := "data: {\"seq\":10,\"kind\":\"spec.updated\",\"summary\":\"First\"}\n\n"
		if last == "10" {
			data += "data: {\"seq\":11,\"kind\":\"context.updated\",\"summary\":\"Replay\"}\n\n"
		}
		response := reply(req, 200, data)
		response.Header.Set("Content-Type", "text/event-stream")
		return response, nil
	})
	a := NewApp(Config{RepoDir: root, Client: client})
	t.Cleanup(a.Close)
	a.startEvents()
	deadline := time.After(5 * time.Second)
	for a.lastEvent < 11 {
		select {
		case msg, open := <-a.sse:
			if !open {
				t.Fatal("SSE stopped before replay")
			}
			a.Update(msg)
		case <-deadline:
			t.Fatal("timed out waiting for replay")
		}
	}
	a.Close()
	if first, reconnect := <-headers, <-headers; first != "" || reconnect != "10" {
		t.Fatalf("wrong replay headers: %q then %q", first, reconnect)
	}
	a.showSection(eventsSection)
	assertText(t, a, "First", "Replay")
	if strings.Count(content(a), "First") != 1 {
		t.Fatal("replayed event appeared twice")
	}
}

func TestMemberSubmitsAndAdminApprovesReviewedProposal(t *testing.T) {
	root := testRepo(t)
	hash := strings.Repeat("b", 64)
	role, record := "member", ""
	cl := ctxclient.New("http://control-plane.test", "bearer-token")
	cl.HTTP.Transport = transport(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Path == "/health":
			return reply(req, 200, `{"postgres_ok":true,"openviking_ok":true}`), nil
		case req.URL.Path == "/api/v1/me":
			return reply(req, 200, `{"id":"actor","role":"`+role+`"}`), nil
		case req.URL.Path == "/api/v1/proposals" && req.Method == http.MethodGet:
			return reply(req, 200, `{"proposals":[`+record+`]}`), nil
		case req.URL.Path == "/api/v1/proposals" && req.Method == http.MethodPost:
			var draft ctxclient.CreateProposalRequest
			if err := json.NewDecoder(req.Body).Decode(&draft); err != nil || draft.Title != "Review note" || draft.Body != "A proposed change" {
				t.Fatalf("unexpected proposal draft: %+v, %v", draft, err)
			}
			record = `{"id":"note","title":"Review note","status":"pending","blob_sha256":"` + hash + `"}`
			return reply(req, 201, record), nil
		case req.URL.Path == "/api/v1/proposals/note/approve":
			var body map[string]string
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body["expected_sha256"] != hash {
				t.Fatalf("unexpected approval: %v, %v", body, err)
			}
			record = strings.ReplaceAll(record, "pending", "approved")
			return reply(req, 200, record), nil
		default:
			return nil, errors.New("unexpected request " + req.URL.Path)
		}
	})
	a := model(t, Config{RepoDir: root, Client: cl})
	drive(t, a, commandNamed(t, a, "Proposals"))
	activateControl(t, a, "new-proposal")
	f := a.currentPage().form
	f.fields[1].input.SetValue("Review note")
	f.fields[2].area.SetValue("A proposed change")
	drive(t, a, activateControl(t, a, "submit"))
	assertText(t, a, "Review note")
	role = "admin"
	drive(t, a, a.refreshHealth())
	activateControl(t, a, "proposal:note")
	activateControl(t, a, "approve")
	assertText(t, a, hash)
	drive(t, a, activateControl(t, a, "submit"))
	assertText(t, a, "approved")
}
