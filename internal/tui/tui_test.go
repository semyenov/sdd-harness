package tui

import (
	"context"
	"errors"
	"image/color"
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

type testEnv struct {
	ts   *httptest.Server
	repo *store.MemoryStore
	git  string
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()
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
		BodyText:      "# Auth Spec\n\nТребования авторизации RISKINT-168.",
		SourceVersion: "rev-1",
	})
	_, _, _ = repo.UpsertSpec(ctx, "auth", "RISKINT-168 Auth Spec", mat.ID, mat.BlobSHA256)
	_ = repo.UpsertSource(ctx, store.Source{ID: "src-git", Kind: "git", Name: "main-repo", Enabled: true})

	router, _ := api.NewRouter(api.Dependencies{
		Repo:    repo,
		Scanner: scanner,
		Enqueue: func(context.Context, string) error { return nil },
	})
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)

	gitDir := t.TempDir()
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = gitDir
		cmd.Env = append(os.Environ(),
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

	return &testEnv{ts: ts, repo: repo, git: gitDir}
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
		// Prevent infinite spinner tick recursion in synchronous test helper.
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

func TestTUIStartupAdaptiveThemePaletteOfflineAndNoTTY(t *testing.T) {
	env := setupTestEnv(t)

	app := NewApp(Config{
		ControlPlaneURL: env.ts.URL,
		Token:           "tok-admin-secret",
		RepoDir:         env.git,
		DisableSSE:      true,
	})
	defer app.Close()

	// Size + dark/light background color messages.
	app.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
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
	app.Update(SSEStateMsg{State: ctxclient.SSEConnected})

	v := app.View()
	if !v.AltScreen {
		t.Fatal("expected AltScreen enabled in Bubble Tea v2 View")
	}
	out := v.Content
	for _, want := range []string{"CP OK", "PG OK", "OV OK", "AliceAdmin", "admin", "[1] Workbench", "[2] Specs", "[3] Proposals", "[4] Verify", "[5] Search", "[6] Worktrees"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in rendered view:\n%s", want, out)
		}
	}
	if strings.Contains(out, "tok-admin-secret") {
		t.Fatal("raw bearer token must NEVER be printed in TUI output")
	}

	// Responsive compact resize down to 60x18 without panics.
	app.Update(tea.WindowSizeMsg{Width: 60, Height: 18})
	_ = app.View()
	app.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	// Command Palette Ctrl+K filtering & execution via composited overlay.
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
	if !strings.Contains(offline.View().Content, "CP offline") {
		t.Fatalf("expected CP offline badge in view:\n%s", offline.View().Content)
	}

	// Non-TTY guard returns ErrNoTTY with scripted guidance.
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer rPipe.Close()
	defer wPipe.Close()
	err = Run(Config{RepoDir: env.git}, rPipe, wPipe, false)
	if !errors.Is(err, ErrNoTTY) {
		t.Fatalf("expected ErrNoTTY for non-interactive pipes, got %v", err)
	}
}

