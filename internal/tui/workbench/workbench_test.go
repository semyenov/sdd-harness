package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := CanonicalPath(t.TempDir())
	runGitTest(t, dir, "init", "-b", "main")
	runGitTest(t, dir, "config", "user.email", "test@example.com")
	runGitTest(t, dir, "config", "user.name", "Test User")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "add", ".")
	runGitTest(t, dir, "commit", "-m", "initial")
	return dir
}

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func createTestTask(t *testing.T, repoDir, title string) *ctxclient.CreateRepoTaskResult {
	t.Helper()
	res, err := ctxclient.CreateRepoTask(context.Background(), nil, ctxclient.CreateRepoTaskOptions{
		Repo:  ctxclient.ManagedRepo{Path: repoDir, Name: filepath.Base(repoDir), Role: ctxclient.RepoRoleCode},
		Title: title,
		Actor: "dev",
	})
	if err != nil {
		t.Fatalf("CreateRepoTask(%q): %v", title, err)
	}
	res.WorkDir = CanonicalPath(res.WorkDir)
	return res
}

func drainCmd(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	queue := []tea.Cmd{cmd}
	steps := 0
	for len(queue) > 0 && steps < 40 {
		cur := queue[0]
		queue = queue[1:]
		if cur == nil {
			continue
		}
		steps++
		msg := cur()
		if msg == nil {
			continue
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		_, next := m.Update(msg)
		if next != nil {
			queue = append(queue, next)
		}
	}
}

func pressKey(t *testing.T, m *Model, k tea.KeyPressMsg) {
	t.Helper()
	_, cmd := m.Update(k)
	drainCmd(t, m, cmd)
}

func strippedView(m *Model) string {
	screen, _ := m.RenderScreen()
	return ansi.Strip(screen)
}

func writeChecksPlan(t *testing.T, workDir string, steps []contracts.CheckStep) {
	t.Helper()
	harnessDir := filepath.Join(workDir, ".harness")
	if err := os.MkdirAll(harnessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(contracts.ChecksPlan{Steps: steps}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(harnessDir, "checks.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunRequiresTTYUnlessHeadless(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	if err := Run(Config{RepoDir: t.TempDir(), DisableSSE: true}, r, w, false); !errors.Is(err, ErrNoTTY) {
		t.Fatalf("expected ErrNoTTY on non-TTY pipe, got %v", err)
	}
}

func TestHomePreviewVsEnterAndTaskFollowThroughWithLateChecksAndTeamSystem(t *testing.T) {
	repo := initTestRepo(t)
	taskA := createTestTask(t, repo, "Alpha Task")
	taskB := createTestTask(t, repo, "Beta Task")

	writeChecksPlan(t, taskA.WorkDir, []contracts.CheckStep{
		{Name: "pass-step", Command: []string{"true"}},
	})

	m := New(Config{
		RepoDir:      repo,
		DisableSSE:   true,
		NoAutoDaemon: true,
	})
	defer m.Close()
	drainCmd(t, m, m.discover(nil))

	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("expected ScreenHome, got %s", m.CurrentScreen())
	}
	if len(m.tasks) < 2 {
		t.Fatalf("expected at least 2 tasks, got %d", len(m.tasks))
	}

	// Moving focus on Home previews without opening ScreenTask.
	firstPreview := m.previewTaskID
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("moving focus on Home should only preview, got screen %s", m.CurrentScreen())
	}
	if m.previewTaskID == firstPreview {
		t.Fatalf("expected previewTaskID to move to another task")
	}

	// Find taskA and open it explicitly with Enter.
	var taskAID string
	for _, it := range m.tasks {
		if it.WorkDir == taskA.WorkDir {
			taskAID = it.ID
		}
	}
	if taskAID == "" {
		t.Fatalf("taskA not discovered")
	}
	m.top().FocusID = "task:" + taskAID
	m.previewTaskID = taskAID
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.CurrentScreen() != ScreenTask {
		t.Fatalf("expected ScreenTask after Enter, got %s", m.CurrentScreen())
	}

	originA, ok := m.ActiveTaskOrigin()
	if !ok || originA.WorkDir != taskA.WorkDir {
		t.Fatalf("unexpected active origin: %+v", originA)
	}
	// Verify pipeline and no embedded chat anywhere in the view.
	v := strippedView(m)
	if !strings.Contains(v, "[Spec] -> Approve -> Implement -> Verify -> Review -> Archive") {
		t.Fatalf("expected 6-step pipeline in task detail:\n%s", v)
	}
	if strings.Contains(strings.ToLower(v), "message the agent") || strings.Contains(v, "[Send]") {
		t.Fatalf("rebuilt Go workbench must not contain embedded chat composer:\n%s", v)
	}

	// Reach Team and System without altering task binding; Esc restores originating focus.
	m.top().FocusID = "tab:spec"
	drainCmd(t, m, m.openTeam(TeamSpecs))
	if m.CurrentScreen() != ScreenTeam {
		t.Fatalf("expected ScreenTeam")
	}
	if !strings.Contains(strippedView(m), "[OFFLINE]") {
		t.Fatalf("expected explicit offline reason on Team screen")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.CurrentScreen() != ScreenTask || m.top().FocusID != "tab:spec" {
		t.Fatalf("Back did not restore originating task focus: screen=%s focus=%s", m.CurrentScreen(), m.top().FocusID)
	}

	drainCmd(t, m, m.openSystem(SystemWorktrees))
	if m.CurrentScreen() != ScreenSystem {
		t.Fatalf("expected ScreenSystem")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.CurrentScreen() != ScreenTask {
		t.Fatalf("expected return to ScreenTask from System")
	}

	// Start checks for taskA, navigate Back to Home and focus taskB BEFORE checks complete.
	checkCmd := m.runChecks(originA, -1)
	if checkCmd == nil {
		t.Fatalf("expected non-nil check command for taskA")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("expected ScreenHome after Back")
	}
	for _, it := range m.tasks {
		if it.WorkDir == taskB.WorkDir {
			m.previewTaskID = it.ID
			m.top().FocusID = "task:" + it.ID
		}
	}

	// Deliver delayed check completion now.
	drainCmd(t, m, checkCmd)

	entryA := m.entries[taskAID]
	if entryA.Checks == nil || !entryA.Checks.Passed {
		t.Fatalf("expected late checks result to attach to originating taskA, got %+v", entryA.Checks)
	}
	for _, it := range m.tasks {
		if it.WorkDir == taskB.WorkDir {
			if m.entries[it.ID].Checks != nil {
				t.Fatalf("late checks from taskA leaked into taskB")
			}
		}
	}
}

func TestPreflightBlocksUnsafeDiscoveryFallbackMissingBinAndPigoCallbacks(t *testing.T) {
	repo := initTestRepo(t)
	task := createTestTask(t, repo, "Safe Handoff")
	origin := TaskOrigin{
		TaskID:     task.WorkDir + "::" + task.Slug,
		RepoPath:   repo,
		RepoName:   filepath.Base(repo),
		RepoRole:   ctxclient.RepoRoleCode,
		WorkDir:    task.WorkDir,
		ChangeName: task.Slug,
		Branch:     task.Branch,
	}

	// 1. Missing session.json (discovery-only fallback) MUST block handoff.
	_ = os.Remove(filepath.Join(task.WorkDir, ".context", "session.json"))
	fakeLookPath := func(name string) (string, error) {
		switch name {
		case "codex":
			return "/usr/local/bin/codex", nil
		case "pi-go":
			return "/usr/local/bin/pi-go", nil
		default:
			return "", exec.ErrNotFound
		}
	}
	rep := PreflightLocalClients(origin, PreflightOptions{
		RequireContextCallbacks: true,
		LookPath:                fakeLookPath,
	})
	if rep.SessionOK {
		t.Fatalf("expected missing session.json to block launch")
	}
	for _, c := range rep.Clients {
		if c.Eligible {
			t.Fatalf("client %s should not be eligible without explicit session binding", c.Client)
		}
	}

	// 2. Ambiguous / mismatched spec_slug in session.json MUST block launch.
	if err := ctxclient.SaveSessionBinding(task.WorkDir, harness.SessionBinding{
		SessionID:    "sess-1",
		WorktreeRoot: task.WorkDir,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "different-change",
	}); err != nil {
		t.Fatal(err)
	}
	rep = PreflightLocalClients(origin, PreflightOptions{
		RequireContextCallbacks: true,
		LookPath:                fakeLookPath,
	})
	if rep.SessionOK || !strings.Contains(rep.SessionReason, "different-change") {
		t.Fatalf("expected mismatched spec_slug to block launch, got: %+v", rep)
	}

	// 3. Valid explicit binding + fresh brief:
	//    - codex installed + verified callbacks => Eligible
	//    - agy missing binary => NOT eligible (missing binary reason)
	//    - pigo installed => NOT eligible (lacks verified SessionStart/BeforeTurn callbacks!)
	if err := ctxclient.SaveSessionBinding(task.WorkDir, harness.SessionBinding{
		SessionID:              "sess-1",
		WorktreeRoot:           task.WorkDir,
		Phase:                  contracts.PhaseImplement,
		SpecSlug:               task.Slug,
		AgentConversationID:    "legacy-secret-ref",
		AgentConversationOwner: "", // ownerless legacy reference must remain untouched
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(task.WorkDir, ".context", "brief.md"), []byte("# Brief\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rep = PreflightLocalClients(origin, PreflightOptions{
		RequireContextCallbacks: true,
		LookPath:                fakeLookPath,
	})
	if !rep.SessionOK || !rep.ContextFresh {
		t.Fatalf("expected valid session and fresh context, got %+v", rep)
	}
	byClient := make(map[string]ClientStatus)
	for _, c := range rep.Clients {
		byClient[c.Client] = c
	}
	if !byClient["codex"].Eligible {
		t.Fatalf("expected codex to be eligible: %+v", byClient["codex"])
	}
	if byClient["agy"].Eligible || byClient["agy"].Installed {
		t.Fatalf("expected missing agy binary to be blocked: %+v", byClient["agy"])
	}
	if byClient["pigo"].Eligible || !strings.Contains(byClient["pigo"].Reason, "SessionStart") {
		t.Fatalf("expected pigo to be blocked due to missing SessionStart/BeforeTurn callbacks: %+v", byClient["pigo"])
	}

	// Verify ownerless legacy reference in .context/session.json was NEVER altered or deleted.
	sessAfter, err := ctxclient.LoadSessionBinding(task.WorkDir)
	if err != nil || sessAfter.AgentConversationID != "legacy-secret-ref" || sessAfter.AgentConversationOwner != "" {
		t.Fatalf("legacy session reference was modified: %+v err=%v", sessAfter, err)
	}
}

func TestLocalClientHandoffTerminalRestoreAndOriginRefreshOnExitAndFailure(t *testing.T) {
	repo := initTestRepo(t)
	taskA := createTestTask(t, repo, "Handoff A")
	taskB := createTestTask(t, repo, "Handoff B")

	// Prepare explicit session binding + fresh brief + legacy ownerless ref on taskA.
	if err := ctxclient.SaveSessionBinding(taskA.WorkDir, harness.SessionBinding{
		SessionID:              "sess-a",
		WorktreeRoot:           taskA.WorkDir,
		Phase:                  contracts.PhaseImplement,
		SpecSlug:               taskA.Slug,
		AgentConversationID:    "keep-me-intact",
		AgentConversationOwner: "",
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taskA.WorkDir, ".context", "brief.md"), []byte("# Brief A\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var execCalls atomic.Int32
	var execExitErr error
	var lastCmdDir string
	var lastCmdArgs []string

	m := New(Config{
		RepoDir:      repo,
		DisableSSE:   true,
		NoAutoDaemon: true,
		LookPath: func(name string) (string, error) {
			if name == "codex" {
				return "/fake/bin/codex", nil
			}
			return "", exec.ErrNotFound
		},
		BuildCommand: func(opts ctxclient.AgentLaunchOptions) (*exec.Cmd, error) {
			cmd := exec.Command("/fake/bin/" + opts.Agent)
			cmd.Dir = opts.WorkDir
			return cmd, nil
		},
		ExecProcess: func(cmd *exec.Cmd, cb tea.ExecCallback) tea.Cmd {
			execCalls.Add(1)
			lastCmdDir = cmd.Dir
			lastCmdArgs = append([]string(nil), cmd.Args...)
			return func() tea.Msg { return cb(execExitErr) }
		},
	})
	defer m.Close()
	drainCmd(t, m, m.discover(nil))

	var taskAID, taskBID string
	for _, it := range m.tasks {
		if it.WorkDir == taskA.WorkDir {
			taskAID = it.ID
		}
		if it.WorkDir == taskB.WorkDir {
			taskBID = it.ID
		}
	}
	originA := OriginFromItem(m.entries[taskAID].Item)

	// Open chooser for taskA and try blocked agy first: must NOT call ExecProcess.
	drainCmd(t, m, m.openChooser(originA))
	drainCmd(t, m, m.launchSelectedClient(originA, "agy"))
	if execCalls.Load() != 0 {
		t.Fatalf("unavailable client agy must not launch")
	}

	// Launch eligible codex with nonzero exit; verify terminal restored, no auto-retry, no prompt args, and originA refreshed.
	execExitErr = errors.New("exit status 2")
	drainCmd(t, m, m.launchSelectedClient(originA, "codex"))
	if execCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 launch (no auto-retry), got %d", execCalls.Load())
	}
	if lastCmdDir != taskA.WorkDir {
		t.Fatalf("expected launch cwd %s, got %s", taskA.WorkDir, lastCmdDir)
	}
	if len(lastCmdArgs) != 1 {
		t.Fatalf("must not pass prompt/secret arguments to child process, got args=%v", lastCmdArgs)
	}
	if !strings.Contains(m.entries[taskAID].StatusNote, "exited with error") {
		t.Fatalf("expected failure outcome attached to taskA, got %q", m.entries[taskAID].StatusNote)
	}
	if m.entries[taskBID].StatusNote != "" {
		t.Fatalf("failure outcome leaked into taskB: %q", m.entries[taskBID].StatusNote)
	}

	// Launch again succeeding cleanly; verify session reference remains intact.
	execExitErr = nil
	drainCmd(t, m, m.launchSelectedClient(originA, "codex"))
	if execCalls.Load() != 2 {
		t.Fatalf("expected second explicit launch, got %d", execCalls.Load())
	}
	if !strings.Contains(m.entries[taskAID].StatusNote, "exited cleanly") {
		t.Fatalf("expected clean exit note on taskA, got %q", m.entries[taskAID].StatusNote)
	}
	sessAfter, err := ctxclient.LoadSessionBinding(taskA.WorkDir)
	if err != nil || sessAfter.AgentConversationID != "keep-me-intact" {
		t.Fatalf("session conversation reference changed during handoff: %+v err=%v", sessAfter, err)
	}
}

func TestGovernanceRolesStaleHashConflictSecretScanDraftAndSSEDedup(t *testing.T) {
	var approveCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "postgres_ok": true, "openviking_ok": true})
		case r.URL.Path == "/api/v1/me":
			role := "member"
			if r.Header.Get("Authorization") == "Bearer admin-tok" {
				role = "admin"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "u1", "name": "User", "role": role})
		case r.URL.Path == "/api/v1/specs" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"specs": []store.SpecRecord{
					{ID: "s1", Slug: "auth", Title: "Auth Spec", Status: contracts.SpecDraft, Revision: 2, CurrentSHA256: "abc1234567890000", BodyText: "# Auth"},
				},
			})
		case r.URL.Path == "/api/v1/specs/auth/approve" && r.Method == http.MethodPost:
			approveCalls.Add(1)
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"detail": "stale revision"})
		case r.URL.Path == "/api/v1/proposals" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"detail": "secret detected in proposal body"})
		case r.URL.Path == "/api/v1/proposals" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"proposals": []store.ProposalRecord{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	repo := initTestRepo(t)
	task := createTestTask(t, repo, "Gov Task")

	// Member cannot approve specs.
	memberModel := New(Config{
		RepoDir:         repo,
		ControlPlaneURL: srv.URL,
		Token:           "member-tok",
		DisableSSE:      true,
		NoAutoDaemon:    true,
	})
	defer memberModel.Close()
	drainCmd(t, memberModel, memberModel.refreshHealth())
	drainCmd(t, memberModel, memberModel.openTeam(TeamSpecs))
	specs := memberModel.SpecsCache()
	if len(specs) != 1 {
		t.Fatalf("expected 1 remote spec, got %d", len(specs))
	}
	drainCmd(t, memberModel, memberModel.approveRemoteSpec(specs[0]))
	if approveCalls.Load() != 0 {
		t.Fatalf("member must not be allowed to approve specs")
	}
	if !strings.Contains(memberModel.activeNotice(), "admin role") {
		t.Fatalf("expected admin role denial notice, got %q", memberModel.activeNotice())
	}

	// Admin hits 409 stale hash conflict -> refreshes specs and reports conflict.
	adminModel := New(Config{
		RepoDir:         repo,
		ControlPlaneURL: srv.URL,
		Token:           "admin-tok",
		DisableSSE:      true,
		NoAutoDaemon:    true,
	})
	defer adminModel.Close()
	drainCmd(t, adminModel, adminModel.discover(nil))
	drainCmd(t, adminModel, adminModel.refreshHealth())
	drainCmd(t, adminModel, adminModel.openTeam(TeamSpecs))
	drainCmd(t, adminModel, adminModel.approveRemoteSpec(specs[0]))
	// Submit confirmation form.
	if adminModel.CurrentScreen() != ScreenForm {
		t.Fatalf("expected confirmation form, got %s", adminModel.CurrentScreen())
	}
	drainCmd(t, adminModel, adminModel.top().Form.Submit(adminModel.top().Form.Values()))
	if approveCalls.Load() != 1 {
		t.Fatalf("expected 1 approve attempt, got %d", approveCalls.Load())
	}
	if !strings.Contains(adminModel.activeNotice(), "409") {
		t.Fatalf("expected 409 conflict message, got %q", adminModel.activeNotice())
	}
	// Close confirm form after error so we can test proposal draft survival.
	pressKey(t, adminModel, tea.KeyPressMsg{Code: tea.KeyEscape})

	// Proposal draft survives secret scan rejection.
	drainCmd(t, adminModel, adminModel.openCreateProposalForm())
	form := adminModel.top().Form
	form.Fields[0].Input.SetValue("Important ADR")
	form.Fields[3].Area.SetValue("Draft body with accidental token")
	drainCmd(t, adminModel, form.Submit(form.Values()))
	if adminModel.CurrentScreen() != ScreenForm {
		t.Fatalf("expected proposal form to remain open on secret-scan failure")
	}
	if adminModel.top().Form.Fields[0].Value() != "Important ADR" || !strings.Contains(adminModel.top().Form.Fields[3].Value(), "Draft body") {
		t.Fatalf("proposal draft was lost after secret-scan rejection")
	}

	// SSE event refresh deduplicates by Seq and does NOT steal task focus.
	pressKey(t, adminModel, tea.KeyPressMsg{Code: tea.KeyEscape})
	pressKey(t, adminModel, tea.KeyPressMsg{Code: tea.KeyEscape})
	var taskID string
	for _, it := range adminModel.tasks {
		if it.WorkDir == task.WorkDir {
			taskID = it.ID
		}
	}
	drainCmd(t, adminModel, adminModel.openTaskScreen(taskID, TabSpec))
	ev := contracts.Event{Seq: 42, Kind: contracts.EventSpecUpdated, EntityID: "auth", Summary: "approved", CreatedAt: time.Now().UTC()}
	_, _ = adminModel.Update(sseEventMsg{event: ev})
	_, _ = adminModel.Update(sseEventMsg{event: ev}) // duplicate
	if len(adminModel.events) != 1 {
		t.Fatalf("expected SSE deduplication to keep 1 event, got %d", len(adminModel.events))
	}
	if adminModel.CurrentScreen() != ScreenTask || adminModel.top().TaskID != taskID {
		t.Fatalf("SSE event stole task focus")
	}
}

