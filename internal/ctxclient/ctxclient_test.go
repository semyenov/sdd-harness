package ctxclient_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func setupControlPlane(t *testing.T) (*httptest.Server, *store.MemoryStore) {
	t.Helper()
	repo := store.NewMemoryStore()
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("tok-member"), Active: true})

	mat, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/auth/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/auth/spec.md",
		Title:       "Auth Spec",
		BodyText:    "# Auth Spec\n\nRISKINT-99 requirements.",
	})
	_, _, _ = repo.UpsertSpec(ctx, "auth", "Auth Spec", mat.ID, mat.BlobSHA256)
	_ = repo.UpsertSource(ctx, store.Source{ID: "src-1", Kind: "git", Name: "main-repo", Enabled: true})

	router, _ := api.NewRouter(api.Dependencies{
		Repo:    repo,
		Scanner: scanner,
		Enqueue: func(context.Context, string) error { return nil },
	})
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	return ts, repo
}

func TestHTTPClientAllEndpoints(t *testing.T) {
	t.Parallel()
	ts, repo := setupControlPlane(t)
	ctx := context.Background()
	admin := ctxclient.New(ts.URL, "tok-admin")

	health, err := admin.Health(ctx)
	if err != nil || !health.PostgresOK || health.Status != "ok" {
		t.Fatalf("health failed: %+v err=%v", health, err)
	}
	me, err := admin.Me(ctx)
	if err != nil || me.Role != contracts.RoleAdmin {
		t.Fatalf("me failed: %+v err=%v", me, err)
	}

	specs, err := admin.ListSpecs(ctx)
	if err != nil || len(specs) != 1 {
		t.Fatalf("list specs failed: %+v err=%v", specs, err)
	}
	sp, err := admin.GetSpec(ctx, "auth")
	if err != nil || !strings.Contains(sp.BodyText, "RISKINT-99") {
		t.Fatalf("get spec failed: %+v err=%v", sp, err)
	}
	approvedSpec, err := admin.ApproveSpec(ctx, "auth", sp.CurrentSHA256, sp.Revision)
	if err != nil || approvedSpec.Status != contracts.SpecApproved {
		t.Fatalf("approve spec failed: %+v err=%v", approvedSpec, err)
	}

	// Создание и отклонение предложения.
	pr, err := admin.CreateProposal(ctx, ctxclient.CreateProposalRequest{
		SpecID: sp.ID,
		Kind:   contracts.ProposalNote,
		Title:  "Test note",
		Body:   "Clean note body.",
	})
	if err != nil || pr.Status != contracts.ProposalPending {
		t.Fatalf("create proposal failed: %+v err=%v", pr, err)
	}
	rej, err := admin.RejectProposal(ctx, pr.ID, pr.BlobSHA256, "superseded")
	if err != nil || rej.Status != contracts.ProposalRejected {
		t.Fatalf("reject proposal failed: %+v err=%v", rej, err)
	}
	listed, err := admin.ListProposals(ctx, contracts.ProposalRejected)
	if err != nil || len(listed) != 1 {
		t.Fatalf("list proposals failed: %+v err=%v", listed, err)
	}

	// Поиск + источники + синхронизация.
	hits, err := admin.Search(ctx, "RISKINT-99", "confirmed", "", 10)
	if err != nil || len(hits) != 1 {
		t.Fatalf("search failed: %+v err=%v", hits, err)
	}
	srcs, err := admin.ListSources(ctx)
	if err != nil || len(srcs) != 1 {
		t.Fatalf("list sources failed: %+v err=%v", srcs, err)
	}
	syncRes, err := admin.SyncSources(ctx, ctxclient.SyncSourcesRequest{SourceName: "main-repo"})
	if err != nil || !syncRes.Queued {
		t.Fatalf("sync sources failed: %+v err=%v", syncRes, err)
	}

	// Admissions + аудит.
	adm, err := admin.RecordAdmission(ctx, contracts.Admission{
		SessionID:    "sess-1",
		RepoName:     "sdd-harness",
		BranchName:   "main",
		CommitSHA:    "1234567890ab",
		SpecID:       sp.ID,
		SpecSHA256:   sp.CurrentSHA256,
		ChecksPassed: true,
		Checks:       []contracts.CheckResult{{Name: "go-test", Passed: true}},
	})
	if err != nil || adm.ID == "" {
		t.Fatalf("record admission failed: %+v err=%v", adm, err)
	}
	adms, err := admin.ListAdmissions(ctx, sp.ID, 10)
	if err != nil || len(adms) != 1 {
		t.Fatalf("list admissions failed: %+v err=%v", adms, err)
	}

	_ = repo.InsertAuditEvents(ctx, []contracts.AuditEvent{
		{ActorID: "dev-1", AgentKind: "agy", SessionID: "sess-1", Phase: contracts.PhaseImplement, HookEvent: "pre_tool", Decision: "deny", Reason: "blocked"},
	})
	audits, err := admin.ListAuditEvents(ctx, "sess-1", "deny", 10)
	if err != nil || len(audits) != 1 {
		t.Fatalf("list audit failed: %+v err=%v", audits, err)
	}

	backlog, err := admin.ListEventsOnce(ctx, 0)
	if err != nil || len(backlog) == 0 {
		t.Fatalf("list events once failed: len=%d err=%v", len(backlog), err)
	}
}