func TestWorkbenchTasksPhaseDriftAndGit(t *testing.T) {
	env := setupTestEnv(t)
	if _, err := ctxclient.ScaffoldOpenSpecChange(env.git, "wb-change", "wb-cap", "WB Cap", "Testing workbench"); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.UpdateWorktreePhase(env.git, contracts.PhaseSpec); err != nil {
		t.Fatal(err)
	}
	// Mark worktree drifted in session.json.
	b, _ := ctxclient.LoadSessionBinding(env.git)
	b.SpecSlug = "auth"
	b.SpecDrifted = true
	_ = ctxclient.SaveSessionBinding(env.git, *b)

	app := NewApp(Config{
		ControlPlaneURL: env.ts.URL,
		Token:           "tok-admin-secret",
		RepoDir:         env.git,
		DisableSSE:      true,
	})
	defer app.Close()
	app.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	runCmd(app, app.cmdLoadHealth())
	runCmd(app, app.cmdLoadWorktrees())
	runCmd(app, app.cmdLoadLocalChanges())
	runCmd(app, app.cmdLoadGitStatus())

	// Toggle first task item via Space.
	_, cmd := app.Update(keyMsg("space"))
	runCmd(app, cmd)
	ch := app.activeLocalChange()
	if ch == nil || ch.DoneTasks != 1 {
		t.Fatalf("expected 1 done task after Space toggle, got %+v", ch)
	}

	// Switch phase spec -> implement.
	runCmd(app, app.cmdSwitchPhase(env.git, "implement"))
	b2, err := ctxclient.LoadSessionBinding(env.git)
	if err != nil || b2.Phase != contracts.PhaseImplement {
		t.Fatalf("expected implement phase, got %+v err=%v", b2, err)
	}

	// Sync drift clears SpecDrifted and writes .context/spec.md.
	_, cmd = app.Update(keyMsg("d"))
	runCmd(app, cmd)
	b3, err := ctxclient.LoadSessionBinding(env.git)
	if err != nil || b3.SpecDrifted || b3.SpecSlug != "auth" {
		t.Fatalf("expected cleared drift and synced spec auth, got %+v err=%v", b3, err)
	}

	// Switch Workbench to Git panel ([), inspect diff, merge-tree check (m), commit via native git.
	_, _ = app.Update(keyMsg("]"))
	if app.wbSub != 1 {
		t.Fatal("expected workbench sub-panel switched to Git")
	}
	if len(app.gitFiles) == 0 || strings.TrimSpace(app.gitDiffText) == "" {
		t.Fatalf("expected git files and diff preview, files=%d diff=%q", len(app.gitFiles), app.gitDiffText)
	}

	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "tester@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "tester@example.com")
	runCmd(app, app.cmdGitCommit(true, "add workbench change"))
	if len(app.gitFiles) != 0 {
		t.Fatalf("expected clean git status after commit, got %+v", app.gitFiles)
	}
	_, cmd = app.Update(keyMsg("m"))
	runCmd(app, cmd)
	if app.mergeTreeRes == nil || !app.mergeTreeRes.Clean {
		t.Fatalf("expected clean merge-tree check, got %+v", app.mergeTreeRes)
	}
}

func TestSpecsLocalScaffoldValidateArchiveAndRemoteApprove(t *testing.T) {
	env := setupTestEnv(t)
	app := NewApp(Config{
		ControlPlaneURL: env.ts.URL,
		Token:           "tok-admin-secret",
		RepoDir:         env.git,
		DisableSSE:      true,
	})
	defer app.Close()
	app.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	runCmd(app, app.cmdLoadHealth())
	runCmd(app, app.cmdLoadLocalChanges())

	// Switch to [2] Specs Local mode.
	_, _ = app.Update(keyMsg("2"))
	runCmd(app, app.cmdScaffoldSpec("my-spec", "my-cap", "My Spec", "Testing local flow"))
	if len(app.localChanges) != 1 || app.localChanges[0].Name != "my-spec" {
		t.Fatalf("expected scaffolded local change, got %+v", app.localChanges)
	}
	// Validate (v).
	_, cmd := app.Update(keyMsg("v"))
	runCmd(app, cmd)
	if !strings.Contains(app.localValidation, "OK") {
		t.Fatalf("expected OK validation, got %q", app.localValidation)
	}
	// Archive.
	runCmd(app, app.cmdArchiveSpec("my-spec"))
	if _, err := os.Stat(filepath.Join(env.git, "openspec", "specs", "my-cap", "spec.md")); err != nil {
		t.Fatalf("expected archived baseline spec, got %v", err)
	}

	// Switch to Remote mode (m) and verify SHA-256 approval modal + happy path + 409 conflict auto-reload.
	_, cmd = app.Update(keyMsg("m"))
	runCmd(app, cmd)
	if len(app.remoteSpecs) != 1 {
		t.Fatalf("expected 1 remote spec, got %+v", app.remoteSpecs)
	}
	sp := app.remoteSpecs[0]

	// Stale revision approval -> 409 conflict toast + auto-reload.
	runCmd(app, app.cmdApproveSpec(sp.Slug, "00000000deadbeef", sp.Revision))
	if app.toast == nil || !strings.Contains(app.toast.Text, "409 Conflict") {
		t.Fatalf("expected 409 conflict toast, got %+v", app.toast)
	}

	// Trigger A modal -> displays slug, revision, full SHA-256.
	_, _ = app.Update(keyMsg("A"))
	if app.modal == nil || app.modal.Kind != ModalApproveSpec || !strings.Contains(app.modal.Subtitle, sp.CurrentSHA256) {
		t.Fatalf("expected approve spec modal with full SHA, got %+v", app.modal)
	}
	_, _ = app.Update(keyMsg("esc"))

	// Exact SHA + revision approval succeeds.
	runCmd(app, app.cmdApproveSpec(sp.Slug, sp.CurrentSHA256, sp.Revision))
	if len(app.remoteSpecs) == 0 || app.remoteSpecs[0].Status != contracts.SpecApproved {
		t.Fatalf("expected approved remote spec, got %+v", app.remoteSpecs)
	}
}