func TestResponsiveLightDarkControlsFormOwnershipMainWorktreeGuardAndNativeSelection(t *testing.T) {
	repo := initTestRepo(t)
	task := createTestTask(t, repo, "Responsive Task")

	m := New(Config{
		RepoDir:      repo,
		DisableSSE:   true,
		NoAutoDaemon: true,
	})
	defer m.Close()
	drainCmd(t, m, m.discover(nil))

	// Check wide (120) and narrow (60) in both dark and light modes with non-color cues.
	for _, dark := range []bool{true, false} {
		m.dark = dark
		for _, w := range []int{120, 60} {
			_, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 22})
			screen, hits := m.RenderScreen()
			plain := ansi.Strip(screen)
			if !strings.Contains(plain, "[OFFLINE]") || !strings.Contains(plain, "[Commands Ctrl+K]") {
				t.Fatalf("missing non-color toolbar cues at width=%d dark=%t:\n%s", w, dark, plain)
			}
			if !strings.Contains(plain, "> ") {
				t.Fatalf("missing non-color focus pointer '> ' at width=%d dark=%t:\n%s", w, dark, plain)
			}
			if len(hits) == 0 {
				t.Fatalf("expected mouse hit targets at width=%d", w)
			}
		}
	}

	// Native text selection toggle (F9) switches View().MouseMode cleanly.
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("expected MouseModeCellMotion by default")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyF9})
	if !m.NativeSelectEnabled() || m.View().MouseMode != tea.MouseModeNone {
		t.Fatalf("expected F9 to enable native text selection (MouseModeNone)")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyF9})
	if m.NativeSelectEnabled() || m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("expected second F9 to restore mouse capture")
	}

	// Command palette returns focus to origin on Esc; form owns literal 'q', 'c', 'j', 'k'.
	m.top().FocusID = "new-task"
	pressKey(t, m, tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if m.CurrentScreen() != ScreenPalette {
		t.Fatalf("expected Ctrl+K to open palette")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.CurrentScreen() != ScreenHome || m.top().FocusID != "new-task" {
		t.Fatalf("expected Esc from palette to restore Home focus 'new-task', got %s/%s", m.CurrentScreen(), m.top().FocusID)
	}

	drainCmd(t, m, m.openNewTaskForm())
	for _, r := range []rune{'q', 'c', 'j', 'k'} {
		pressKey(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if m.CurrentScreen() != ScreenForm {
		t.Fatalf("literal keys in form should not quit or navigate away")
	}
	if got := m.top().Form.Fields[0].Value(); got != "qcjk" {
		t.Fatalf("expected literal form input 'qcjk', got %q", got)
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})

	// Main worktree removal is guarded.
	var mainItem ctxclient.WorkspaceTaskItem
	for _, it := range m.tasks {
		if it.IsMain {
			mainItem = it
		}
	}
	mainItem.IsMain = true
	drainCmd(t, m, m.openRemoveWorktreeForm(mainItem))
	if m.CurrentScreen() == ScreenForm || !strings.Contains(m.activeNotice(), "Cannot remove the main git worktree") {
		t.Fatalf("main worktree removal must be blocked, got screen=%s notice=%q", m.CurrentScreen(), m.activeNotice())
	}

	// Linked worktree removal requires explicit confirmation before deleting.
	var linkedItem ctxclient.WorkspaceTaskItem
	for _, it := range m.tasks {
		if it.WorkDir == task.WorkDir {
			linkedItem = it
		}
	}
	drainCmd(t, m, m.openRemoveWorktreeForm(linkedItem))
	if m.CurrentScreen() != ScreenForm {
		t.Fatalf("linked worktree removal must open explicit confirmation form")
	}
	if _, err := os.Stat(task.WorkDir); err != nil {
		t.Fatalf("worktree removed before confirmation: %v", err)
	}
}
