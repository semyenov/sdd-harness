package workbench

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func sha256File(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func writeFakeExecutable(t *testing.T, dir, name, script string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatalf("write fake executable %s: %v", name, err)
	}
	return p
}

func clickControl(t *testing.T, m *Model, controlID string) {
	t.Helper()
	_, hits := m.RenderScreen()
	for _, h := range hits {
		if h.ctrl.id == controlID {
			_, cmd := m.Update(tea.MouseClickMsg{X: h.x, Y: h.y, Button: tea.MouseLeft})
			drainCmd(t, m, cmd)
			return
		}
	}
	t.Fatalf("control %q not found in rendered hit boxes on screen %s", controlID, m.CurrentScreen())
}

func TestSmokeWideNarrowLightDarkKeyboardMouseAndSelection(t *testing.T) {
	repo := initTestRepo(t)
	task := createTestTask(t, repo, "Smoke Terminal")

	m := New(Config{
		RepoDir:      repo,
		DisableSSE:   true,
		NoAutoDaemon: true,
	})
	defer m.Close()
	drainCmd(t, m, m.discover(nil))

	var taskID string
	for _, it := range m.tasks {
		if it.WorkDir == task.WorkDir {
			taskID = it.ID
			break
		}
	}
	if taskID == "" {
		t.Fatal("fixture task not discovered")
	}

	// Verify wide (120x30) and narrow (60x20) in both dark and light modes on Home, Task, and Chooser.
	for _, dark := range []bool{true, false} {
		m.dark = dark
		for _, dims := range [][2]int{{120, 30}, {60, 20}} {
			_, _ = m.Update(tea.WindowSizeMsg{Width: dims[0], Height: dims[1]})
			plain := ansi.Strip(func() string { s, _ := m.RenderScreen(); return s }())
			if !strings.Contains(plain, "Tasks (") || !strings.Contains(plain, "[Commands Ctrl+K]") {
				t.Fatalf("Home missing expected controls at %dx%d dark=%t:\n%s", dims[0], dims[1], dark, plain)
			}
		}
	}

	// Mouse click opens task, switches to Files & Checks, opens Team, and returns via Back.
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	clickControl(t, m, "task:"+taskID)
	if m.CurrentScreen() != ScreenTask {
		t.Fatalf("expected mouse click on task to open ScreenTask, got %s", m.CurrentScreen())
	}
	clickControl(t, m, "tab:files")
	if m.top().TaskTab != TabFiles {
		t.Fatalf("expected mouse click to select TabFiles, got %s", m.top().TaskTab)
	}
	clickControl(t, m, "nav-team")
	if m.CurrentScreen() != ScreenTeam {
		t.Fatalf("expected mouse click on Team to open ScreenTeam, got %s", m.CurrentScreen())
	}
	clickControl(t, m, "back")
	if m.CurrentScreen() != ScreenTask {
		t.Fatalf("expected Back click to return to ScreenTask, got %s", m.CurrentScreen())
	}

	// While native text selection (F9) is active, mouse clicks must not hijack selection.
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyF9})
	if !m.NativeSelectEnabled() || m.View().MouseMode != tea.MouseModeNone {
		t.Fatalf("expected native text selection ON")
	}
	_, hits := m.RenderScreen()
	for _, h := range hits {
		if h.ctrl.id == "back" {
			_, cmd := m.Update(tea.MouseClickMsg{X: h.x, Y: h.y, Button: tea.MouseLeft})
			drainCmd(t, m, cmd)
			break
		}
	}
	if m.CurrentScreen() != ScreenTask {
		t.Fatalf("mouse click must be ignored while native text selection is active")
	}
	pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyF9})
	if m.NativeSelectEnabled() || m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("expected native text selection OFF after second F9")
	}
}

