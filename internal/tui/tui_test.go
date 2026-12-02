package tui

import (
	"context"
	"errors"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type handlerTransport struct {
	h http.Handler
}

func (rt handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	rt.h.ServeHTTP(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

type testEnv struct {
	router http.Handler
	repo   *store.MemoryStore
	git    string
}

func (e *testEnv) client(token string) *ctxclient.Client {
	cl := ctxclient.New("http://control-plane.local", token)
	cl.HTTP = &http.Client{Transport: handlerTransport{h: e.router}}
	return cl
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()
	// Isolate user preferences from host machine config in every test.
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("SDD_DEFAULT_AGENT", "")
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")

	repo := store.NewMemoryStore()
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "AliceAdmin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin-secret"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "BobDev", Role: contracts.RoleMember, TokenHash: store.HashToken("tok-member-secret"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "view-1", Name: "VeraViewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("tok-viewer-secret"), Active: true})

	mat, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey:   "openspec/specs/auth/spec.md",
		Zone:          contracts.ZoneConfirmed,
		VikingURI:     "viking://resources/specs/auth/spec.md",
		Title:         "RISKINT-168 Auth Spec",
		BodyText:      "# Auth Spec\n\nRequirements for RISKINT-168.",
		SourceVersion: "rev-1",
	})
	_, _, _ = repo.UpsertSpec(ctx, "auth", "RISKINT-168 Auth Spec", mat.ID, mat.BlobSHA256)
	_ = repo.UpsertSource(ctx, store.Source{ID: "src-git", Kind: "git", Name: "main-repo", Enabled: true})

	router, _ := api.NewRouter(api.Dependencies{
		Repo:    repo,
		Scanner: scanner,
		Enqueue: func(context.Context, string) error { return nil },
	})

	gitDir := t.TempDir()
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = gitDir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	_ = os.WriteFile(filepath.Join(gitDir, "README.md"), []byte("# Test Repo\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(gitDir, "openspec"), 0o755)
	_ = os.WriteFile(filepath.Join(gitDir, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(gitDir, ".harness"), 0o755)
	_ = os.WriteFile(filepath.Join(gitDir, ".harness", "checks.json"), []byte(`{"steps":[{"name":"echo-ok","command":["sh","-c","echo check-passed"],"timeout_seconds":10}]}`), 0o644)
	runGit("add", ".")
	runGit("commit", "-m", "initial")

	return &testEnv{router: router, repo: repo, git: gitDir}
}

func runCmd(app *App, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if msg == nil {
		return
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			runCmd(app, sub)
		}
		return
	}
	_, next := app.Update(msg)
	if next != nil {
		if _, isTick := msg.(struct{}); !isTick {
			m2 := next()
			if m2 != nil {
				if _, ok := m2.(tea.BatchMsg); ok {
					runCmd(app, func() tea.Msg { return m2 })
				} else {
					_, _ = app.Update(m2)
				}
			}
		}
	}
}

func keyMsg(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "space", " ":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "ctrl+k":
		return tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl}
	default:
		r := []rune(s)
		return tea.KeyPressMsg{Code: r[0], Text: s}
	}
}

func TestMouseModeNone(t *testing.T) {
	env := setupTestEnv(t)
	app := NewApp(Config{
		Client:     env.client("tok-admin-secret"),
		Token:      "tok-admin-secret",
		RepoDir:    env.git,
		DisableSSE: true,
	})
	defer app.Close()
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 36})

	v := app.View()
	if !v.AltScreen {
		t.Fatal("expected AltScreen enabled in Bubble Tea v2 View")
	}
	if v.MouseMode != tea.MouseModeNone {
		t.Fatalf("expected tea.MouseModeNone for native terminal text selection, got %v", v.MouseMode)
	}
}