func TestSSEReconnectWithLastEventID(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int32
	var seenLastID string
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempt := attempts.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		if attempt == 1 {
			fmt.Fprint(w, "id: 10\nevent: sdd\ndata: {\"seq\":10,\"kind\":\"spec.updated\",\"entity_id\":\"e1\",\"summary\":\"first\"}\n\n")
			flusher.Flush()
			return // Разрываем соединение, чтобы инициировать переподключение.
		}
		mu.Lock()
		seenLastID = r.Header.Get("Last-Event-ID")
		mu.Unlock()
		// Повторно отправляем seq 10 (должно быть дедуплицировано) и отправляем новое seq 11.
		fmt.Fprint(w, "id: 10\nevent: sdd\ndata: {\"seq\":10,\"kind\":\"spec.updated\",\"entity_id\":\"e1\",\"summary\":\"dup\"}\n\n")
		fmt.Fprint(w, "id: 11\nevent: sdd\ndata: {\"seq\":11,\"kind\":\"proposal.rejected\",\"entity_id\":\"e2\",\"summary\":\"second\"}\n\n")
		flusher.Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var evMu sync.Mutex
	var got []contracts.Event
	var states []ctxclient.SSEState

	done := make(chan struct{})
	client := ctxclient.New(srv.URL, "tok")
	go func() {
		defer close(done)
		client.StreamEvents(ctx, ctxclient.SSEOptions{
			Since:          0,
			InitialBackoff: 20 * time.Millisecond,
			MaxBackoff:     50 * time.Millisecond,
			OnState: func(st ctxclient.SSEState, _ error) {
				evMu.Lock()
				states = append(states, st)
				evMu.Unlock()
			},
			OnEvent: func(ev contracts.Event) {
				evMu.Lock()
				got = append(got, ev)
				if len(got) >= 2 {
					cancel()
				}
				evMu.Unlock()
			},
		})
	}()
	<-done

	evMu.Lock()
	defer evMu.Unlock()
	if len(got) != 2 || got[0].Seq != 10 || got[1].Seq != 11 {
		t.Fatalf("expected deduplicated seqs [10, 11], got %+v", got)
	}
	mu.Lock()
	lastID := seenLastID
	mu.Unlock()
	if lastID != "10" {
		t.Fatalf("expected reconnect Last-Event-ID=10, got %q", lastID)
	}
	sawReconnecting := false
	for _, st := range states {
		if st == ctxclient.SSEReconnecting {
			sawReconnecting = true
		}
	}
	if !sawReconnecting {
		t.Fatalf("expected SSEReconnecting state transition, got %v", states)
	}
}

func TestSSEReplayGapBoundaryAndTerminalAuthError(t *testing.T) {
	t.Parallel()
	// 1. 409 replay_gap с boundary=50 и epoch=e2 переводит клиента на Last-Event-ID=50 и Stream-Epoch=e2.
	var mu sync.Mutex
	var calls int
	var secondLastID, secondEpoch string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		attempt := calls
		if attempt == 2 {
			secondLastID = r.Header.Get("Last-Event-ID")
			secondEpoch = r.Header.Get("Stream-Epoch")
		}
		mu.Unlock()
		if attempt == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"replay_gap","epoch":"e2","boundary":"50"}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Stream-Epoch", "e2")
		flusher, _ := w.(http.Flusher)
		_, _ = fmt.Fprint(w, "id: 51\nevent: action_page.responded\ndata: {\"seq\":51,\"kind\":\"action_page.responded\",\"entity_id\":\"p1\"}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var got []contracts.Event
	client := ctxclient.New(srv.URL, "tok")
	client.StreamEvents(ctx, ctxclient.SSEOptions{
		Since:          0,
		InitialBackoff: 15 * time.Millisecond,
		MaxBackoff:     30 * time.Millisecond,
		OnEvent: func(ev contracts.Event) {
			got = append(got, ev)
			cancel()
		},
	})
	if len(got) != 1 || got[0].Seq != 51 {
		t.Fatalf("expected event seq 51 after replay_gap recovery, got %+v", got)
	}
	mu.Lock()
	if secondLastID != "50" || secondEpoch != "e2" {
		mu.Unlock()
		t.Fatalf("expected reconnect with Last-Event-ID=50 Stream-Epoch=e2, got id=%q epoch=%q", secondLastID, secondEpoch)
	}
	mu.Unlock()

	// 2. Терминальная ошибка 401 завершает StreamEvents без бесконечного ретрая.
	unauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer unauthSrv.Close()

	var terminalErr error
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	ctxclient.New(unauthSrv.URL, "bad").StreamEvents(ctx2, ctxclient.SSEOptions{
		InitialBackoff: 10 * time.Millisecond,
		OnState: func(st ctxclient.SSEState, err error) {
			if st == ctxclient.SSEDisconnected && err != nil {
				terminalErr = err
			}
		},
	})
	if terminalErr == nil || !ctxclient.IsStatus(terminalErr, 401) {
		t.Fatalf("expected immediate 401 terminal disconnect error, got %v", terminalErr)
	}
}

func initTempGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-m", "initial commit")
	return dir
}

func TestGitWorktreeOpenSpecAndAgentCommand(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repoDir := initTempGitRepo(t)
	wtParent := filepath.Join(t.TempDir(), "worktrees")

	// Подготавливаем связанный worktree через нативный git.
	res, err := ctxclient.PrepareWorktree(ctx, nil, ctxclient.PrepareWorktreeOptions{
		Repo:    repoDir,
		Branch:  "feat/tui-test",
		BaseRef: "main",
		Dir:     wtParent,
		Phase:   contracts.PhaseSpec,
		Actor:   "dev-1",
	})
	if err != nil {
		t.Fatalf("PrepareWorktree: %v", err)
	}

	// ListWorktrees обнаруживает основной + связанный worktree с фазой сессии.
	wts, err := ctxclient.ListWorktrees(ctx, repoDir, "")
	if err != nil || len(wts) != 2 {
		t.Fatalf("expected 2 worktrees, got len=%d err=%v", len(wts), err)
	}
	var linked *ctxclient.WorktreeInfo
	for i := range wts {
		if !wts[i].IsMain {
			linked = &wts[i]
		}
	}
	if linked == nil || linked.Branch != "feat/tui-test" || linked.Session == nil || linked.Session.Phase != contracts.PhaseSpec {
		t.Fatalf("unexpected linked worktree metadata: %+v", linked)
	}

	// Переключаем фазу в implement и проверяем .context/session.json + чистый git status.
	updated, err := ctxclient.UpdateWorktreePhase(res.TargetDir, contracts.PhaseImplement)
	if err != nil || updated.Phase != contracts.PhaseImplement {
		t.Fatalf("UpdateWorktreePhase failed: %+v err=%v", updated, err)
	}
	statusFiles, err := ctxclient.GitStatus(ctx, res.TargetDir)
	if err != nil || len(statusFiles) != 0 {
		t.Fatalf("expected clean git status after phase switch, got %+v err=%v", statusFiles, err)
	}

	// SyncWorktreeContext с control-plane закрепляет спецификацию и сбрасывает дрейф.
	ts, repo := setupControlPlane(t)
	_, _, _ = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "team:proposal:adr-007",
		Zone:        contracts.ZoneTeam,
		VikingURI:   "viking://resources/team/decisions/adr-007-auth.md",
		Title:       "ADR-007 Auth Token Rotation",
		BodyText:    "# ADR-007\n\nRotate bearer tokens quarterly.",
	})
	cl := ctxclient.New(ts.URL, "tok-admin")
	synced, err := ctxclient.SyncWorktreeContext(ctx, cl, res.TargetDir, "auth")
	if err != nil || synced.SpecSlug != "auth" || synced.SpecDrifted {
		t.Fatalf("SyncWorktreeContext failed: %+v err=%v", synced, err)
	}

	// Генерируем каркас изменения OpenSpec, валидируем, разбираем/переключаем tasks.md, архивируем.
	changeDir, err := ctxclient.ScaffoldOpenSpecChange(res.TargetDir, "demo-change", "demo-cap", "Demo Capability", "Testing scaffold")
	if err != nil {
		t.Fatalf("ScaffoldOpenSpecChange: %v", err)
	}
	if issues := openspec.ValidateChange(res.TargetDir, "demo-change"); len(issues) > 0 {
		t.Fatalf("scaffolded change invalid: %v", issues)
	}
	tasksPath := filepath.Join(changeDir, "tasks.md")
	tasks, err := ctxclient.ParseTasksFile(tasksPath)
	if err != nil || len(tasks) != 2 || tasks[0].Checked {
		t.Fatalf("unexpected parsed tasks: %+v err=%v", tasks, err)
	}
	toggled, err := ctxclient.ToggleTaskFile(tasksPath, 0)
	if err != nil || !toggled[0].Checked {
		t.Fatalf("toggle task failed: %+v err=%v", toggled, err)
	}

	// Проверка GitStatus + GitDiff + GitCommit + GitMergeTreeCheck.
	files, err := ctxclient.GitStatus(ctx, res.TargetDir)
	if err != nil || len(files) == 0 {
		t.Fatalf("expected modified/untracked files, got %+v err=%v", files, err)
	}
	diffText, err := ctxclient.GitDiff(ctx, res.TargetDir, files[0].Path)
	if err != nil || strings.TrimSpace(diffText) == "" {
		t.Fatalf("expected non-empty diff/preview, got %q err=%v", diffText, err)
	}

	// Защита удаления грязного worktree блокирует без forceDirty.
	if err := ctxclient.RemoveWorktree(ctx, repoDir, res.TargetDir, false); !errors.Is(err, ctxclient.ErrWorktreeDirty) {
		t.Fatalf("expected ErrWorktreeDirty, got %v", err)
	}
	// Защита удаления основного worktree блокирует всегда.
	if err := ctxclient.RemoveWorktree(ctx, repoDir, repoDir, true); !errors.Is(err, ctxclient.ErrMainWorktree) {
		t.Fatalf("expected ErrMainWorktree, got %v", err)
	}

	// Коммит использует git-окружение автора из TestMain.
	sha, err := ctxclient.GitCommit(ctx, res.TargetDir, true, nil, "add demo change")
	if err != nil || len(sha) < 7 {
		t.Fatalf("GitCommit failed: sha=%q err=%v", sha, err)
	}

	mt, err := ctxclient.GitMergeTreeCheck(ctx, res.TargetDir, "main")
	if err != nil || !mt.Clean {
		t.Fatalf("expected clean merge-tree, got %+v err=%v", mt, err)
	}

	// BuildAgentCommand записывает исключенные из git хуки и конфиги MCP для agy, codex, pigo.
	for _, agent := range []string{"agy", "codex", "pigo"} {
		cmd, err := ctxclient.BuildAgentCommand(ctxclient.AgentLaunchOptions{
			Agent:            agent,
			WorkDir:          res.TargetDir,
			SockPath:         "/tmp/test-harnessd.sock",
			ControlPlaneURL:  ts.URL,
			Token:            "tok-admin",
			OpenVikingURL:    "http://127.0.0.1:1933",
			OpenVikingAPIKey: "ov-test",
			HookBin:          "/usr/local/bin/harness-hook",
			NoAutoStart:      true,
		})
		if err != nil || cmd.Dir != res.TargetDir {
			t.Fatalf("BuildAgentCommand(%s) failed: cmd=%v err=%v", agent, cmd, err)
		}
	}
	for _, rel := range []string{".agents/mcp_config.json", ".codex/config.toml", ".pi-go/config.json"} {
		raw, err := os.ReadFile(filepath.Join(res.TargetDir, rel))
		if err != nil || !strings.Contains(string(raw), "/mcp") {
			t.Fatalf("expected MCP config in %s, err=%v body=%q", rel, err, string(raw))
		}
		if rel == ".pi-go/config.json" && !strings.Contains(string(raw), "--agent=pigo --event=before_turn") {
			t.Fatalf("expected before_turn hook in %s, got:\n%s", rel, string(raw))
		}
	}
	if rulesRaw, err := os.ReadFile(filepath.Join(res.TargetDir, ".codex", "rules", "ctx.rules")); err != nil || !strings.Contains(string(rulesRaw), `prefix_rule(pattern=["ctx", "agent"], decision="allow")`) {
		t.Fatalf("expected Codex auto-allow rules for ctx agent, err=%v body=%q", err, string(rulesRaw))
	}
	// SyncWorktreeContext наполняет .context/materials/ из пакета контекста control-plane.
	if _, err := ctxclient.SyncWorktreeContext(ctx, cl, res.TargetDir, "auth"); err != nil {
		t.Fatalf("SyncWorktreeContext: %v", err)
	}
	matEntries, err := os.ReadDir(filepath.Join(res.TargetDir, ".ctx", "materials"))
	if err != nil || len(matEntries) == 0 {
		t.Fatalf("expected materialized files in .ctx/materials, got %v err=%v", matEntries, err)
	}
	// Хуки, конфиги MCP и .context/materials/ остаются исключенными из git.
	postHookStatus, err := ctxclient.GitStatus(ctx, res.TargetDir)
	if err != nil || len(postHookStatus) != 0 {
		t.Fatalf("expected clean git status after writing hooks/MCP/context, got %+v err=%v", postHookStatus, err)
	}

	// Чистый связанный worktree удаляется без ошибок.
	if err := ctxclient.RemoveWorktree(ctx, repoDir, res.TargetDir, false); err != nil {
		t.Fatalf("RemoveWorktree clean failed: %v", err)
	}
}