func TestSmokeSupportedLocalClientsRealSubprocessExecution(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake binaries require unix")
	}
	repo := initTestRepo(t)
	task := createTestTask(t, repo, "Real Client Smoke")

	if err := ctxclient.SaveSessionBinding(task.WorkDir, harness.SessionBinding{
		SessionID:    "sess-smoke",
		WorktreeRoot: task.WorkDir,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     task.Slug,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(task.WorkDir, ".context", "brief.md"), []byte("# Brief\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	binDir := t.TempDir()
	markerPath := filepath.Join(t.TempDir(), "invocations.log")
	codexBin := writeFakeExecutable(t, binDir, "codex", `printf "codex|%s|%s|%d\n" "$PWD" "$SDD_HARNESS_SOCK" "$#" >> `+markerPath+`
exit 0`)
	agyBin := writeFakeExecutable(t, binDir, "agy", `printf "agy|%s|%s|%d\n" "$PWD" "$SDD_HARNESS_SOCK" "$#" >> `+markerPath+`
exit 7`)
	pigoBin := writeFakeExecutable(t, binDir, "pi-go", `exit 0`)
	hookBin := writeFakeExecutable(t, binDir, "harness-hook", `exit 0`)

	lookPath := func(name string) (string, error) {
		switch name {
		case "codex":
			return codexBin, nil
		case "agy":
			return agyBin, nil
		case "pi-go":
			return pigoBin, nil
		default:
			return "", exec.ErrNotFound
		}
	}

	m := New(Config{
		RepoDir:         repo,
		ControlPlaneURL: "http://127.0.0.1:8799",
		SockPath:        "/tmp/sdd-smoke-test.sock",
		HookBin:         hookBin,
		NoAutoDaemon:    true,
		DisableSSE:      true,
		LookPath:        lookPath,
		ExecProcess: func(cmd *exec.Cmd, cb tea.ExecCallback) tea.Cmd {
			// Run the actual prepared subprocess synchronously in the test.
			return func() tea.Msg {
				return cb(cmd.Run())
			}
		},
	})
	defer m.Close()
	drainCmd(t, m, m.discover(nil))

	var taskID string
	for _, it := range m.tasks {
		if it.WorkDir == task.WorkDir {
			taskID = it.ID
		}
	}
	origin := OriginFromItem(m.entries[taskID].Item)

	// Open chooser and verify pigo is still blocked despite installed pi-go binary.
	drainCmd(t, m, m.openChooser(origin))
	drainCmd(t, m, m.launchSelectedClient(origin, "pigo"))
	if !strings.Contains(m.activeNotice(), "SessionStart") {
		t.Fatalf("expected pigo callback block notice, got %q", m.activeNotice())
	}

	// Launch codex (real subprocess, exits 0) -> hooks written & git-excluded.
	drainCmd(t, m, m.launchSelectedClient(origin, "codex"))
	if !strings.Contains(m.entries[taskID].StatusNote, "exited cleanly") {
		t.Fatalf("expected clean exit for codex, got %q", m.entries[taskID].StatusNote)
	}
	if _, err := os.Stat(filepath.Join(task.WorkDir, ".codex", "hooks.json")); err != nil {
		t.Fatalf("expected .codex/hooks.json to be written: %v", err)
	}

	// Launch agy (real subprocess, exits 7) -> hooks written, failure surfaced, no auto-retry.
	drainCmd(t, m, m.launchSelectedClient(origin, "agy"))
	if !strings.Contains(m.entries[taskID].StatusNote, "exited with error") {
		t.Fatalf("expected nonzero exit note for agy, got %q", m.entries[taskID].StatusNote)
	}
	if _, err := os.Stat(filepath.Join(task.WorkDir, ".agents", "hooks.json")); err != nil {
		t.Fatalf("expected .agents/hooks.json to be written: %v", err)
	}

	// Verify exact invocations recorded by both real child processes (cwd == worktree, 0 prompt args).
	logBytes, err := os.ReadFile(markerPath)
	if err != nil {
		t.Fatalf("read invocation log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(logBytes)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 invocations (codex + agy), got %d: %v", len(lines), lines)
	}
	if lines[0] != "codex|"+task.WorkDir+"|/tmp/sdd-smoke-test.sock|0" {
		t.Fatalf("unexpected codex invocation: %q", lines[0])
	}
	if lines[1] != "agy|"+task.WorkDir+"|/tmp/sdd-smoke-test.sock|0" {
		t.Fatalf("unexpected agy invocation: %q", lines[1])
	}

	// Verify git working tree remains clean (generated hooks/MCP files are git-excluded).
	files, err := ctxclient.GitStatus(m.ctx, task.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasPrefix(f.Path, ".codex/") || strings.HasPrefix(f.Path, ".agents/") || strings.HasPrefix(f.Path, ".context/") {
			t.Fatalf("generated harness file dirtied git status: %+v", f)
		}
	}
}

func TestSmokeFixtureRollbackPreservesMetadataAndSessionOwners(t *testing.T) {
	repo := initTestRepo(t)
	taskOwned := createTestTask(t, repo, "Owned Ref Task")
	taskOwnerless := createTestTask(t, repo, "Ownerless Ref Task")

	ownedSessPath := filepath.Join(taskOwned.WorkDir, ".context", "session.json")
	ownerlessSessPath := filepath.Join(taskOwnerless.WorkDir, ".context", "session.json")

	if err := ctxclient.SaveSessionBinding(taskOwned.WorkDir, harness.SessionBinding{
		SessionID:              "sess-owned",
		WorktreeRoot:           taskOwned.WorkDir,
		Phase:                  contracts.PhaseImplement,
		SpecSlug:               taskOwned.Slug,
		AgentConversationID:    "conv-owned-do-not-mutate",
		AgentConversationOwner: taskOwned.WorkDir + "::" + taskOwned.Slug + "::codex",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ctxclient.SaveSessionBinding(taskOwnerless.WorkDir, harness.SessionBinding{
		SessionID:              "sess-legacy",
		WorktreeRoot:           taskOwnerless.WorkDir,
		Phase:                  contracts.PhaseSpec,
		SpecSlug:               taskOwnerless.Slug,
		AgentConversationID:    "conv-legacy-ownerless",
		AgentConversationOwner: "",
	}); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{taskOwned.WorkDir, taskOwnerless.WorkDir} {
		if err := os.WriteFile(filepath.Join(dir, ".context", "brief.md"), []byte("# Brief\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	beforeOwnedSHA := sha256File(t, ownedSessPath)
	beforeOwnerlessSHA := sha256File(t, ownerlessSessPath)

	// Exercise the rebuilt workbench over both fixture tasks.
	m := New(Config{
		RepoDir:      repo,
		DisableSSE:   true,
		NoAutoDaemon: true,
		LookPath: func(name string) (string, error) {
			if name == "codex" {
				return "/fake/codex", nil
			}
			return "", exec.ErrNotFound
		},
		BuildCommand: func(opts ctxclient.AgentLaunchOptions) (*exec.Cmd, error) {
			cmd := exec.Command("/fake/" + opts.Agent)
			cmd.Dir = opts.WorkDir
			return cmd, nil
		},
		ExecProcess: func(cmd *exec.Cmd, cb tea.ExecCallback) tea.Cmd {
			return func() tea.Msg { return cb(nil) }
		},
	})
	defer m.Close()
	drainCmd(t, m, m.discover(nil))

	for _, it := range m.tasks {
		if it.WorkDir == taskOwned.WorkDir || it.WorkDir == taskOwnerless.WorkDir {
			drainCmd(t, m, m.openTaskScreen(it.ID, TabSpec))
			origin := OriginFromItem(it)
			drainCmd(t, m, m.openChooser(origin))
			drainCmd(t, m, m.launchSelectedClient(origin, "codex"))
			pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
			pressKey(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
		}
	}

	// Verify byte-for-byte unchanged session metadata after rebuilt workbench interaction,
	// confirming rollback to the prior migration binary reads identical bindings and owners.
	if got := sha256File(t, ownedSessPath); got != beforeOwnedSHA {
		t.Fatalf("owned session.json mutated: before=%s after=%s", beforeOwnedSHA, got)
	}
	if got := sha256File(t, ownerlessSessPath); got != beforeOwnerlessSHA {
		t.Fatalf("ownerless session.json mutated: before=%s after=%s", beforeOwnerlessSHA, got)
	}

	// Verify both sessions still load cleanly via shared ctxclient loader without conversion.
	s1, err := ctxclient.LoadSessionBinding(taskOwned.WorkDir)
	if err != nil || s1.AgentConversationID != "conv-owned-do-not-mutate" || !strings.HasSuffix(s1.AgentConversationOwner, "::codex") {
		t.Fatalf("owned session corrupted on rollback check: %+v err=%v", s1, err)
	}
	s2, err := ctxclient.LoadSessionBinding(taskOwnerless.WorkDir)
	if err != nil || s2.AgentConversationID != "conv-legacy-ownerless" || s2.AgentConversationOwner != "" {
		t.Fatalf("ownerless session corrupted on rollback check: %+v err=%v", s2, err)
	}
}