func TestThreeWorkspaceNavigationFooterPaletteAndNoTTY(t *testing.T) {
	env := setupTestEnv(t)
	app := NewApp(Config{
		Client:     env.client("tok-admin-secret"),
		Token:      "tok-admin-secret",
		RepoDir:    env.git,
		DisableSSE: true,
	})
	defer app.Close()

	// Adaptive dark/light background detection.
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	app.Update(tea.BackgroundColorMsg{Color: color.RGBA{R: 15, G: 23, B: 42, A: 255}})
	if !app.theme.IsDark || app.theme.GlamourStyle() != "dark" {
		t.Fatal("expected dark theme after dark BackgroundColorMsg")
	}
	app.Update(tea.BackgroundColorMsg{Color: color.RGBA{R: 255, G: 255, B: 255, A: 255}})
	if app.theme.IsDark || app.theme.GlamourStyle() != "light" {
		t.Fatal("expected light theme after light BackgroundColorMsg")
	}

	runCmd(app, app.cmdLoadHealth())
	runCmd(app, app.cmdLoadWorktrees())

	out := app.View().Content
	for _, want := range []string{"[1] Work", "[2] Team", "[3] System", "online"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in rendered view:\n%s", want, out)
		}
	}
	if strings.Contains(out, "tok-admin-secret") {
		t.Fatal("raw bearer token must NEVER appear in rendered TUI")
	}

	// Footer fits cleanly without truncation at both 80 and 120 cols across all 3 workspaces.
	for _, w := range []int{80, 120} {
		app.Update(tea.WindowSizeMsg{Width: w, Height: 28})
		for _, k := range []string{"1", "2", "3"} {
			_, _ = app.Update(keyMsg(k))
			footer := app.renderFooter()
			if strings.Contains(footer, "...") {
				t.Fatalf("footer truncated at width=%d tab=%s: %q", w, k, footer)
			}
			if !strings.Contains(footer, "q quit") {
				t.Fatalf("expected q quit visible in footer at width=%d tab=%s: %q", w, k, footer)
			}
		}
	}

	// Compact resize down to 60x18 does not panic.
	app.Update(tea.WindowSizeMsg{Width: 60, Height: 18})
	_ = app.View()
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 36})

	// Ctrl+K Command Palette filters secondary actions with right-aligned shortcut hints and executes.
	_, _ = app.Update(keyMsg("ctrl+k"))
	if !app.palette.Open {
		t.Fatal("expected Ctrl+K to open Command Palette")
	}
	for _, ch := range "phase" {
		_, _ = app.Update(keyMsg(string(ch)))
	}
	palView := app.View().Content
	if !strings.Contains(palView, "Command Palette") || !strings.Contains(palView, "Switch Worktree Phase") {
		t.Fatalf("expected filtered Command Palette overlay, got:\n%s", palView)
	}
	_, _ = app.Update(keyMsg("enter"))
	if app.palette.Open || app.modal == nil || app.modal.Kind != ModalPhaseSwitch {
		t.Fatalf("expected Enter in palette to open phase switch modal, got palette=%v modal=%v", app.palette.Open, app.modal)
	}
	_, _ = app.Update(keyMsg("esc"))

	// Non-TTY guard returns ErrNoTTY with scripted guidance.
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer rPipe.Close()
	defer wPipe.Close()
	if err := Run(Config{RepoDir: env.git}, rPipe, wPipe, false); !errors.Is(err, ErrNoTTY) {
		t.Fatalf("expected ErrNoTTY for non-interactive pipes, got %v", err)
	}
}