func TestUpdateWorktreePhaseBindsNamedLocalOpenSpecWithoutOverwritingHubSpec(t *testing.T) {
	t.Parallel()
	repoDir := initTempGitRepo(t)
	if _, err := ctxclient.ScaffoldOpenSpecChange(repoDir, "fix-tui", "fix-tui", "Fix TUI", "Improve operator UX"); err != nil {
		t.Fatalf("ScaffoldOpenSpecChange: %v", err)
	}
	if _, err := ctxclient.UpdateWorktreePhase(repoDir, contracts.PhaseSpec); err != nil {
		t.Fatalf("UpdateWorktreePhase spec: %v", err)
	}
	b, err := ctxclient.LoadSessionBinding(repoDir)
	if err != nil {
		t.Fatalf("LoadSessionBinding: %v", err)
	}
	b.SpecSlug = "fix-tui"
	b.SpecApproved = false
	b.SpecSHA256 = ""
	if err := ctxclient.SaveSessionBinding(repoDir, *b); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	updated, err := ctxclient.UpdateWorktreePhase(repoDir, contracts.PhaseImplement)
	if err != nil {
		t.Fatalf("UpdateWorktreePhase implement: %v", err)
	}
	if !updated.SpecApproved || updated.SpecSHA256 == "" || updated.SpecSlug != "fix-tui" {
		t.Fatalf("expected named local OpenSpec fix-tui to be approved and bound, got %+v", updated)
	}
	if raw, err := os.ReadFile(filepath.Join(repoDir, ".ctx", "spec.md")); err != nil || len(raw) == 0 {
		t.Fatalf("expected .ctx/spec.md to be materialized, err=%v len=%d", err, len(raw))
	}

	// Закрепленный в хабе slug без соответствующего локального openspec/changes/<slug> не должен перезаписываться.
	b.SpecSlug = "auth"
	b.SpecApproved = false
	b.SpecSHA256 = ""
	if err := ctxclient.SaveSessionBinding(repoDir, *b); err != nil {
		t.Fatalf("SaveSessionBinding hub slug: %v", err)
	}
	hubUpdated, err := ctxclient.UpdateWorktreePhase(repoDir, contracts.PhaseImplement)
	if err != nil {
		t.Fatalf("UpdateWorktreePhase hub: %v", err)
	}
	if hubUpdated.SpecSlug != "auth" {
		t.Fatalf("expected hub SpecSlug auth to be preserved, got %+v", hubUpdated)
	}
}

