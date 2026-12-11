package harness_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestMultiWorktreeRoutingAndPreToolLeaseConflictGuard(t *testing.T) {
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	wtA := filepath.Join(repo, ".worktrees", "feat-wave-a")
	wtB := filepath.Join(repo, ".worktrees", "feat-wave-b")
	for _, wt := range []string{wtA, wtB} {
		if err := os.MkdirAll(filepath.Join(wt, ".ctx"), 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: .."), 0o644)
	}

	writeSess := func(wt, slug, owner, convID string) {
		raw, _ := json.Marshal(harness.SessionBinding{
			SessionID:              "sdd-" + slug,
			ActorID:                "dev-1",
			RepoName:               "demo",
			WorktreeRoot:           wt,
			Phase:                  contracts.PhaseImplement,
			SpecSlug:               slug,
			SpecSHA256:             "abc123",
			SpecApproved:           true,
			AgentConversationOwner: owner,
			AgentConversationID:    convID,
		})
		if err := os.WriteFile(filepath.Join(wt, ".ctx", "session.json"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeSess(wtA, "wave-a", "agy", "sess-a")
	writeSess(wtB, "wave-b", "codex", "sess-b")

	// 1. При 2 активных worktree под .worktrees/ каждый агент из корня маршрутизируется в СВОЙ worktree
	// на SessionStart, BeforeTurn и Stop по SessionID.
	startA := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventSessionStart,
		SessionID: "sess-a",
		CWD:       repo,
	})
	if !strings.Contains(startA.InjectContext, "feat-wave-a") {
		t.Fatalf("expected SessionStart agy/sess-a routed to feat-wave-a, got:\n%s", startA.InjectContext)
	}
	rA := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "sess-a",
		CWD:       repo,
		Prompt:    "работаю в волне A",
	})
	if !strings.Contains(rA.InjectContext, "wave-a") {
		t.Fatalf("expected agy/sess-a routed to wave-a, got:\n%s", rA.InjectContext)
	}
	rB := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "sess-b",
		CWD:       repo,
		Prompt:    "работаю в волне B",
	})
	if !strings.Contains(rB.InjectContext, "feat-wave-b") {
		t.Fatalf("expected codex/sess-b routed to feat-wave-b, got:\n%s", rB.InjectContext)
	}
	stopB := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventStop,
		SessionID: "sess-b",
		CWD:       repo,
	})
	if stopB.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected Stop for codex/sess-b allowed, got %+v", stopB)
	}

	// 2. Попытка codex/sess-b отредактировать файл или выполнить мутирующий shell (включая >file без пробела)
	// внутри чужого занятого feat-wave-a -> DecisionDeny (status=lease_conflict) БЕЗ утечки пути ФС хоста!
	denyEdit := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtA,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wtA, "main.go")},
	})
	if denyEdit.Decision != hookwire.DecisionDeny || denyEdit.Status != "lease_conflict" || !strings.Contains(denyEdit.Reason, "ctx agent lease takeover --key") {
		t.Fatalf("expected lease_conflict deny with --key hint, got %+v", denyEdit)
	}
	if strings.Contains(denyEdit.Reason, wtA) {
		t.Fatalf("host filesystem path leaked in lease_conflict reason: %q", denyEdit.Reason)
	}
	denyShell := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtA,
		ToolName:  "run_command",
		ToolArgs:  map[string]any{"command": "echo hacked>main.go"},
	})
	if denyShell.Decision != hookwire.DecisionDeny || denyShell.Status != "lease_conflict" {
		t.Fatalf("expected compact redirect shell command denied with lease_conflict, got %+v", denyShell)
	}
	// Пустой SessionID также fail-closed при активном владельце!
	denyEmptySess := eng.Handle(context.Background(), hookwire.Request{
		Agent:    hookwire.AgentAgy,
		Event:    hookwire.EventPreTool,
		CWD:      wtA,
		ToolName: "edit_file",
		ToolArgs: map[string]any{"path": filepath.Join(wtA, "main.go")},
	})
	if denyEmptySess.Decision != hookwire.DecisionDeny || denyEmptySess.Status != "lease_conflict" {
		t.Fatalf("expected empty SessionID fail-closed lease_conflict, got %+v", denyEmptySess)
	}

	// 3. При этом чистая команда `ctx agent lease takeover` и read-only чтение разрешены!
	allowTakeover := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtA,
		ToolName:  "run_command",
		ToolArgs:  map[string]any{"command": "ctx agent lease takeover --key demo/feat/wave-a"},
	})
	if allowTakeover.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected ctx agent lease takeover allowed, got %+v", allowTakeover)
	}

	// 3b. После локального takeover в .ctx/session.json новый владелец codex/sess-b СРАЗУ получает доступ на запись!
	writeSess(wtA, "wave-a", "codex", "sess-b")
	allowAfterTakeover := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtA,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wtA, "main.go")},
	})
	if allowAfterTakeover.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected new owner allowed immediately after session.json takeover, got %+v", allowAfterTakeover)
	}

	// 4. Кэшированный удаленный lease в Engine также блокирует мутации in-memory без сети,
	// но placeholder ActorID ("dev") не вызывает ложную самоблокировку своего же lease.
	wtC := filepath.Join(repo, ".worktrees", "feat-wave-c")
	_ = os.MkdirAll(filepath.Join(wtC, ".ctx"), 0o755)
	_ = os.WriteFile(filepath.Join(wtC, ".git"), []byte("gitdir: .."), 0o644)
	rawC, _ := json.Marshal(harness.SessionBinding{
		SessionID:              "sdd-wave-c",
		ActorID:                "dev", // placeholder
		RepoName:               "demo",
		WorktreeRoot:           wtC,
		Phase:                  contracts.PhaseImplement,
		SpecSlug:               "wave-c",
		SpecSHA256:             "abc123",
		SpecApproved:           true,
		AgentConversationOwner: "agy",
		AgentConversationID:    "sess-c-self",
	})
	_ = os.WriteFile(filepath.Join(wtC, ".ctx", "session.json"), rawC, 0o644)
	eng.SyncRemoteLeases([]harness.RemoteLease{{
		WorktreeKey: "demo/feat/wave-c",
		ActorID:     "real-dev-1",
		AgentKind:   "agy",
		SessionID:   "sess-c-self",
		Phase:       contracts.PhaseImplement,
		State:       "working",
		ExpiresAt:   time.Now().UTC().Add(5 * time.Minute),
	}})
	allowSelfPlaceholder := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-c-self",
		CWD:       wtC,
		ToolName:  "write_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wtC, "app.go")},
	})
	if allowSelfPlaceholder.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected placeholder actor_id not to self-block own remote lease, got %+v", allowSelfPlaceholder)
	}
	// Другая сессия блокируется удаленным lease.
	denyRemote := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-other",
		CWD:       wtC,
		ToolName:  "write_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wtC, "app.go")},
	})
	if denyRemote.Decision != hookwire.DecisionDeny || denyRemote.Status != "lease_conflict" {
		t.Fatalf("expected remote lease_conflict deny, got %+v", denyRemote)
	}
}