func TestQuietHeaderAndAlerts(t *testing.T) {
	env := setupTestEnv(t)
	app := NewApp(Config{
		Client:     env.client("tok-admin-secret"),
		Token:      "tok-admin-secret",
		RepoDir:    env.git,
		DisableSSE: true,
	})
	defer app.Close()
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	runCmd(app, app.cmdLoadHealth())
	runCmd(app, app.cmdLoadWorktrees())
	app.Update(SSEStateMsg{State: ctxclient.SSEConnected})
	app.Update(SSEEventMsg{Event: contracts.Event{Seq: 42, Kind: contracts.EventSpecUpdated, Summary: "ok"}})

	// Healthy top bar is quiet: shows online, omits noisy PG OK / OV OK / CP OK / SSE live #42.
	topHealthy := app.renderTopBar()
	if !strings.Contains(topHealthy, "online") {
		t.Fatalf("expected online in healthy top bar: %s", topHealthy)
	}
	for _, noisy := range []string{"PG OK", "OV OK", "CP OK", "SSE live #"} {
		if strings.Contains(topHealthy, noisy) {
			t.Fatalf("healthy top bar should omit redundant %q pill: %s", noisy, topHealthy)
		}
	}

	// Degraded OpenViking -> surfaces OV degraded.
	app.health.OpenVikingOK = false
	if !strings.Contains(app.renderTopBar(), "OV degraded") {
		t.Fatalf("expected OV degraded alert in top bar: %s", app.renderTopBar())
	}

	// Degraded Postgres -> surfaces PG err.
	app.health.PostgresOK = false
	if !strings.Contains(app.renderTopBar(), "PG err") {
		t.Fatalf("expected PG err alert in top bar: %s", app.renderTopBar())
	}

	// Drifted worktree -> surfaces DRIFT.
	app.health.PostgresOK = true
	app.health.OpenVikingOK = true
	app.worktrees[0].Drifted = true
	if !strings.Contains(app.renderTopBar(), "DRIFT") {
		t.Fatalf("expected DRIFT alert in top bar: %s", app.renderTopBar())
	}

	// Offline -> surfaces offline.
	app.online = false
	if !strings.Contains(app.renderTopBar(), "offline") {
		t.Fatalf("expected offline indicator in top bar: %s", app.renderTopBar())
	}
}

func TestWorktreeSwitcherAndBranchAwareChange(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()

	// Create two active changes in main repo and a linked feat/next worktree with empty SpecSlug.
	if _, err := ctxclient.ScaffoldOpenSpecChange(env.git, "add-bubbletea-tui", "tui", "Old TUI", "Old change"); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.ScaffoldOpenSpecChange(env.git, "next", "operator-tui", "Next UX", "Guided UX"); err != nil {
		t.Fatal(err)
	}
	// Commit changes so linked worktree inherits both changes cleanly.
	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "tester@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "tester@example.com")
	if _, err := ctxclient.GitCommit(ctx, env.git, true, nil, "add two active changes"); err != nil {
		t.Fatal(err)
	}

	wtParent := filepath.Join(t.TempDir(), "wts")
	prep, err := ctxclient.PrepareWorktree(ctx, nil, ctxclient.PrepareWorktreeOptions{
		Repo:    env.git,
		Branch:  "feat/next",
		BaseRef: "main",
		Dir:     wtParent,
		Phase:   contracts.PhaseSpec,
		Actor:   "dev-1",
	})
	if err != nil {
		t.Fatalf("PrepareWorktree: %v", err)
	}

	app := NewApp(Config{
		Client:     env.client("tok-admin-secret"),
		Token:      "tok-admin-secret",
		RepoDir:    env.git,
		DisableSSE: true,
	})
	defer app.Close()
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	runCmd(app, app.cmdLoadWorktrees())
	runCmd(app, app.cmdLoadLocalChanges())

	if len(app.worktrees) != 2 {
		t.Fatalf("expected 2 worktrees, got %d", len(app.worktrees))
	}

	// Press 'w' to open floating Quick Worktree Switcher overlay, move down to feat/next, press Enter.
	_, _ = app.Update(keyMsg("w"))
	if !app.switcher.Open {
		t.Fatal("expected w to open Quick Worktree Switcher")
	}
	swView := app.View().Content
	if !strings.Contains(swView, "Switch Worktree") || !strings.Contains(swView, "feat/next") {
		t.Fatalf("expected Quick Worktree Switcher overlay with feat/next:\n%s", swView)
	}
	_, _ = app.Update(keyMsg("down"))
	_, cmd := app.Update(keyMsg("enter"))
	runCmd(app, cmd)

	if app.switcher.Open {
		t.Fatal("expected switcher closed after Enter")
	}
	if !samePath(app.activeWorktree, prep.TargetDir) {
		t.Fatalf("expected activeWorktree=%s, got %s", prep.TargetDir, app.activeWorktree)
	}

	// Branch-aware activeLocalChange() resolves `next` (not alphabetically `add-bubbletea-tui`) even with empty SpecSlug.
	ch := app.activeLocalChange()
	if ch == nil || ch.Name != "next" {
		t.Fatalf("expected branch-aware active change 'next', got %+v", ch)
	}
}

