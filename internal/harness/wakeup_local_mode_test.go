package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestRecordPageDecisionDeliveredOnceOnNextHook(t *testing.T) {
	eng, err := NewEngine(EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	wt := t.TempDir()
	eng.RegisterSession(SessionBinding{
		SessionID:    "sess-wake-1",
		ActorID:      "dev-1",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseImplement,
	})
	d := &Daemon{engine: eng}
	ctx := context.Background()

	if ok := d.RecordPageDecision(wt, PageDecision{
		PageID:      "page-101",
		Decision:    "approve",
		ActorID:     "lead-1",
		SelectedIDs: []string{"opt-a"},
		Summary:     "proceed with plan",
	}); !ok {
		t.Fatalf("expected RecordPageDecision to match worktree session")
	}

	// Next hook call (PreTool) receives the unread verdict in InjectContext.
	pre1 := eng.Handle(ctx, hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		CWD:       wt,
		SessionID: "sess-wake-1",
		ToolName:  "Read",
		ToolArgs:  map[string]any{"path": "README.md"},
	})
	if pre1.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow on PreTool Read, got %+v", pre1)
	}
	for _, want := range []string{
		"[ActionPage Decision]",
		"ActionPage page-101 verdict received",
		"decision=approve",
		"by=lead-1",
		"selected=[opt-a]",
		"ctx agent page get --id page-101",
	} {
		if !strings.Contains(pre1.InjectContext, want) {
			t.Fatalf("expected %q in PreTool InjectContext, got:\n%s", want, pre1.InjectContext)
		}
	}

	// Subsequent hook call must not repeat the already-delivered verdict.
	post1 := eng.Handle(ctx, hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPostTool,
		CWD:       wt,
		SessionID: "sess-wake-1",
		ToolName:  "Read",
		ToolArgs:  map[string]any{"path": "README.md"},
	})
	if strings.Contains(post1.InjectContext, "page-101") {
		t.Fatalf("expected delivered verdict not to repeat on PostTool, got:\n%s", post1.InjectContext)
	}

	// Recording by session ID also delivers on the next hook call.
	if ok := d.RecordPageDecision("sess-wake-1", PageDecision{
		PageID:   "page-202",
		Decision: "reject",
		ActorID:  "lead-1",
	}); !ok {
		t.Fatalf("expected RecordPageDecision to match by SessionID")
	}
	post2 := eng.Handle(ctx, hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPostTool,
		CWD:       wt,
		SessionID: "sess-wake-1",
		ToolName:  "Read",
		ToolArgs:  map[string]any{"path": "README.md"},
	})
	if !strings.Contains(post2.InjectContext, "page-202") || !strings.Contains(post2.InjectContext, "decision=reject") {
		t.Fatalf("expected page-202 verdict in PostTool InjectContext, got:\n%s", post2.InjectContext)
	}

	// EventActionPageResponded via ApplyEventEffectsDurably wakes mid-turn on PreTool.
	if err := d.ApplyEventEffectsDurably(ctx, contracts.Event{
		Seq:      11,
		Kind:     contracts.EventActionPageResponded,
		EntityID: "page-303",
		Payload: map[string]any{
			"page_id":            "page-303",
			"created_by":         "dev-1",
			"created_by_session": "sess-wake-1",
			"actor_id":           "lead-1",
			"selected_ids":       []any{"opt-b"},
		},
	}); err != nil {
		t.Fatalf("ApplyEventEffectsDurably: %v", err)
	}
	pre2 := eng.Handle(ctx, hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		CWD:       wt,
		SessionID: "sess-wake-1",
		ToolName:  "Read",
		ToolArgs:  map[string]any{"path": "README.md"},
	})
	if !strings.Contains(pre2.InjectContext, "page-303") || !strings.Contains(pre2.InjectContext, "selected=[opt-b]") {
		t.Fatalf("expected SSE ActionPage verdict on mid-turn PreTool, got:\n%s", pre2.InjectContext)
	}
	pre3 := eng.Handle(ctx, hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPreTool,
		CWD:       wt,
		SessionID: "sess-wake-1",
		ToolName:  "Read",
		ToolArgs:  map[string]any{"path": "README.md"},
	})
	if strings.Contains(pre3.InjectContext, "page-303") {
		t.Fatalf("expected SSE ActionPage verdict not to repeat on next PreTool, got:\n%s", pre3.InjectContext)
	}
}