func TestProposalsCreateSecret422ApproveRejectAndRBAC(t *testing.T) {
	env := setupTestEnv(t)

	// Member submits a valid proposal and a secret-bearing proposal (422 preserves draft).
	memberApp := NewApp(Config{
		ControlPlaneURL: env.ts.URL,
		Token:           "tok-member-secret",
		RepoDir:         env.git,
		DisableSSE:      true,
	})
	defer memberApp.Close()
	memberApp.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	runCmd(memberApp, memberApp.cmdLoadHealth())
	_, _ = memberApp.Update(keyMsg("3"))

	// Secret-bearing submission -> HTTP 422, draft preserved.
	memberApp.proposalDraft = ProposalDraft{Kind: "note", Title: "Leaky", Body: "-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----"}
	runCmd(memberApp, memberApp.cmdCreateProposal("note", "Leaky", memberApp.proposalDraft.Body))
	if memberApp.toast == nil || !strings.Contains(memberApp.toast.Text, "422") {
		t.Fatalf("expected 422 secret-scan toast, got %+v", memberApp.toast)
	}
	if memberApp.proposalDraft.Title != "Leaky" {
		t.Fatal("expected proposal draft preserved after 422 secret scan failure")
	}

	// Clean submission succeeds.
	runCmd(memberApp, memberApp.cmdCreateProposal("decision", "Use Charm v2", "Standardize on charm.land v2."))
	if len(memberApp.proposals) != 1 || memberApp.proposals[0].Status != contracts.ProposalPending {
		t.Fatalf("expected 1 pending proposal, got %+v", memberApp.proposals)
	}

	// Non-admin (member) pressing A or X cannot approve/reject.
	_, cmd := memberApp.Update(keyMsg("A"))
	if cmd != nil || memberApp.modal != nil || memberApp.toast == nil || !strings.Contains(memberApp.toast.Text, "Admin") {
		t.Fatalf("expected member approve blocked with RBAC toast, got modal=%v toast=%+v", memberApp.modal, memberApp.toast)
	}
	_, cmd = memberApp.Update(keyMsg("X"))
	if cmd != nil || memberApp.modal != nil {
		t.Fatalf("expected member reject blocked, got modal=%v", memberApp.modal)
	}

	// Admin approves first proposal and rejects a second proposal.
	adminApp := NewApp(Config{
		ControlPlaneURL: env.ts.URL,
		Token:           "tok-admin-secret",
		RepoDir:         env.git,
		DisableSSE:      true,
	})
	defer adminApp.Close()
	adminApp.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	runCmd(adminApp, adminApp.cmdLoadHealth())
	_, _ = adminApp.Update(keyMsg("3"))

	p1 := adminApp.proposals[0]
	runCmd(adminApp, adminApp.cmdApproveProposal(p1.ID, p1.BlobSHA256))
	if adminApp.toast == nil || !strings.Contains(adminApp.toast.Text, "Approved proposal") {
		t.Fatalf("expected approved proposal toast, got %+v", adminApp.toast)
	}

	runCmd(adminApp, adminApp.cmdCreateProposal("note", "Drop me", "Will be rejected."))
	if len(adminApp.proposals) != 1 {
		t.Fatalf("expected 1 pending proposal for rejection, got %+v", adminApp.proposals)
	}
	p2 := adminApp.proposals[0]
	runCmd(adminApp, adminApp.cmdRejectProposal(p2.ID, p2.BlobSHA256, "duplicate"))
	if adminApp.toast == nil || !strings.Contains(adminApp.toast.Text, "Rejected proposal") {
		t.Fatalf("expected rejected proposal toast, got %+v", adminApp.toast)
	}
}