func TestOneKeyAgentAndDefaultAgentPreference(t *testing.T) {
	env := setupTestEnv(t)
	cfgPath := filepath.Join(t.TempDir(), "sdd-harness", "config.json")
	t.Setenv("SDD_CONFIG_PATH", cfgPath)
	t.Setenv("CONTROL_PLANE_TOKEN", "tok-admin-secret")

	// Pre-configure default_agent = "codex".
	if err := ctxclient.SaveUserConfig(ctxclient.UserConfig{DefaultAgent: "codex"}); err != nil {
		t.Fatal(err)
	}

	var launched []*exec.Cmd
	app := NewApp(Config{
		Client:       env.client("tok-admin-secret"),
		Token:        "tok-admin-secret",
		RepoDir:      env.git,
		DisableSSE:   true,
		NoAutoDaemon: true,
		HookBin:      "/usr/local/bin/harness-hook",
		ExecProcess: func(cmd *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
			launched = append(launched, cmd)
			return func() tea.Msg { return fn(nil) }
		},
	})
	defer app.Close()
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 36})

	// Pressing 'a' launches codex immediately without opening a picker modal.
	_, cmd := app.Update(keyMsg("a"))
	if app.modal != nil {
		t.Fatalf("expected NO intermediate picker modal on 'a', got %+v", app.modal)
	}
	runCmd(app, cmd)
	if len(launched) != 1 || filepath.Base(launched[0].Path) != "codex" {
		t.Fatalf("expected immediate codex ExecProcess launch, got %+v", launched)
	}

	// Command Palette -> Change Default Agent opens ModalDefaultAgent.
	_, _ = app.Update(keyMsg("ctrl+k"))
	for _, ch := range "default agent" {
		_, _ = app.Update(keyMsg(string(ch)))
	}
	_, _ = app.Update(keyMsg("enter"))
	if app.modal == nil || app.modal.Kind != ModalDefaultAgent {
		t.Fatalf("expected ModalDefaultAgent from Command Palette, got %+v", app.modal)
	}
	_, _ = app.Update(keyMsg("esc"))

	// Saving pigo updates config without persisting secrets and subsequent 'a' launches pi-go.
	runCmd(app, app.cmdSaveDefaultAgent("pigo"))
	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawCfg), `"default_agent": "pigo"`) {
		t.Fatalf("expected persisted default_agent pigo, got: %s", string(rawCfg))
	}
	if strings.Contains(string(rawCfg), "tok-admin-secret") {
		t.Fatalf("bearer token must NEVER be written to config file: %s", string(rawCfg))
	}

	_, cmd = app.Update(keyMsg("a"))
	runCmd(app, cmd)
	if len(launched) != 2 || filepath.Base(launched[1].Path) != "pi-go" {
		t.Fatalf("expected subsequent 'a' to launch pi-go, got %+v", launched)
	}
}