func sendHookwireOverSocket(t *testing.T, sockPath string, req hookwire.Request) hookwire.Response {
	t.Helper()
	conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
	if err != nil {
		t.Fatalf("dial unix %s: %v", sockPath, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		t.Fatalf("write request: %v", err)
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	var resp hookwire.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	return resp
}

func TestDaemonLocalModeSkipsHubAndServesLocalPolicy(t *testing.T) {
	cases := []struct {
		name      string
		localMode bool
		mode      string
	}{
		{name: "LocalModeBool", localMode: true},
		{name: "ModeLocalString", mode: "local"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hubHits atomic.Int32
			fakeHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hubHits.Add(1)
				http.Error(w, "hub should not be called in local mode", http.StatusServiceUnavailable)
			}))
			defer fakeHub.Close()

			tmp := t.TempDir()
			sockDir, err := os.MkdirTemp("/tmp", "ctx-local-*")
			if err != nil {
				t.Fatalf("MkdirTemp socket dir: %v", err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
			sockPath := filepath.Join(sockDir, "h.sock")
			stateDir := filepath.Join(tmp, "state")
			wt := filepath.Join(tmp, "wt")
			if err := os.MkdirAll(wt, 0o755); err != nil {
				t.Fatalf("MkdirAll wt: %v", err)
			}

			var logBuf bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))

			d, err := NewDaemon(DaemonConfig{
				SocketPath:      sockPath,
				StateDir:        stateDir,
				ControlPlaneURL: fakeHub.URL,
				Token:           "local-test-token",
				ActorID:         "dev-local",
				LocalMode:       tc.localMode,
				Mode:            tc.mode,
			}, logger)
			if err != nil {
				t.Fatalf("NewDaemon: %v", err)
			}
			d.Engine().RegisterSession(SessionBinding{
				SessionID:    "sess-local-1",
				ActorID:      "dev-local",
				WorktreeRoot: wt,
				Phase:        contracts.PhaseSpec,
			})

			ctx, cancel := context.WithCancel(context.Background())
			doneCh := make(chan error, 1)
			go func() {
				doneCh <- d.Start(ctx)
			}()

			// Wait for Unix socket to come up.
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				if conn, err := net.DialTimeout("unix", sockPath, 100*time.Millisecond); err == nil {
					_ = conn.Close()
					break
				}
				time.Sleep(20 * time.Millisecond)
			}

			healthResp := sendHookwireOverSocket(t, sockPath, hookwire.Request{
				Event: hookwire.EventHealth,
			})
			if healthResp.Decision != hookwire.DecisionAllow || healthResp.Health == nil {
				t.Fatalf("expected healthy response, got %+v", healthResp)
			}
			if healthResp.Health.SSE.State != "disabled" || healthResp.Health.SSE.Connected {
				t.Fatalf("expected SSE disabled in local mode, got %+v", healthResp.Health.SSE)
			}

			// Local policy gate: Read is allowed in PhaseSpec, Write to production code is denied.
			readResp := sendHookwireOverSocket(t, sockPath, hookwire.Request{
				Agent:     hookwire.AgentAgy,
				Event:     hookwire.EventPreTool,
				CWD:       wt,
				SessionID: "sess-local-1",
				ToolName:  "Read",
				ToolArgs:  map[string]any{"path": "README.md"},
			})
			if readResp.Decision != hookwire.DecisionAllow {
				t.Fatalf("expected Read allowed in PhaseSpec, got %+v", readResp)
			}

			writeResp := sendHookwireOverSocket(t, sockPath, hookwire.Request{
				Agent:     hookwire.AgentAgy,
				Event:     hookwire.EventPreTool,
				CWD:       wt,
				SessionID: "sess-local-1",
				ToolName:  "Write",
				ToolArgs:  map[string]any{"path": "cmd/app/main.go"},
			})
			if writeResp.Decision != hookwire.DecisionDeny {
				t.Fatalf("expected Write to cmd/app/main.go denied in PhaseSpec, got %+v", writeResp)
			}

			// Explicit Hub helper calls must also be no-ops in local mode.
			if actor := d.ResolveActorFromControlPlane(ctx); actor != "" {
				t.Fatalf("expected empty ResolveActorFromControlPlane in local mode, got %q", actor)
			}

			cancel()
			if err := <-doneCh; err != nil {
				t.Fatalf("Daemon.Start returned error: %v", err)
			}

			if hits := hubHits.Load(); hits != 0 {
				t.Fatalf("expected 0 outbound HTTP/SSE calls to Hub in local mode, got %d", hits)
			}
			logs := logBuf.String()
			if strings.Contains(logs, "level=WARN") || strings.Contains(logs, "level=ERROR") {
				t.Fatalf("expected no WARN/ERROR logs in local mode, got:\n%s", logs)
			}
			if !strings.Contains(logs, "mode=local") {
				t.Fatalf("expected mode=local in startup log, got:\n%s", logs)
			}
		})
	}
}