func TestVerifyChecksAdmissionsSSEAuditSearchAndWorktrees(t *testing.T) {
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

	var launchedCmds []*exec.Cmd
	app := NewApp(Config{
		ControlPlaneURL: env.ts.URL,
		Token:           "tok-admin-secret",
		RepoDir:         env.git,
		DisableSSE:      true,
		NoAutoDaemon:    true,
		HookBin:         "/usr/local/bin/harness-hook",
		ExecProcess: func(cmd *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
			launchedCmds = append(launchedCmds, cmd)
			return func() tea.Msg { return fn(nil) }
		},
	})
	defer app.Close()
	app.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	runCmd(app, app.cmdLoadHealth())
	runCmd(app, app.cmdLoadWorktrees())
	runCmd(app, app.cmdLoadChecksPlan())

	// [4] Verify: run local .harness/checks.json (t) + record admission (R).
	_, _ = app.Update(keyMsg("4"))
	_, cmd := app.Update(keyMsg("t"))
	runCmd(app, cmd)
	if !app.lastChecksOK || len(app.lastChecksRun) != 1 || !strings.Contains(app.lastChecksRun[0].Output, "check-passed") {
		t.Fatalf("expected passing local check run, got ok=%v res=%+v", app.lastChecksOK, app.lastChecksRun)
	}
	_, cmd = app.Update(keyMsg("R"))
	runCmd(app, cmd)
	if len(app.admissions) != 1 {
		t.Fatalf("expected 1 recorded admission, got %+v", app.admissions)
	}

	// SSE live event updates feed + deduplicates + reconnect status.
	app.Update(SSEStateMsg{State: ctxclient.SSEReconnecting})
	if !strings.Contains(app.View().Content, "SSE reconnecting") {
		t.Fatal("expected SSE reconnecting indicator in header")
	}
	app.Update(SSEStateMsg{State: ctxclient.SSEConnected})
	app.Update(SSEEventMsg{Event: contracts.Event{Seq: 10, Kind: contracts.EventProposalRejected, EntityID: "p1", Summary: "rejected"}})
	app.Update(SSEEventMsg{Event: contracts.Event{Seq: 10, Kind: contracts.EventProposalRejected, EntityID: "p1", Summary: "dup"}})
	app.Update(SSEEventMsg{Event: contracts.Event{Seq: 11, Kind: contracts.EventSpecUpdated, EntityID: "s1", Summary: "updated"}})
	if len(app.sseBuf) != 2 || app.sseSeq != 11 {
		t.Fatalf("expected 2 deduplicated SSE events up to seq 11, got len=%d seq=%d", len(app.sseBuf), app.sseSeq)
	}

	// Verify Audit sub-view renders hashes/paths without bearer token.
	app.verifySub = 3
	app.syncDetailContent()
	auditOut := app.View().Content
	if !strings.Contains(auditOut, "abc12345") || strings.Contains(auditOut, "tok-admin-secret") {
		t.Fatalf("unexpected audit view output:\n%s", auditOut)
	}

	// [5] Search with zone=confirmed + Sources sync & republish.
	_, _ = app.Update(keyMsg("5"))
	_, _ = app.Update(keyMsg("z")) // all -> confirmed
	if app.currentSearchZone() != "confirmed" {
		t.Fatalf("expected confirmed zone, got %s", app.currentSearchZone())
	}
	runCmd(app, app.cmdSearch("RISKINT-168"))
	if len(app.searchHits) != 1 || app.searchHits[0].VikingURI != "viking://resources/specs/auth/spec.md" {
		t.Fatalf("unexpected search hits: %+v", app.searchHits)
	}
	runCmd(app, app.cmdSyncSources("main-repo", false))
	runCmd(app, app.cmdSyncSources("", true))
	if app.toast == nil || !strings.Contains(app.toast.Text, "Republished") {
		t.Fatalf("expected republished toast, got %+v", app.toast)
	}

	// [6] Worktrees: prepare linked worktree, launch agy/codex/pigo via ExecProcess, guard main removal, remove linked.
	_, _ = app.Update(keyMsg("6"))
	wtParent := filepath.Join(t.TempDir(), "wts")
	runCmd(app, app.cmdPrepareWorktree("feat/tui-wt", "main", "implement", "auth", wtParent))
	if len(app.worktrees) != 2 {
		t.Fatalf("expected 2 worktrees after prepare, got %+v", app.worktrees)
	}
	linkedPath := app.activeWorktree
	for _, agent := range []string{"agy", "codex", "pigo"} {
		runCmd(app, app.cmdLaunchAgent(agent, linkedPath))
	}
	if len(launchedCmds) != 3 {
		t.Fatalf("expected 3 agent ExecProcess commands, got %d", len(launchedCmds))
	}

	// Attempting to delete main worktree is blocked.
	app.wtCursor = 0
	_, cmd = app.Update(keyMsg("D"))
	if cmd != nil || app.toast == nil || !strings.Contains(app.toast.Text, "main") {
		t.Fatalf("expected main worktree deletion blocked, got toast=%+v", app.toast)
	}

	// Remove clean linked worktree succeeds.
	runCmd(app, app.cmdRemoveWorktree(linkedPath, false))
	if len(app.worktrees) != 1 {
		t.Fatalf("expected 1 worktree after removing linked worktree, got %+v", app.worktrees)
	}
}
