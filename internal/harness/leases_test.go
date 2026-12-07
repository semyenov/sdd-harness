package harness_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

func TestConcurrentMutatingPreToolAutoClaimNoRace(t *testing.T) {
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	wt := filepath.Join(repo, ".worktrees", "feat-race")
	if err := os.MkdirAll(filepath.Join(wt, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: .."), 0o644)
	raw, _ := json.Marshal(harness.SessionBinding{
		SessionID:    "sdd-race",
		ActorID:      "dev-1",
		RepoName:     "demo",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "race",
		SpecSHA256:   "abc123",
		SpecApproved: true,
	})
	if err := os.WriteFile(filepath.Join(wt, ".ctx", "session.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	startCh := make(chan struct{})
	resCh := make(chan hookwire.Response, 2)
	go func() {
		<-startCh
		resCh <- eng.Handle(context.Background(), hookwire.Request{
			Agent:     hookwire.AgentAgy,
			Event:     hookwire.EventPreTool,
			SessionID: "sess-race-a",
			CWD:       wt,
			ToolName:  "edit_file",
			ToolArgs:  map[string]any{"path": filepath.Join(wt, "a.go")},
		})
	}()
	go func() {
		<-startCh
		resCh <- eng.Handle(context.Background(), hookwire.Request{
			Agent:     hookwire.AgentCodex,
			Event:     hookwire.EventPreTool,
			SessionID: "sess-race-b",
			CWD:       wt,
			ToolName:  "edit_file",
			ToolArgs:  map[string]any{"path": filepath.Join(wt, "b.go")},
		})
	}()
	close(startCh)

	r1 := <-resCh
	r2 := <-resCh
	allows := 0
	conflicts := 0
	for _, r := range []hookwire.Response{r1, r2} {
		if r.Decision == hookwire.DecisionAllow {
			allows++
		} else if r.Decision == hookwire.DecisionDeny && r.Status == "lease_conflict" {
			conflicts++
		}
	}
	if allows != 1 || conflicts != 1 {
		t.Fatalf("expected strictly 1 allow and 1 lease_conflict in concurrent claim race, got r1=%+v r2=%+v", r1, r2)
	}
}