func TestDaemonLeaseSyncReleaseAntiResurrectionAndFailOpen(t *testing.T) {
	var heartbeats atomic.Int32
	var listCalls atomic.Int32
	var failCP atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failCP.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/me":
			_, _ = w.Write([]byte(`{"id":"dev-1","name":"Dev 1","role":"member"}`))
		case "/api/v1/leases/heartbeat":
			heartbeats.Add(1)
			_, _ = w.Write([]byte(`{"lease":{"worktree_key":"demo/feat/w2","actor_id":"dev-1","session_id":"s1","state":"working"}}`))
		case "/api/v1/leases":
			listCalls.Add(1)
			_, _ = w.Write([]byte(`{"leases":[{"worktree_key":"demo/feat/remote","actor_id":"dev-2","agent_kind":"codex","session_id":"rem-1","phase":"implement","state":"working","expires_at":"2099-01-01T00:00:00Z"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	stateDir := t.TempDir()
	sockDir, err := os.MkdirTemp("/tmp", "sdd-lease-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	d, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath:      filepath.Join(sockDir, "h.sock"),
		StateDir:        stateDir,
		ControlPlaneURL: srv.URL,
		Token:           "tok",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	wt := filepath.Join(repo, ".worktrees", "feat-w2")
	_ = os.MkdirAll(wt, 0o755)
	_ = os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: .."), 0o644)
	d.Engine().RegisterSession(harness.SessionBinding{
		SessionID:           "s1",
		ActorID:             "dev-1",
		RepoName:            "demo",
		WorktreeRoot:        wt,
		Phase:               contracts.PhaseImplement,
		SpecSlug:            "w2",
		SpecApproved:        true,
		AgentConversationID: "s1",
		LastAgentKind:       hookwire.AgentAgy,
		IsBusy:              true,
	})

	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = d.Start(ctx) }()
	defer cancel()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if heartbeats.Load() > 0 && listCalls.Load() > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if heartbeats.Load() == 0 || listCalls.Load() == 0 {
		t.Fatalf("expected background leaseLoop heartbeat and list, got hb=%d list=%d", heartbeats.Load(), listCalls.Load())
	}

	// Проверяем, что Engine реально синхронизировал удаленный lease demo/feat/remote и блокирует конфликт.
	wtRem := filepath.Join(repo, ".worktrees", "feat-remote")
	_ = os.MkdirAll(wtRem, 0o755)
	_ = os.WriteFile(filepath.Join(wtRem, ".git"), []byte("gitdir: .."), 0o644)
	d.Engine().RegisterSession(harness.SessionBinding{
		SessionID:    "s-rem",
		ActorID:      "dev-1",
		RepoName:     "demo",
		WorktreeRoot: wtRem,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "remote",
		SpecApproved: true,
	})
	denyRem := d.Engine().Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "s1",
		CWD:       wtRem,
		ToolName:  "write_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wtRem, "x.go")},
	})
	if denyRem.Decision != hookwire.DecisionDeny || denyRem.Status != "lease_conflict" {
		t.Fatalf("expected daemon-synced remote lease to block write, got %+v", denyRem)
	}

	// Проверяем анти-воскрешение: после SSE EventAgentLeaseUpdated (action=released) leaseLoop НЕ шлет повторный heartbeat!
	hbBefore := heartbeats.Load()
	if err := d.ApplyEventEffectsDurably(context.Background(), contracts.Event{
		Seq:      1,
		Kind:     contracts.EventAgentLeaseUpdated,
		EntityID: "demo/feat/w2",
		Payload: map[string]any{
			"worktree_key": "demo/feat/w2",
			"session_id":   "s1",
			"action":       "released",
		},
	}); err != nil {
		t.Fatalf("ApplyEventEffectsDurably: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	if heartbeats.Load() != hbBefore {
		t.Fatalf("released lease was resurrected by leaseLoop: hbBefore=%d hbAfter=%d", hbBefore, heartbeats.Load())
	}

	// Проверяем fail-open при 500 от control-plane: PreToolUse для владельца остается разрешенным (<1ms, без блокировки).
	failCP.Store(true)
	allowFailOpen := d.Engine().Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "s1",
		CWD:       wt,
		ToolName:  "write_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wt, "ok.go")},
	})
	if allowFailOpen.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected fail-open allow when control-plane returns 500, got %+v", allowFailOpen)
	}
}

func TestAutoClaimLocalLeaseOnMutatingPreToolUse(t *testing.T) {
	var dirtyCalls atomic.Int32
	eng, err := harness.NewEngine(harness.EngineCallbacks{
		OnLeaseDirty: func() {
			dirtyCalls.Add(1)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	wt := filepath.Join(repo, ".worktrees", "feat-claim")
	if err := os.MkdirAll(filepath.Join(wt, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: .."), 0o644)
	// Локальный владелец очищен (как после claim-ready `ctx agent lease takeover` без SDD_SESSION_ID).
	raw, _ := json.Marshal(harness.SessionBinding{
		SessionID:    "sdd-claim",
		ActorID:      "dev-1",
		RepoName:     "demo",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "claim",
		SpecSHA256:   "abc123",
		SpecApproved: true,
	})
	if err := os.WriteFile(filepath.Join(wt, ".ctx", "session.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Вызывающая сессия agy/sess-real-1 выполняет edit_file -> разрешено и сразу закрепляет владение.
	allowFirst := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-real-1",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wt, "app.go")},
	})
	if allowFirst.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected agy/sess-real-1 allowed on free worktree, got %+v", allowFirst)
	}
	if dirtyCalls.Load() == 0 {
		t.Fatalf("expected OnLeaseDirty called when claiming free worktree")
	}

	// 2. Повторный edit_file той же сессии agy/sess-real-1 -> разрешено без самоблокировки.
	allowSame := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-real-1",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wt, "app.go")},
	})
	if allowSame.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected agy/sess-real-1 allowed without self-lock, got %+v", allowSame)
	}

	// 3. Параллельная сессия codex/sess-other-2 -> отклоняется с lease_conflict!
	denyOther := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-other-2",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wt, "app.go")},
	})
	if denyOther.Decision != hookwire.DecisionDeny || denyOther.Status != "lease_conflict" {
		t.Fatalf("expected codex/sess-other-2 denied with lease_conflict, got %+v", denyOther)
	}

	// 4. Read-only команда с >/dev/null в пайплайне не считается мутирующей и не ловит lease_conflict.
	allowSafeRedirect := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-other-2",
		CWD:       wt,
		ToolName:  "run_command",
		ToolArgs:  map[string]any{"CommandLine": "docker ps >/dev/null | head -n 5"},
	})
	if allowSafeRedirect.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected docker ps >/dev/null | head allowed without lease_conflict, got %+v", allowSafeRedirect)
	}

	// 5. Claim-ready release с LeaseReleasedAt при изначально пустых AgentConversationID/Owner сбрасывает stale LastHookSessionID.
	releasedRaw, _ := json.Marshal(harness.SessionBinding{
		SessionID:       "sdd-claim",
		ActorID:         "dev-1",
		RepoName:        "demo",
		WorktreeRoot:    wt,
		Phase:           contracts.PhaseImplement,
		SpecSlug:        "claim",
		SpecSHA256:      "abc123",
		SpecApproved:    true,
		LeaseReleasedAt: time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err := os.WriteFile(filepath.Join(wt, ".ctx", "session.json"), releasedRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	allowNewOwner := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-other-2",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wt, "app.go")},
	})
	if allowNewOwner.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected codex/sess-other-2 allowed after LeaseReleasedAt reset, got %+v", allowNewOwner)
	}

	// 6. HandleRemoteLeaseEvent(takeover) очищает старого локального владельца.
	eng.HandleRemoteLeaseEvent("takeover", "demo/feat/claim", "dev-1", "agy", "sess-remote-3")
	denyStaleLocal := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-other-2",
		CWD:       wt,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": filepath.Join(wt, "app.go")},
	})
	if denyStaleLocal.Decision != hookwire.DecisionDeny || denyStaleLocal.Status != "lease_conflict" {
		t.Fatalf("expected stale local owner denied after remote takeover, got %+v", denyStaleLocal)
	}
}

type leaseContender struct {
	agent     hookwire.AgentKind
	sessionID string
	fileName  string
}

type leaseContenderResult struct {
	contender leaseContender
	resp      hookwire.Response
}

func setupLeaseRaceWorktree(t *testing.T, slug string, b harness.SessionBinding) string {
	t.Helper()
	repo := t.TempDir()
	wt := filepath.Join(repo, ".worktrees", "feat-"+slug)
	if err := os.MkdirAll(filepath.Join(wt, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: .."), 0o644); err != nil {
		t.Fatal(err)
	}
	b.WorktreeRoot = wt
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".ctx", "session.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return wt
}

func findSessionSnapshotByID(eng *harness.Engine, sessionID string) (harness.SessionBinding, bool) {
	for _, s := range eng.SessionsSnapshot() {
		if s.SessionID == sessionID {
			return s, true
		}
	}
	return harness.SessionBinding{}, false
}

func runConcurrentLeaseClaimRound(
	t *testing.T,
	eng *harness.Engine,
	wt string,
	contenders []leaseContender,
) []leaseContenderResult {
	t.Helper()
	startCh := make(chan struct{})
	resCh := make(chan leaseContenderResult, len(contenders))
	var wg sync.WaitGroup
	for _, c := range contenders {
		wg.Go(func() {
			<-startCh
			resp := eng.Handle(context.Background(), hookwire.Request{
				Agent:     c.agent,
				Event:     hookwire.EventPreTool,
				SessionID: c.sessionID,
				CWD:       wt,
				ToolName:  "edit_file",
				ToolArgs:  map[string]any{"path": filepath.Join(wt, c.fileName)},
			})
			resCh <- leaseContenderResult{contender: c, resp: resp}
		})
	}
	close(startCh)
	wg.Wait()
	close(resCh)

	results := make([]leaseContenderResult, 0, len(contenders))
	for r := range resCh {
		results = append(results, r)
	}
	return results
}

func TestConcurrentMutatingPreToolAutoClaimNoRace(t *testing.T) {
	const rounds = 10
	for round := range rounds {
		var dirtyCalls atomic.Int32
		eng, err := harness.NewEngine(harness.EngineCallbacks{
			OnLeaseDirty: func() {
				dirtyCalls.Add(1)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		sessID := fmt.Sprintf("sdd-race-%d", round)
		wt := setupLeaseRaceWorktree(t, fmt.Sprintf("race-%d", round), harness.SessionBinding{
			SessionID:    sessID,
			ActorID:      "dev-1",
			RepoName:     "demo",
			Phase:        contracts.PhaseImplement,
			SpecSlug:     fmt.Sprintf("race-%d", round),
			SpecSHA256:   "abc123",
			SpecApproved: true,
		})

		contenders := []leaseContender{
			{agent: hookwire.AgentAgy, sessionID: fmt.Sprintf("sess-race-a-%d", round), fileName: "a.go"},
			{agent: hookwire.AgentCodex, sessionID: fmt.Sprintf("sess-race-b-%d", round), fileName: "b.go"},
		}
		results := runConcurrentLeaseClaimRound(t, eng, wt, contenders)

		var winner *leaseContender
		var losers []leaseContender
		for _, res := range results {
			switch res.resp.Decision {
			case hookwire.DecisionAllow:
				if winner != nil {
					t.Fatalf("round %d: expected strictly 1 allow, got second allow from %+v", round, res)
				}
				c := res.contender
				winner = &c
			case hookwire.DecisionDeny:
				if res.resp.Status != "lease_conflict" {
					t.Fatalf("round %d: expected status=lease_conflict, got %+v", round, res.resp)
				}
				if !strings.Contains(res.resp.Reason, "ctx agent lease takeover --key") {
					t.Fatalf("round %d: expected takeover hint in reason, got %q", round, res.resp.Reason)
				}
				if strings.Contains(res.resp.Reason, wt) {
					t.Fatalf("round %d: host path leaked in lease_conflict reason: %q", round, res.resp.Reason)
				}
				losers = append(losers, res.contender)
			default:
				t.Fatalf("round %d: unexpected decision %+v", round, res.resp)
			}
		}
		if winner == nil || len(losers) != 1 {
			t.Fatalf("round %d: expected strictly 1 allow and 1 lease_conflict, got results=%+v", round, results)
		}
		if dirtyCalls.Load() == 0 {
			t.Fatalf("round %d: expected OnLeaseDirty called for winning claim", round)
		}

		snap, ok := findSessionSnapshotByID(eng, sessID)
		if !ok {
			t.Fatalf("round %d: expected session %q in SessionsSnapshot", round, sessID)
		}
		if snap.LastAgentKind != winner.agent || snap.LastHookSessionID != winner.sessionID || !snap.IsBusy || snap.LeaseReleased {
			t.Fatalf("round %d: owner mismatch: got agent=%q sess=%q busy=%v released=%v; want winner=%+v",
				round, snap.LastAgentKind, snap.LastHookSessionID, snap.IsBusy, snap.LeaseReleased, *winner)
		}

		// Follow-up write by winner must succeed.
		winnerAgain := eng.Handle(context.Background(), hookwire.Request{
			Agent:     winner.agent,
			Event:     hookwire.EventPreTool,
			SessionID: winner.sessionID,
			CWD:       wt,
			ToolName:  "edit_file",
			ToolArgs:  map[string]any{"path": filepath.Join(wt, winner.fileName)},
		})
		if winnerAgain.Decision != hookwire.DecisionAllow {
			t.Fatalf("round %d: expected winner follow-up allowed, got %+v", round, winnerAgain)
		}

		// Follow-up write by loser must still be denied with lease_conflict and must not overwrite owner.
		loser := losers[0]
		loserAgain := eng.Handle(context.Background(), hookwire.Request{
			Agent:     loser.agent,
			Event:     hookwire.EventPreTool,
			SessionID: loser.sessionID,
			CWD:       wt,
			ToolName:  "edit_file",
			ToolArgs:  map[string]any{"path": filepath.Join(wt, loser.fileName)},
		})
		if loserAgain.Decision != hookwire.DecisionDeny || loserAgain.Status != "lease_conflict" {
			t.Fatalf("round %d: expected loser follow-up denied with lease_conflict, got %+v", round, loserAgain)
		}
		snapAfter, ok := findSessionSnapshotByID(eng, sessID)
		if !ok || snapAfter.LastAgentKind != winner.agent || snapAfter.LastHookSessionID != winner.sessionID {
			t.Fatalf("round %d: loser follow-up mutated owner: got %+v, want %+v", round, snapAfter, *winner)
		}
	}
}

func TestConcurrentLeaseClaimMultiContenderAndClaimReadyCLI(t *testing.T) {
	agents := []hookwire.AgentKind{hookwire.AgentAgy, hookwire.AgentCodex, hookwire.AgentPiGo}

	t.Run("free_worktree_8_contenders", func(t *testing.T) {
		for round := range 5 {
			var dirtyCalls atomic.Int32
			eng, err := harness.NewEngine(harness.EngineCallbacks{
				OnLeaseDirty: func() { dirtyCalls.Add(1) },
			})
			if err != nil {
				t.Fatal(err)
			}
			sessID := fmt.Sprintf("sdd-multi-%d", round)
			wt := setupLeaseRaceWorktree(t, fmt.Sprintf("multi-%d", round), harness.SessionBinding{
				SessionID:    sessID,
				ActorID:      "dev-1",
				RepoName:     "demo",
				Phase:        contracts.PhaseImplement,
				SpecSlug:     fmt.Sprintf("multi-%d", round),
				SpecSHA256:   "abc123",
				SpecApproved: true,
			})
			contenders := make([]leaseContender, 8)
			for i := range contenders {
				contenders[i] = leaseContender{
					agent:     agents[i%len(agents)],
					sessionID: fmt.Sprintf("sess-multi-%d-%d", round, i),
					fileName:  fmt.Sprintf("f%d.go", i),
				}
			}
			results := runConcurrentLeaseClaimRound(t, eng, wt, contenders)
			allows := 0
			conflicts := 0
			var winner leaseContender
			for _, res := range results {
				if res.resp.Decision == hookwire.DecisionAllow {
					allows++
					winner = res.contender
				} else if res.resp.Decision == hookwire.DecisionDeny && res.resp.Status == "lease_conflict" {
					conflicts++
					if strings.Contains(res.resp.Reason, wt) {
						t.Fatalf("round %d: host path leaked in reason %q", round, res.resp.Reason)
					}
				}
			}
			if allows != 1 || conflicts != 7 {
				t.Fatalf("round %d: expected 1 allow and 7 lease_conflict, got allows=%d conflicts=%d", round, allows, conflicts)
			}
			if dirtyCalls.Load() == 0 {
				t.Fatalf("round %d: expected OnLeaseDirty invoked", round)
			}
			snap, ok := findSessionSnapshotByID(eng, sessID)
			if !ok || snap.LastAgentKind != winner.agent || snap.LastHookSessionID != winner.sessionID {
				t.Fatalf("round %d: expected owner %+v, got %+v", round, winner, snap)
			}
		}
	})

	t.Run("claim_ready_cli_and_generic_agent_lease", func(t *testing.T) {
		cases := []struct {
			name    string
			convID  string
			owner   string
			sessID  string
			specTag string
		}{
			{
				name:    "ctx_cli_prefix",
				convID:  "ctx-cli-demo-feat-cli",
				owner:   "agent",
				sessID:  "sdd-cli-1",
				specTag: "cli-1",
			},
			{
				name:    "generic_agent_takeover",
				convID:  "sdd-cli-2",
				owner:   "agent",
				sessID:  "sdd-cli-2",
				specTag: "cli-2",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				eng, err := harness.NewEngine(harness.EngineCallbacks{})
				if err != nil {
					t.Fatal(err)
				}
				wt := setupLeaseRaceWorktree(t, tc.specTag, harness.SessionBinding{
					SessionID:              tc.sessID,
					ActorID:                "dev-1",
					RepoName:               "demo",
					Phase:                  contracts.PhaseImplement,
					SpecSlug:               tc.specTag,
					SpecSHA256:             "abc123",
					SpecApproved:           true,
					AgentConversationID:    tc.convID,
					AgentConversationOwner: tc.owner,
				})
				contenders := make([]leaseContender, 8)
				for i := range contenders {
					contenders[i] = leaseContender{
						agent:     agents[i%len(agents)],
						sessionID: fmt.Sprintf("sess-ide-%s-%d", tc.specTag, i),
						fileName:  fmt.Sprintf("ide%d.go", i),
					}
				}
				results := runConcurrentLeaseClaimRound(t, eng, wt, contenders)
				allows := 0
				conflicts := 0
				var winner leaseContender
				for _, res := range results {
					if res.resp.Decision == hookwire.DecisionAllow {
						allows++
						winner = res.contender
					} else if res.resp.Decision == hookwire.DecisionDeny && res.resp.Status == "lease_conflict" {
						conflicts++
					}
				}
				if allows != 1 || conflicts != 7 {
					t.Fatalf("%s: expected 1 allow and 7 lease_conflict, got allows=%d conflicts=%d", tc.name, allows, conflicts)
				}
				snap, ok := findSessionSnapshotByID(eng, tc.sessID)
				if !ok || snap.LastAgentKind != winner.agent || snap.LastHookSessionID != winner.sessionID {
					t.Fatalf("%s: expected winner %+v to own worktree, got %+v", tc.name, winner, snap)
				}
			})
		}
	})
}

func TestConcurrentLeaseClaimNegativePaths(t *testing.T) {
	t.Run("empty_session_id_fails_closed", func(t *testing.T) {
		for round := range 5 {
			eng, err := harness.NewEngine(harness.EngineCallbacks{})
			if err != nil {
				t.Fatal(err)
			}
			sessID := fmt.Sprintf("sdd-empty-%d", round)
			wt := setupLeaseRaceWorktree(t, fmt.Sprintf("empty-%d", round), harness.SessionBinding{
				SessionID:    sessID,
				ActorID:      "dev-1",
				RepoName:     "demo",
				Phase:        contracts.PhaseImplement,
				SpecSlug:     fmt.Sprintf("empty-%d", round),
				SpecSHA256:   "abc123",
				SpecApproved: true,
			})
			contenders := []leaseContender{
				{agent: hookwire.AgentAgy, sessionID: "", fileName: "empty1.go"},
				{agent: hookwire.AgentCodex, sessionID: "", fileName: "empty2.go"},
				{agent: hookwire.AgentAgy, sessionID: fmt.Sprintf("sess-valid-a-%d", round), fileName: "va.go"},
				{agent: hookwire.AgentCodex, sessionID: fmt.Sprintf("sess-valid-b-%d", round), fileName: "vb.go"},
			}
			results := runConcurrentLeaseClaimRound(t, eng, wt, contenders)

			validAllows := 0
			validConflicts := 0
			for _, res := range results {
				if res.contender.sessionID == "" {
					continue
				}
				if res.resp.Decision == hookwire.DecisionAllow {
					validAllows++
				} else if res.resp.Decision == hookwire.DecisionDeny && res.resp.Status == "lease_conflict" {
					validConflicts++
				}
			}
			if validAllows != 1 || validConflicts != 1 {
				t.Fatalf("round %d: expected 1 valid allow and 1 valid lease_conflict, got validAllows=%d validConflicts=%d", round, validAllows, validConflicts)
			}
			snap, ok := findSessionSnapshotByID(eng, sessID)
			if !ok || snap.LastHookSessionID == "" {
				t.Fatalf("round %d: empty SessionID must never own lease, got %+v", round, snap)
			}

			// Once claimed by a valid session, an empty SessionID must fail closed with lease_conflict.
			denyEmpty := eng.Handle(context.Background(), hookwire.Request{
				Agent:    hookwire.AgentAgy,
				Event:    hookwire.EventPreTool,
				CWD:      wt,
				ToolName: "edit_file",
				ToolArgs: map[string]any{"path": filepath.Join(wt, "after_empty.go")},
			})
			if denyEmpty.Decision != hookwire.DecisionDeny || denyEmpty.Status != "lease_conflict" {
				t.Fatalf("round %d: expected empty SessionID denied fail-closed with lease_conflict, got %+v", round, denyEmpty)
			}
		}
	})

	t.Run("remote_other_actor_lease_blocks_all", func(t *testing.T) {
		var dirtyCalls atomic.Int32
		eng, err := harness.NewEngine(harness.EngineCallbacks{
			OnLeaseDirty: func() { dirtyCalls.Add(1) },
		})
		if err != nil {
			t.Fatal(err)
		}
		const sessID = "sdd-remote-block"
		wt := setupLeaseRaceWorktree(t, "remote-block", harness.SessionBinding{
			SessionID:    sessID,
			ActorID:      "dev-1",
			RepoName:     "demo",
			Phase:        contracts.PhaseImplement,
			SpecSlug:     "remote-block",
			SpecSHA256:   "abc123",
			SpecApproved: true,
		})
		eng.SyncRemoteLeases([]harness.RemoteLease{{
			WorktreeKey: "demo/feat/remote-block",
			ActorID:     "dev-2",
			AgentKind:   "codex",
			SessionID:   "remote-owner-1",
			Phase:       contracts.PhaseImplement,
			State:       "working",
			ExpiresAt:   time.Now().UTC().Add(5 * time.Minute),
		}})

		contenders := make([]leaseContender, 8)
		for i := range contenders {
			contenders[i] = leaseContender{
				agent:     hookwire.AgentAgy,
				sessionID: fmt.Sprintf("sess-local-%d", i),
				fileName:  fmt.Sprintf("r%d.go", i),
			}
		}
		results := runConcurrentLeaseClaimRound(t, eng, wt, contenders)
		allows := 0
		conflicts := 0
		for _, res := range results {
			if res.resp.Decision == hookwire.DecisionAllow {
				allows++
			} else if res.resp.Decision == hookwire.DecisionDeny && res.resp.Status == "lease_conflict" {
				conflicts++
				if strings.Contains(res.resp.Reason, wt) {
					t.Fatalf("host path leaked in remote lease_conflict reason: %q", res.resp.Reason)
				}
			}
		}
		if allows != 0 || conflicts != 8 {
			t.Fatalf("expected 0 allows and 8 lease_conflict under active remote lease, got allows=%d conflicts=%d", allows, conflicts)
		}
		if dirtyCalls.Load() != 0 {
			t.Fatalf("expected OnLeaseDirty not called when remote lease blocks all contenders, got %d", dirtyCalls.Load())
		}
		snap, ok := findSessionSnapshotByID(eng, sessID)
		if !ok || snap.LastHookSessionID != "" || snap.LastAgentKind != "" {
			t.Fatalf("expected no local owner claimed when blocked by remote lease, got %+v", snap)
		}
	})
}

func TestConcurrentLeaseClaimWithSnapshotSpoolAndRemoteSyncNoRace(t *testing.T) {
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	spoolA, err := harness.OpenAuditSpool(t.TempDir(), "")
	if err != nil {
		t.Fatalf("OpenAuditSpool A: %v", err)
	}
	spoolB, err := harness.OpenAuditSpool(t.TempDir(), "")
	if err != nil {
		t.Fatalf("OpenAuditSpool B: %v", err)
	}

	const sessID = "sdd-stress"
	wt := setupLeaseRaceWorktree(t, "stress", harness.SessionBinding{
		SessionID:    sessID,
		ActorID:      "dev-1",
		RepoName:     "demo",
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "stress",
		SpecSHA256:   "abc123",
		SpecApproved: true,
	})
	targetFile := filepath.Join(wt, "work.go")
	if err := os.WriteFile(targetFile, []byte("package demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	const iters = 35
	var stop atomic.Bool
	var wg sync.WaitGroup

	// 1. Concurrent PreTool / PostTool / BroadcastNotice mutating lease state, notices, and file hashes.
	wg.Go(func() {
		defer stop.Store(true)
		for i := range iters {
			sid := fmt.Sprintf("sess-stress-%d", i%3)
			agent := hookwire.AgentAgy
			if i%2 == 1 {
				agent = hookwire.AgentCodex
			}
			callID := fmt.Sprintf("call-%d", i)
			eng.Handle(context.Background(), hookwire.Request{
				Agent:      agent,
				Event:      hookwire.EventPreTool,
				SessionID:  sid,
				CWD:        wt,
				ToolName:   "edit_file",
				ToolCallID: callID,
				ToolArgs:   map[string]any{"path": targetFile},
			})
			eng.Handle(context.Background(), hookwire.Request{
				Agent:      agent,
				Event:      hookwire.EventPostTool,
				SessionID:  sid,
				CWD:        wt,
				ToolName:   "edit_file",
				ToolCallID: callID,
				ToolArgs:   map[string]any{"path": targetFile},
			})
			eng.BroadcastNotice(int64(i+1), fmt.Sprintf("notice-%d", i))
		}
	})

	// 2. Concurrent SessionsSnapshot readers inspecting and mutating returned copies to prove alias isolation.
	wg.Go(func() {
		for i := 0; !stop.Load() || i < iters; i++ {
			snaps := eng.SessionsSnapshot()
			for idx := range snaps {
				s := &snaps[idx]
				_ = s.LastHookSessionID
				_ = s.LastActiveAt
				for k, v := range s.AgentWrittenHashes {
					_, _ = k, v
				}
				for k, v := range s.ObservedFileHashes {
					_, _ = k, v
				}
				if s.AgentWrittenHashes != nil {
					s.AgentWrittenHashes[fmt.Sprintf("caller-only-%d", i)] = "mutated"
				}
				for j := range s.PendingNotices {
					s.PendingNotices[j] = "caller-mutated"
				}
			}
		}
	})

	// 3. Concurrent SetAuditSpool updates racing with Engine.Handle reads of AuditSpool.
	wg.Go(func() {
		for i := 0; !stop.Load() || i < iters; i++ {
			switch i % 3 {
			case 0:
				eng.SetAuditSpool(spoolA)
			case 1:
				eng.SetAuditSpool(spoolB)
			default:
				eng.SetAuditSpool(nil)
			}
		}
	})

	// 4. Concurrent SyncRemoteLeases, HandleRemoteLeaseEvent, and atomic disk .ctx/session.json updates.
	wg.Go(func() {
		for i := 0; !stop.Load() || i < iters; i++ {
			eng.SyncRemoteLeases([]harness.RemoteLease{{
				WorktreeKey: "demo/feat/stress",
				ActorID:     "dev-1",
				AgentKind:   "agy",
				SessionID:   fmt.Sprintf("sess-stress-%d", i%3),
				Phase:       contracts.PhaseImplement,
				State:       "working",
				ExpiresAt:   time.Now().UTC().Add(2 * time.Minute),
			}})
			if i%2 == 0 {
				eng.HandleRemoteLeaseEvent("takeover", "demo/feat/stress", "dev-1", "codex", fmt.Sprintf("sess-stress-%d", i%3))
			} else {
				eng.HandleRemoteLeaseEvent("released", "demo/feat/stress", "dev-1", "codex", "")
			}
			raw, _ := json.Marshal(harness.SessionBinding{
				SessionID:       sessID,
				ActorID:         "dev-1",
				RepoName:        "demo",
				WorktreeRoot:    wt,
				Phase:           contracts.PhaseImplement,
				SpecSlug:        "stress",
				SpecSHA256:      fmt.Sprintf("sha-%d", i),
				SpecApproved:    true,
				LeaseReleasedAt: fmt.Sprintf("2026-12-11T17:00:%02dZ", i%60),
			})
			tmp := filepath.Join(wt, ".ctx", fmt.Sprintf("session.json.tmp.%d", i))
			if err := os.WriteFile(tmp, raw, 0o600); err == nil {
				_ = os.Rename(tmp, filepath.Join(wt, ".ctx", "session.json"))
			}
		}
	})

	wg.Wait()

	// Verify SessionsSnapshot copies do not share mutable maps/slices with Engine state.
	eng.SetAuditSpool(nil)
	eng.BroadcastNotice(999, "isolation-check")
	snaps1 := eng.SessionsSnapshot()
	for i := range snaps1 {
		if snaps1[i].SessionID == sessID {
			if len(snaps1[i].PendingNotices) > 0 {
				snaps1[i].PendingNotices[0] = "tampered-by-caller"
			}
			if snaps1[i].AgentWrittenHashes != nil {
				snaps1[i].AgentWrittenHashes["tampered.go"] = "bad"
			}
		}
	}
	snaps2 := eng.SessionsSnapshot()
	for _, s := range snaps2 {
		if s.SessionID == sessID {
			for _, n := range s.PendingNotices {
				if n == "tampered-by-caller" {
					t.Fatalf("SessionsSnapshot leaked mutable PendingNotices slice alias")
				}
			}
			if _, leaked := s.AgentWrittenHashes["tampered.go"]; leaked {
				t.Fatalf("SessionsSnapshot leaked mutable AgentWrittenHashes map alias")
			}
		}
	}
}
