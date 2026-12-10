package harness_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func initTempGitWorktree(t *testing.T, name, branch string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/"+branch+"\n"), 0o644); err != nil {
		t.Fatalf("write HEAD: %v", err)
	}
	return dir
}

func TestAutoSubagentLeaseLifecycleAndFastPathBudget(t *testing.T) {
	wt := initTempGitWorktree(t, "demo-repo", "subagent-worker-1")

	var mu sync.Mutex
	var heartbeats []map[string]any
	var slowHub atomic.Bool
	slowHub.Store(true)

	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/leases/heartbeat":
			if slowHub.Load() {
				time.Sleep(150 * time.Millisecond)
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			heartbeats = append(heartbeats, body)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"lease":{"worktree_key":"demo-repo/subagent-worker-1@agy"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/leases":
			if slowHub.Load() {
				time.Sleep(150 * time.Millisecond)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"leases":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer hub.Close()

	stateDir := t.TempDir()
	sockDir, err := os.MkdirTemp("/tmp", "sdd-autolease-*")
	if err != nil {
		t.Fatalf("mkdir sockDir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })

	d, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath:      filepath.Join(sockDir, "h.sock"),
		StateDir:        stateDir,
		ControlPlaneURL: hub.URL,
		Token:           "tok-test",
	}, nil)
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_ = d.Start(ctx)
	}()

	eng := d.Engine()

	// 1. SessionStart, PreToolUse, Stop must all complete within <25ms even when hub is slow.
	for _, tc := range []struct {
		name string
		req  hookwire.Request
	}{
		{
			name: "SessionStart",
			req: hookwire.Request{
				Agent:     hookwire.AgentAgy,
				Event:     hookwire.EventSessionStart,
				SessionID: "sub-sess-1",
				CWD:       wt,
			},
		},
		{
			name: "PreToolUse",
			req: hookwire.Request{
				Agent:     hookwire.AgentAgy,
				Event:     hookwire.EventPreTool,
				SessionID: "sub-sess-1",
				CWD:       wt,
				ToolName:  "read_file",
				ToolArgs:  map[string]any{"path": filepath.Join(wt, "README.md")},
			},
		},
		{
			name: "Stop",
			req: hookwire.Request{
				Agent:     hookwire.AgentAgy,
				Event:     hookwire.EventStop,
				SessionID: "sub-sess-1",
				CWD:       wt,
			},
		},
	} {
		start := time.Now()
		resp := eng.Handle(context.Background(), tc.req)
		elapsed := time.Since(start)
		if resp.Decision != hookwire.DecisionAllow {
			t.Fatalf("%s: unexpected decision %q (reason=%q)", tc.name, resp.Decision, resp.Reason)
		}
		budget := 25 * time.Millisecond
		if tc.name == "SessionStart" {
			// SessionStart runs one-time git baseline under -race; must still be strictly below the 150ms lease hub delay.
			budget = 140 * time.Millisecond
		}
		if elapsed >= budget {
			t.Fatalf("%s exceeded async lease budget (%v): took %v", tc.name, budget, elapsed)
		}
	}

	// 2. Allow hub to respond quickly and verify daemon asynchronously published lease heartbeats.
	slowHub.Store(false)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(heartbeats)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(heartbeats) == 0 {
		t.Fatalf("expected at least one async lease heartbeat from daemon for fallback subagent worktree; peerPresence=%+v sessions=%+v", eng.PeerPresenceSnapshot(), eng.SessionsSnapshot())
	}
	found := false
	for _, hb := range heartbeats {
		if hb["session_id"] == "sub-sess-1" && hb["agent_kind"] == "agy" && hb["branch"] == "subagent-worker-1" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected heartbeat for sub-sess-1 / agy / subagent-worker-1, got %+v", heartbeats)
	}
}

func TestPostToolUsePageWaitHint(t *testing.T) {
	wt := initTempGitWorktree(t, "hint-repo", "feat-hints")
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	pageUUID := "4864220f-d510-40a4-8bb4-6bb0fb678c47"

	// 1. ctx agent page create without --wait -> injects wait hint.
	resp := eng.Handle(context.Background(), hookwire.Request{
		Agent:      hookwire.AgentAgy,
		Event:      hookwire.EventPostTool,
		SessionID:  "sess-hint",
		CWD:        wt,
		ToolName:   "run_command",
		ToolArgs:   map[string]any{"command": "ctx agent page create --title Test --body Body"},
		ToolOutput: `{"id":"` + pageUUID + `","status":"open"}`,
	})
	wantHint := "ctx agent page wait --id " + pageUUID + " --timeout 2h"
	if !strings.Contains(resp.InjectContext, wantHint) {
		t.Fatalf("expected InjectContext to contain %q, got %q", wantHint, resp.InjectContext)
	}

	// 2. ctx agent checkpoint create --wait -> no duplicate wait hint.
	respWait := eng.Handle(context.Background(), hookwire.Request{
		Agent:      hookwire.AgentAgy,
		Event:      hookwire.EventPostTool,
		SessionID:  "sess-hint",
		CWD:        wt,
		ToolName:   "run_command",
		ToolArgs:   map[string]any{"command": "ctx agent checkpoint create --stage plan --wait"},
		ToolOutput: `{"id":"` + pageUUID + `","status":"open"}`,
	})
	if strings.Contains(respWait.InjectContext, "ctx agent page wait") {
		t.Fatalf("did not expect wait hint when --wait flag is set, got %q", respWait.InjectContext)
	}

	// 3. Failed tool call -> no wait hint.
	respErr := eng.Handle(context.Background(), hookwire.Request{
		Agent:      hookwire.AgentAgy,
		Event:      hookwire.EventPostTool,
		SessionID:  "sess-hint",
		CWD:        wt,
		ToolName:   "run_command",
		ToolArgs:   map[string]any{"command": "ctx agent page create --title Test"},
		ToolOutput: pageUUID,
		ToolError:  "exit status 1",
	})
	if strings.Contains(respErr.InjectContext, "ctx agent page wait") {
		t.Fatalf("did not expect wait hint on ToolError, got %q", respErr.InjectContext)
	}
}

func TestAuditV1SpoolFlushAutoProvisionAnd403Diagnostics(t *testing.T) {
	mem := store.NewMemoryStore()
	_ = mem.UpsertActor(context.Background(), store.Actor{
		ID:        "dev-1",
		Name:      "Dev 1",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-dev1-secret"),
		Active:    true,
	})
	_ = mem.UpsertActor(context.Background(), store.Actor{
		ID:        "viewer-1",
		Name:      "Viewer 1",
		Role:      contracts.RoleViewer,
		TokenHash: store.HashToken("tok-viewer-secret"),
		Active:    true,
	})

	router, _ := api.NewRouter(api.Dependencies{Repo: mem})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Fresh AuditSpool with unprovisioned producer_id flushes cleanly to real POST /api/v1/audit/batch -> 200 OK.
	spoolDir := t.TempDir()
	spool, err := harness.OpenAuditSpool(spoolDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	if _, err := spool.EnqueueEvent(contracts.AuditEvent{
		OccurredAt: time.Now().UTC(),
		ActorID:    "dev-1",
		AgentKind:  "agy",
		SessionID:  "sess-1",
		Phase:      contracts.PhaseImplement,
		HookEvent:  "pre_tool",
		Decision:   "allow",
	}); err != nil {
		t.Fatalf("Append: %v", err)
	}

	flushed, err := spool.FlushOnce(context.Background(), ts.Client(), ts.URL, "tok-dev1-secret", 20)
	if err != nil {
		t.Fatalf("expected auto-provisioned audit.v1 flush to succeed, got err: %v", err)
	}
	if flushed != 1 || spool.PendingCount() != 0 {
		t.Fatalf("expected flushed=1 pending=0, got flushed=%d pending=%d", flushed, spool.PendingCount())
	}

	// 2. Viewer token -> HTTP 403 with structured diagnostics, no secret token leak, and spool retained.
	if _, err := spool.EnqueueEvent(contracts.AuditEvent{
		OccurredAt: time.Now().UTC(),
		ActorID:    "viewer-1",
		AgentKind:  "agy",
		SessionID:  "sess-2",
		Phase:      contracts.PhaseImplement,
		HookEvent:  "pre_tool",
		Decision:   "allow",
	}); err != nil {
		t.Fatalf("Append 2: %v", err)
	}

	_, err = spool.FlushOnce(context.Background(), ts.Client(), ts.URL, "tok-viewer-secret", 20)
	if err == nil {
		t.Fatalf("expected HTTP 403 error for viewer token, got nil")
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, "HTTP 403") || !strings.Contains(errMsg, "producer_id=") || !strings.Contains(errMsg, "viewer role") {
		t.Fatalf("expected structured 403 diagnostic error, got: %q", errMsg)
	}
	if strings.Contains(errMsg, "tok-viewer-secret") {
		t.Fatalf("bearer token leaked in error message: %q", errMsg)
	}
	if spool.PendingCount() != 1 {
		t.Fatalf("expected unacknowledged batch to be retained in spool, pending=%d", spool.PendingCount())
	}
}