func TestBuildAgentCommandReconcilesStaleImplementSession(t *testing.T) {
	t.Parallel()
	// Случай 1: устаревшая сессия implement с валидным локальным OpenSpec автоматически привязывает SHA спецификации.
	repoWithSpec := initTempGitRepo(t)
	if _, err := ctxclient.ScaffoldOpenSpecChange(repoWithSpec, "task-ctx", "task-ctx", "Task Context", "Test"); err != nil {
		t.Fatalf("ScaffoldOpenSpecChange: %v", err)
	}
	if err := ctxclient.SaveSessionBinding(repoWithSpec, harness.SessionBinding{
		SessionID:    "sess-stale-1",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repoWithSpec,
		Phase:        contracts.PhaseImplement,
		SpecApproved: false,
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}
	if _, err := ctxclient.BuildAgentCommand(ctxclient.AgentLaunchOptions{
		Agent:       "agy",
		WorkDir:     repoWithSpec,
		SockPath:    "/tmp/test-harnessd.sock",
		HookBin:     "/usr/local/bin/harness-hook",
		NoAutoStart: true,
	}); err != nil {
		t.Fatalf("BuildAgentCommand with local spec: %v", err)
	}
	b1, err := ctxclient.LoadSessionBinding(repoWithSpec)
	if err != nil || b1.Phase != contracts.PhaseImplement || !b1.SpecApproved || b1.SpecSlug != "task-ctx" || b1.SpecSHA256 == "" {
		t.Fatalf("expected stale implement session to auto-bind local spec, got %+v err=%v", b1, err)
	}

	// Случай 2: устаревшая сессия implement вообще без спецификации безопасно откатывается в фазу spec.
	repoNoSpec := initTempGitRepo(t)
	if err := ctxclient.SaveSessionBinding(repoNoSpec, harness.SessionBinding{
		SessionID:    "sess-stale-2",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repoNoSpec,
		Phase:        contracts.PhaseImplement,
		SpecApproved: false,
	}); err != nil {
		t.Fatalf("SaveSessionBinding no spec: %v", err)
	}
	if _, err := ctxclient.BuildAgentCommand(ctxclient.AgentLaunchOptions{
		Agent:       "agy",
		WorkDir:     repoNoSpec,
		SockPath:    "/tmp/test-harnessd.sock",
		HookBin:     "/usr/local/bin/harness-hook",
		NoAutoStart: true,
	}); err != nil {
		t.Fatalf("BuildAgentCommand no spec: %v", err)
	}
	b2, err := ctxclient.LoadSessionBinding(repoNoSpec)
	if err != nil || b2.Phase != contracts.PhaseSpec {
		t.Fatalf("expected stale implement session without spec to fall back to spec phase, got %+v err=%v", b2, err)
	}
}

func TestScaffoldOpenSpecChangeInfersUnambiguousExistingCapability(t *testing.T) {
	t.Parallel()
	repoDir := initTempGitRepo(t)
	for _, capName := range []string{"docker-runtime-and-proxy", "operator-tui", "tui-cli"} {
		if err := os.MkdirAll(filepath.Join(repoDir, "openspec", "specs", capName), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Однозначное совпадение ("docker") сопоставляется с существующей возможностью docker-runtime-and-proxy.
	dir1, err := ctxclient.ScaffoldOpenSpecChange(repoDir, "fix-docker", "", "Fix Docker", "Improve cache")
	if err != nil {
		t.Fatalf("ScaffoldOpenSpecChange fix-docker: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir1, "specs", "docker-runtime-and-proxy", "spec.md")); err != nil {
		t.Fatalf("expected inferred capability docker-runtime-and-proxy, err=%v", err)
	}

	// Неоднозначное совпадение ("tui" подходит и для operator-tui, и для tui-cli) откатывается к slug.
	dir2, err := ctxclient.ScaffoldOpenSpecChange(repoDir, "fix-tui", "", "Fix TUI", "Improve UX")
	if err != nil {
		t.Fatalf("ScaffoldOpenSpecChange fix-tui: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir2, "specs", "fix-tui", "spec.md")); err != nil {
		t.Fatalf("expected ambiguous slug to keep fix-tui fallback, err=%v", err)
	}
}

func TestUpdateWorktreePhaseRebindsArchivedSpecAndHandlesAmbiguity(t *testing.T) {
	t.Parallel()
	repoDir := initTempGitRepo(t)
	if err := os.MkdirAll(filepath.Join(repoDir, "openspec", "changes", "archive", "2026-12-04-old-spec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.ScaffoldOpenSpecChange(repoDir, "new-spec", "new-spec", "New Spec", "Add feature"); err != nil {
		t.Fatalf("ScaffoldOpenSpecChange new-spec: %v", err)
	}
	if err := ctxclient.SaveSessionBinding(repoDir, harness.SessionBinding{
		SessionID:    "sess-arch",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repoDir,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "old-spec",
		SpecApproved: false,
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	// Единственное активное изменение автоматически заменяет архивный slug.
	updated, err := ctxclient.UpdateWorktreePhase(repoDir, contracts.PhaseImplement)
	if err != nil {
		t.Fatalf("UpdateWorktreePhase rebind: %v", err)
	}
	if updated.SpecSlug != "new-spec" || !updated.SpecApproved || updated.SpecSHA256 == "" {
		t.Fatalf("expected auto-rebind to new-spec, got %+v", updated)
	}

	// При нескольких активных изменениях и архивном slug требуется явный --spec.
	if _, err := ctxclient.ScaffoldOpenSpecChange(repoDir, "second-spec", "second-spec", "Second Spec", "Add second"); err != nil {
		t.Fatalf("ScaffoldOpenSpecChange second-spec: %v", err)
	}
	if err := ctxclient.SaveSessionBinding(repoDir, harness.SessionBinding{
		SessionID:    "sess-arch",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repoDir,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "old-spec",
		SpecApproved: false,
	}); err != nil {
		t.Fatalf("SaveSessionBinding ambiguous: %v", err)
	}
	if _, err := ctxclient.UpdateWorktreePhase(repoDir, contracts.PhaseImplement); err == nil || !strings.Contains(err.Error(), "--spec") {
		t.Fatalf("expected ambiguity error mentioning --spec, got %v", err)
	}
	stillSpec, err := ctxclient.LoadSessionBinding(repoDir)
	if err != nil || stillSpec.Phase != contracts.PhaseSpec {
		t.Fatalf("expected session phase to stay spec after error, got %+v err=%v", stillSpec, err)
	}

	// Явный --spec выбирает запрошенное активное изменение.
	chosen, err := ctxclient.UpdateWorktreePhaseWithSpec(repoDir, contracts.PhaseImplement, "second-spec")
	if err != nil {
		t.Fatalf("UpdateWorktreePhaseWithSpec: %v", err)
	}
	if chosen.SpecSlug != "second-spec" || !chosen.SpecApproved || chosen.Phase != contracts.PhaseImplement {
		t.Fatalf("expected explicit second-spec binding, got %+v", chosen)
	}
}

func TestClearArchivedSpecBindingAndPreserveMaterials(t *testing.T) {
	t.Parallel()
	repoDir := initTempGitRepo(t)
	if _, err := ctxclient.ScaffoldOpenSpecChange(repoDir, "demo-spec", "demo-spec", "Demo Spec", "Test"); err != nil {
		t.Fatalf("ScaffoldOpenSpecChange: %v", err)
	}
	if err := ctxclient.SaveSessionBinding(repoDir, harness.SessionBinding{
		SessionID:    "sess-mat",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repoDir,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "demo-spec",
		SpecApproved: false,
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}
	if _, err := harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot: repoDir,
		SessionID:    "sess-mat",
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "demo-spec",
		SpecTitle:    "Demo Spec",
		SpecBody:     "# Demo\n",
		Materials: []harness.ContextMaterial{
			{Ref: "m1", Title: "Guide", Source: "git", SHA256: "1234567890abcdef", Body: "content"},
		},
	}); err != nil {
		t.Fatalf("MaterializeContext: %v", err)
	}

	// Переключение фазы на той же спецификации сохраняет .context/materials/.
	if _, err := ctxclient.UpdateWorktreePhase(repoDir, contracts.PhaseImplement); err != nil {
		t.Fatalf("UpdateWorktreePhase implement: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".ctx", "materials", "01-guide.md")); err != nil {
		t.Fatalf("expected preserved material after phase switch: %v", err)
	}

	// ClearArchivedSpecBinding игнорирует несовпадающий slug.
	cleared, err := ctxclient.ClearArchivedSpecBinding(repoDir, "other-spec")
	if err != nil || cleared {
		t.Fatalf("expected non-matching archive clear to be no-op, cleared=%v err=%v", cleared, err)
	}

	// ClearArchivedSpecBinding сбрасывает совпадающий архивный slug в фазу spec.
	cleared, err = ctxclient.ClearArchivedSpecBinding(repoDir, "demo-spec")
	if err != nil || !cleared {
		t.Fatalf("expected matching archive clear to succeed, cleared=%v err=%v", cleared, err)
	}
	after, err := ctxclient.LoadSessionBinding(repoDir)
	if err != nil {
		t.Fatalf("LoadSessionBinding: %v", err)
	}
	if after.Phase != contracts.PhaseSpec || after.SpecSlug != "" || after.SpecApproved || after.SpecSHA256 != "" {
		t.Fatalf("expected cleared spec binding in spec phase, got %+v", after)
	}
}

func TestHelperHarnessSocketListener(t *testing.T) {
	t.Parallel()
	if os.Getenv("SDD_TEST_HELPER_SOCKET") != "1" {
		return
	}
	sock := os.Getenv("SDD_HARNESS_SOCK")
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen %s: %v", sock, err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(sock); err != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestBuildAgentCommandRestartsStaleHarnessSocket(t *testing.T) {
	t.Parallel()
	repoDir := initTempGitRepo(t)
	sockDir, err := os.MkdirTemp("/tmp", "sdd-sock-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })

	sockPath := filepath.Join(sockDir, "harnessd.sock")
	if err := os.WriteFile(sockPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if ctxclient.IsHarnessDaemonReachable(sockPath) {
		t.Fatal("expected stale socket file to be unreachable")
	}

	helperScript := filepath.Join(sockDir, "fake-harnessd.sh")
	script := fmt.Sprintf("#!/bin/sh\nSDD_TEST_HELPER_SOCKET=1 exec %q -test.run=^TestHelperHarnessSocketListener$\n", os.Args[0])
	if err := os.WriteFile(helperScript, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := ctxclient.BuildAgentCommand(ctxclient.AgentLaunchOptions{
		Agent:       "agy",
		WorkDir:     repoDir,
		SockPath:    sockPath,
		HarnessDBin: helperScript,
		HookBin:     "/usr/local/bin/harness-hook",
		NoAutoStart: false,
	}); err != nil {
		t.Fatalf("BuildAgentCommand should restart stale harnessd socket: %v", err)
	}
	if !ctxclient.IsHarnessDaemonReachable(sockPath) {
		t.Fatal("expected restarted harnessd socket to be reachable")
	}
}

func TestWriteWorktreeMCPPreservesExistingCredentials(t *testing.T) {
	t.Parallel()
	repoDir := initTempGitRepo(t)
	if err := ctxclient.WriteWorktreeMCP(repoDir, "pigo", "http://127.0.0.1:8799", "tok-cp", "http://127.0.0.1:1933", "tok-ov"); err != nil {
		t.Fatalf("initial WriteWorktreeMCP(pigo): %v", err)
	}
	if err := ctxclient.WriteWorktreeMCP(repoDir, "pigo", "http://127.0.0.1:8799", "", "http://127.0.0.1:1933", ""); err != nil {
		t.Fatalf("second WriteWorktreeMCP(pigo): %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(repoDir, ".pi-go", "config.json"))
	if err != nil {
		t.Fatalf("read .pi-go/config.json: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "Bearer tok-cp") || !strings.Contains(text, "tok-ov") {
		t.Fatalf("expected WriteWorktreeMCP(pigo) to preserve existing credentials, got:\n%s", text)
	}

	if err := ctxclient.WriteWorktreeMCP(repoDir, "agy", "http://127.0.0.1:8799", "tok-cp", "http://127.0.0.1:1933", "tok-ov"); err != nil {
		t.Fatalf("initial WriteWorktreeMCP(agy): %v", err)
	}
	if err := ctxclient.WriteWorktreeMCP(repoDir, "agy", "http://127.0.0.1:8799", "", "http://127.0.0.1:1933", ""); err != nil {
		t.Fatalf("second WriteWorktreeMCP(agy): %v", err)
	}
	agyRaw, err := os.ReadFile(filepath.Join(repoDir, ".agents", "mcp_config.json"))
	if err != nil {
		t.Fatalf("read .agents/mcp_config.json: %v", err)
	}
	agyText := string(agyRaw)
	if !strings.Contains(agyText, "Bearer tok-cp") || !strings.Contains(agyText, "tok-ov") {
		t.Fatalf("expected WriteWorktreeMCP(agy) to preserve existing credentials, got:\n%s", agyText)
	}
}

func TestUpdateWorktreePhaseStrictRejectsInvalidLocalSpec(t *testing.T) {
	t.Parallel()
	repoDir := initTempGitRepo(t)
	brokenDir := filepath.Join(repoDir, "openspec", "changes", "broken-spec")
	if err := os.MkdirAll(brokenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brokenDir, "proposal.md"), []byte("# Broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ctxclient.SaveSessionBinding(repoDir, harness.SessionBinding{
		SessionID:    "sess-broken",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repoDir,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "broken-spec",
		SpecApproved: false,
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	_, err := ctxclient.UpdateWorktreePhaseWithOptions(repoDir, contracts.PhaseImplement, ctxclient.PhaseUpdateOptions{
		RequireApprovedSpec: true,
	})
	if err == nil {
		t.Fatalf("expected strict phase implement to reject invalid local spec")
	}
	if !strings.Contains(err.Error(), "broken-spec") || !strings.Contains(err.Error(), "ctx agent spec validate") {
		t.Fatalf("expected diagnostic error mentioning broken-spec and ctx agent spec validate, got: %v", err)
	}
	sess, loadErr := ctxclient.LoadSessionBinding(repoDir)
	if loadErr != nil {
		t.Fatalf("LoadSessionBinding: %v", loadErr)
	}
	if sess.Phase != contracts.PhaseSpec || sess.SpecApproved {
		t.Fatalf("expected session to remain in phase=spec unapproved, got %+v", sess)
	}
}

func TestUpdateWorktreePhaseStrictAllowsApprovedHubSpec(t *testing.T) {
	t.Parallel()
	repoDir := initTempGitRepo(t)
	const wantSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := ctxclient.SaveSessionBinding(repoDir, harness.SessionBinding{
		SessionID:    "sess-hub-approved",
		ActorID:      "dev",
		RepoName:     "demo",
		WorktreeRoot: repoDir,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "hub-spec",
		SpecSHA256:   wantSHA,
		SpecApproved: true,
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	updated, err := ctxclient.UpdateWorktreePhaseWithOptions(repoDir, contracts.PhaseImplement, ctxclient.PhaseUpdateOptions{
		RequireApprovedSpec: true,
	})
	if err != nil {
		t.Fatalf("expected strict phase implement to accept pre-approved hub spec, got err=%v", err)
	}
	if updated.Phase != contracts.PhaseImplement || updated.SpecSlug != "hub-spec" || !updated.SpecApproved || updated.SpecSHA256 != wantSHA {
		t.Fatalf("unexpected updated binding: %+v", updated)
	}
}