func TestWorkNextStepExecutionTasksFilesSpec(t *testing.T) {
	env := setupTestEnv(t)
	changeDir, err := ctxclient.ScaffoldOpenSpecChange(env.git, "guided-change", "guided-cap", "Guided Cap", "Testing next step")
	if err != nil {
		t.Fatal(err)
	}
	// Replace scaffold placeholder in design.md so change has authored content.
	if err := os.WriteFile(filepath.Join(changeDir, "design.md"), []byte("# Design: Guided Cap\n\nAuthored design.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.UpdateWorktreePhase(env.git, contracts.PhaseSpec); err != nil {
		t.Fatal(err)
	}
	b, _ := ctxclient.LoadSessionBinding(env.git)
	b.SpecSlug = "guided-change"
	_ = ctxclient.SaveSessionBinding(env.git, *b)

	app := NewApp(Config{
		Client:       env.client("tok-admin-secret"),
		Token:        "tok-admin-secret",
		RepoDir:      env.git,
		DisableSSE:   true,
		NoAutoDaemon: true,
	})
	defer app.Close()
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	runCmd(app, app.cmdLoadWorktrees())
	runCmd(app, app.cmdLoadLocalChanges())
	runCmd(app, app.cmdLoadGitStatus())

	// Next Step bar recommends advancing from valid authored spec -> implement.
	step := app.computeNextStep()
	if step.ID != ctxclient.NextStepAdvanceImpl {
		t.Fatalf("expected NextStepAdvanceImpl, got %+v", step)
	}
	if !strings.Contains(app.View().Content, "Validate spec & switch to implement") {
		t.Fatalf("expected Next Step bar in [1] Work view:\n%s", app.View().Content)
	}

	// Pressing Enter executes advance_implement -> switches session.json to implement & updates recommendation.
	_, cmd := app.Update(keyMsg("enter"))
	runCmd(app, cmd)
	bAfter, err := ctxclient.LoadSessionBinding(env.git)
	if err != nil || bAfter.Phase != contracts.PhaseImplement || !bAfter.SpecApproved || bAfter.SpecSHA256 == "" {
		t.Fatalf("expected phase=implement with approved spec SHA after Enter, got %+v err=%v", bAfter, err)
	}
	briefRaw, err := os.ReadFile(filepath.Join(env.git, ".context", "brief.md"))
	if err != nil || !strings.Contains(string(briefRaw), "implement") {
		t.Fatalf("expected refreshed .context/brief.md with implement phase, got %q err=%v", string(briefRaw), err)
	}
	nextAfter := app.computeNextStep()
	if nextAfter.ID != ctxclient.NextStepLaunchAgent {
		t.Fatalf("expected NextStepLaunchAgent after advancing to implement, got %+v", nextAfter)
	}

	// Toggle task with Space in Tasks sub-view.
	_, cmd = app.Update(keyMsg("space"))
	runCmd(app, cmd)
	if ch := app.activeLocalChange(); ch == nil || ch.DoneTasks != 1 {
		t.Fatalf("expected 1 completed task after Space toggle, got %+v", ch)
	}

	// Cycle [1] Work sub-views: Tasks -> Files -> Spec.
	_, _ = app.Update(keyMsg("]"))
	if app.workSub != workSubFiles {
		t.Fatalf("expected Files sub-view, got %d", app.workSub)
	}
	if len(app.gitFiles) == 0 || strings.TrimSpace(app.gitDiffText) == "" {
		t.Fatalf("expected git files and diff preview in Files sub-view")
	}

	_, _ = app.Update(keyMsg("]"))
	if app.workSub != workSubSpec {
		t.Fatalf("expected Spec sub-view, got %d", app.workSub)
	}
	_, cmd = app.Update(keyMsg("v"))
	runCmd(app, cmd)
	if !strings.Contains(app.localValidation, "OK") {
		t.Fatalf("expected OK spec validation, got %q", app.localValidation)
	}

	// 1-step StartFeature via 'n' opens ModalStartFeature; direct execution creates worktree + valid OpenSpec.
	_, _ = app.Update(keyMsg("n"))
	if app.modal == nil || app.modal.Kind != ModalStartFeature {
		t.Fatalf("expected ModalStartFeature on 'n', got %+v", app.modal)
	}
	_, _ = app.Update(keyMsg("esc"))
	runCmd(app, app.cmdStartFeature("quick-win", "Fast UX test"))
	if !strings.HasSuffix(app.activeWorktree, "feat-quick-win") {
		t.Fatalf("expected activeWorktree switched to feat-quick-win, got %s", app.activeWorktree)
	}
}

func TestTeamUnifiedQueueSearchRemoteSpecsRBAC(t *testing.T) {
	env := setupTestEnv(t)

	// Member creates 2 pending proposals and hits 422 on secret-bearing draft.
	memberApp := NewApp(Config{
		Client:     env.client("tok-member-secret"),
		Token:      "tok-member-secret",
		RepoDir:    env.git,
		DisableSSE: true,
	})
	defer memberApp.Close()
	memberApp.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	runCmd(memberApp, memberApp.cmdLoadHealth())
	_, _ = memberApp.Update(keyMsg("2"))

	memberApp.proposalDraft = ProposalDraft{Kind: "note", Title: "Leaky", Body: "-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----"}
	runCmd(memberApp, memberApp.cmdCreateProposal("note", "Leaky", memberApp.proposalDraft.Body))
	if memberApp.toast == nil || !strings.Contains(memberApp.toast.Text, "422") || memberApp.proposalDraft.Title != "Leaky" {
		t.Fatalf("expected 422 toast with preserved draft, got toast=%+v draft=%+v", memberApp.toast, memberApp.proposalDraft)
	}

	runCmd(memberApp, memberApp.cmdCreateProposal("decision", "Use Charm v2", "Standardize on charm.land v2."))
	runCmd(memberApp, memberApp.cmdCreateProposal("note", "Short keymap", "Use minimal global keys."))

	// Pending count badge appears on [2] Team (2).
	if !strings.Contains(memberApp.renderTopBar(), "[2] Team (2)") {
		t.Fatalf("expected [2] Team (2) badge in top bar, got: %s", memberApp.renderTopBar())
	}

	// Non-admin member cannot approve or reject.
	_, cmd := memberApp.Update(keyMsg("A"))
	if cmd != nil || memberApp.modal != nil || memberApp.toast == nil || !strings.Contains(memberApp.toast.Text, "Admin") {
		t.Fatalf("expected member approve blocked, got modal=%v toast=%+v", memberApp.modal, memberApp.toast)
	}
	_, cmd = memberApp.Update(keyMsg("X"))
	if cmd != nil || memberApp.modal != nil {
		t.Fatalf("expected member reject blocked, got modal=%v", memberApp.modal)
	}

	// Admin opens [2] Team, sees [2] Team (2), approves proposal 1, rejects proposal 2, searches, approves remote spec.
	adminApp := NewApp(Config{
		Client:     env.client("tok-admin-secret"),
		Token:      "tok-admin-secret",
		RepoDir:    env.git,
		DisableSSE: true,
	})
	defer adminApp.Close()
	adminApp.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	runCmd(adminApp, adminApp.cmdLoadHealth())
	_, _ = adminApp.Update(keyMsg("2"))

	if !strings.Contains(adminApp.renderTopBar(), "[2] Team (2)") {
		t.Fatalf("expected [2] Team (2) badge for admin, got: %s", adminApp.renderTopBar())
	}

	// Pressing A opens SHA-256 approval modal for proposal.
	_, _ = adminApp.Update(keyMsg("A"))
	if adminApp.modal == nil || adminApp.modal.Kind != ModalApproveProposal {
		t.Fatalf("expected ModalApproveProposal, got %+v", adminApp.modal)
	}
	_, _ = adminApp.Update(keyMsg("esc"))

	p1 := adminApp.proposals[0]
	runCmd(adminApp, adminApp.cmdApproveProposal(p1.ID, p1.BlobSHA256))
	if adminApp.pendingProposalCount != 1 {
		t.Fatalf("expected pendingProposalCount=1 after approving 1 of 2, got %d", adminApp.pendingProposalCount)
	}
	p2 := adminApp.proposals[0]
	runCmd(adminApp, adminApp.cmdRejectProposal(p2.ID, p2.BlobSHA256, "superseded"))
	if adminApp.pendingProposalCount != 0 {
		t.Fatalf("expected pendingProposalCount=0 after rejecting second, got %d", adminApp.pendingProposalCount)
	}

	// Switch to Search sub-view via ] and run confirmed search.
	_, _ = adminApp.Update(keyMsg("]"))
	if adminApp.teamSub != teamSubSearch {
		t.Fatalf("expected teamSubSearch, got %d", adminApp.teamSub)
	}
	_, _ = adminApp.Update(keyMsg("z")) // all -> confirmed
	runCmd(adminApp, adminApp.cmdSearch("RISKINT-168"))
	if len(adminApp.searchHits) != 1 || adminApp.searchHits[0].VikingURI != "viking://resources/specs/auth/spec.md" {
		t.Fatalf("unexpected search hits: %+v", adminApp.searchHits)
	}

	// Switch to Remote Specs sub-view via ] and test 409 conflict + SHA-256 approve modal + happy path.
	_, _ = adminApp.Update(keyMsg("]"))
	if adminApp.teamSub != teamSubRemoteSpecs {
		t.Fatalf("expected teamSubRemoteSpecs, got %d", adminApp.teamSub)
	}
	sp := adminApp.remoteSpecs[0]
	runCmd(adminApp, adminApp.cmdApproveSpec(sp.Slug, "00000000deadbeef", sp.Revision))
	if adminApp.toast == nil || !strings.Contains(adminApp.toast.Text, "409 Conflict") {
		t.Fatalf("expected 409 conflict toast, got %+v", adminApp.toast)
	}
	_, _ = adminApp.Update(keyMsg("A"))
	if adminApp.modal == nil || adminApp.modal.Kind != ModalApproveSpec || !strings.Contains(adminApp.modal.Subtitle, sp.CurrentSHA256) {
		t.Fatalf("expected ModalApproveSpec with full SHA-256, got %+v", adminApp.modal)
	}
	_, _ = adminApp.Update(keyMsg("esc"))
	runCmd(adminApp, adminApp.cmdApproveSpec(sp.Slug, sp.CurrentSHA256, sp.Revision))
	if adminApp.remoteSpecs[0].Status != contracts.SpecApproved {
		t.Fatalf("expected approved spec, got %+v", adminApp.remoteSpecs[0])
	}
}

func TestSystemWorktreesChecksAdmissionsEventsAuditSourcesAndOffline(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	_ = env.repo.InsertAuditEvents(ctx, []contracts.AuditEvent{
		{
			OccurredAt: time.Now().UTC(),
			ActorID:    "dev-1",
			AgentKind:  "agy",
			SessionID:  "sess-1",
			Phase:      contracts.PhaseImplement,
			HookEvent:  "pre_tool",
			ToolName:   "write_file",
			Decision:   "deny",
			Reason:     "frozen spec",
			FilePath:   "openspec/specs/auth/spec.md",
			FileSHA256: "abc12345",
			DurationMS: 3,
		},
	})

	app := NewApp(Config{
		Client:     env.client("tok-admin-secret"),
		Token:      "tok-admin-secret",
		RepoDir:    env.git,
		DisableSSE: true,
	})
	defer app.Close()
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	runCmd(app, app.cmdLoadHealth())
	runCmd(app, app.cmdLoadWorktrees())
	runCmd(app, app.cmdLoadChecksPlan())

	// Switch to [3] System.
	_, _ = app.Update(keyMsg("3"))
	if app.tab != TabSystem || app.systemSub != sysSubWorktrees {
		t.Fatalf("expected [3] System -> Worktrees, got tab=%d sub=%d", app.tab, app.systemSub)
	}

	// Main worktree deletion blocked.
	_, cmd := app.Update(keyMsg("D"))
	if cmd != nil || app.toast == nil || !strings.Contains(app.toast.Text, "main") {
		t.Fatalf("expected main worktree deletion blocked, got toast=%+v", app.toast)
	}

	// Prepare and remove linked worktree.
	wtParent := filepath.Join(t.TempDir(), "wts")
	runCmd(app, app.cmdPrepareWorktree("feat/sys-wt", "main", "implement", "", wtParent))
	if len(app.worktrees) != 2 {
		t.Fatalf("expected 2 worktrees after prepare, got %d", len(app.worktrees))
	}
	linkedPath := app.activeWorktree
	runCmd(app, app.cmdRemoveWorktree(linkedPath, false))
	if len(app.worktrees) != 1 {
		t.Fatalf("expected 1 worktree after remove, got %d", len(app.worktrees))
	}

	// Checks sub-view: run checks (t) and record admission (R).
	_, cmd = app.Update(keyMsg("t"))
	runCmd(app, cmd)
	if !app.lastChecksOK || len(app.lastChecksRun) != 1 || !strings.Contains(app.lastChecksRun[0].Output, "check-passed") {
		t.Fatalf("expected passing check run, got ok=%v res=%+v", app.lastChecksOK, app.lastChecksRun)
	}
	_, cmd = app.Update(keyMsg("R"))
	runCmd(app, cmd)
	if len(app.admissions) != 1 {
		t.Fatalf("expected 1 recorded admission, got %+v", app.admissions)
	}

	// Live Events sub-view: SSE deduplication + reconnect alert pill.
	app.Update(SSEStateMsg{State: ctxclient.SSEReconnecting})
	if !strings.Contains(app.renderTopBar(), "SSE reconnecting") {
		t.Fatalf("expected SSE reconnecting alert in top bar: %s", app.renderTopBar())
	}
	app.Update(SSEStateMsg{State: ctxclient.SSEConnected})
	app.Update(SSEEventMsg{Event: contracts.Event{Seq: 10, Kind: contracts.EventProposalRejected, EntityID: "p1", Summary: "rejected"}})
	app.Update(SSEEventMsg{Event: contracts.Event{Seq: 10, Kind: contracts.EventProposalRejected, EntityID: "p1", Summary: "dup"}})
	app.Update(SSEEventMsg{Event: contracts.Event{Seq: 11, Kind: contracts.EventSpecUpdated, EntityID: "s1", Summary: "updated"}})
	if len(app.sseBuf) != 2 || app.sseSeq != 11 {
		t.Fatalf("expected 2 deduplicated SSE events up to seq 11, got len=%d seq=%d", len(app.sseBuf), app.sseSeq)
	}

	// Audit sub-view: renders redacted hashes/paths without bearer token; 'f' filters without conflicting with 'a'.
	app.systemSub = sysSubAudit
	app.syncDetailContent()
	auditOut := app.View().Content
	if !strings.Contains(auditOut, "abc12345") || strings.Contains(auditOut, "tok-admin-secret") {
		t.Fatalf("unexpected audit view output:\n%s", auditOut)
	}
	_, cmd = app.Update(keyMsg("f"))
	runCmd(app, cmd)
	if app.currentAuditDecisionFilter() != "deny" {
		t.Fatalf("expected audit decision filter 'deny' after 'f', got %s", app.currentAuditDecisionFilter())
	}

	// Sources sub-view: sync & republish.
	app.systemSub = sysSubSources
	runCmd(app, app.cmdSyncSources("main-repo", false))
	runCmd(app, app.cmdSyncSources("", true))
	if app.toast == nil || !strings.Contains(app.toast.Text, "Republished") {
		t.Fatalf("expected Republished toast, got %+v", app.toast)
	}

	// Offline degraded mode works without crashing.
	offline := NewApp(Config{
		ControlPlaneURL: "http://127.0.0.1:1",
		Token:           "tok-admin-secret",
		RepoDir:         env.git,
		DisableSSE:      true,
	})
	defer offline.Close()
	runCmd(offline, offline.cmdLoadHealth())
	runCmd(offline, offline.cmdLoadWorktrees())
	runCmd(offline, offline.cmdLoadChecksPlan())
	if offline.online {
		t.Fatal("expected offline mode when control-plane unreachable")
	}
	if !strings.Contains(offline.View().Content, "offline") {
		t.Fatalf("expected offline indicator in view:\n%s", offline.View().Content)
	}
}
