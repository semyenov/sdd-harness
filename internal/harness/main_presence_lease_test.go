package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestMainPresenceLeasesPublishBothAgentsAndRoutePeerConsult(t *testing.T) {
	repoDir := filepath.Join(t.TempDir(), "sdd-harness")
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	eng, err := NewEngine(EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.SetDefaultActorID("dev-1")
	eng.RegisterSession(SessionBinding{
		SessionID:    "root-wt-uuid",
		ActorID:      "dev-1",
		RepoName:     "sdd-harness",
		WorktreeRoot: repoDir,
		Branch:       "main",
		Phase:        contracts.PhaseSpec,
	})

	// Both agy (busy) and codex (idle after Stop) interact on main in phase=spec.
	_ = eng.Handle(context.Background(), hookwire.Request{
		Event:     hookwire.EventBeforeTurn,
		Agent:     hookwire.AgentAgy,
		CWD:       repoDir,
		SessionID: "sess-agy-1",
	})
	_ = eng.Handle(context.Background(), hookwire.Request{
		Event:     hookwire.EventBeforeTurn,
		Agent:     hookwire.AgentCodex,
		CWD:       repoDir,
		SessionID: "sess-codex-1",
	})
	_ = eng.Handle(context.Background(), hookwire.Request{
		Event:     hookwire.EventStop,
		Agent:     hookwire.AgentCodex,
		CWD:       repoDir,
		SessionID: "sess-codex-1",
	})

	// 1. Neither agent triggers worktree lease conflict on main (phase=spec, SpecSlug=="").
	sess := eng.resolveSession(repoDir, "sess-agy-1")
	if conflict, reason, _ := eng.CheckAndClaimWorktreeLease(sess, hookwire.Request{
		Agent:     hookwire.AgentAgy,
		SessionID: "sess-agy-1",
	}); conflict {
		t.Fatalf("unexpected conflict for agy on main: %q", reason)
	}
	if conflict, reason, _ := eng.CheckAndClaimWorktreeLease(sess, hookwire.Request{
		Agent:     hookwire.AgentCodex,
		SessionID: "sess-codex-1",
	}); conflict {
		t.Fatalf("unexpected conflict for codex on main: %q", reason)
	}

	// 2. syncLeasesOnce publishes separate presence leases for both agy and codex.
	var (
		mu         sync.Mutex
		heartbeats = make(map[string]map[string]any)
	)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/leases/heartbeat":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			wk, _ := body["worktree_key"].(string)
			mu.Lock()
			heartbeats[wk] = body
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"lease":{"worktree_key":"` + wk + `"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/leases":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"leases":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	d := &Daemon{
		cfg: DaemonConfig{
			ControlPlaneURL: ts.URL,
			Token:           "tok-presence",
		},
		engine: eng,
		http:   ts.Client(),
	}
	d.syncLeasesOnce(context.Background())

	mu.Lock()
	agyHB, okAgy := heartbeats["sdd-harness/main@agy"]
	codexHB, okCodex := heartbeats["sdd-harness/main@codex"]
	mu.Unlock()
	if !okAgy || agyHB["session_id"] != "sess-agy-1" || agyHB["state"] != "working" {
		t.Fatalf("expected working presence lease for agy, got ok=%v body=%#v", okAgy, agyHB)
	}
	if !okCodex || codexHB["session_id"] != "sess-codex-1" || codexHB["state"] != "idle" {
		t.Fatalf("expected idle presence lease for codex, got ok=%v body=%#v", okCodex, codexHB)
	}

	// 3. DeliverPeerConsultNotice routes to codex on main by worktree_key and does NOT leak to agy.
	notice := "Peer consult [msg=m-1, task=t-1] from sess-agy-1 -- read via ctx agent mail list --task-id t-1"
	targets, delivered := eng.DeliverPeerConsultNotice(notice, "dev-1", "", "sdd-harness/main@codex", "sess-agy-1")
	if !delivered {
		t.Fatalf("expected peer consult to be delivered to codex presence session")
	}
	if len(targets) != 1 || targets[0].AgentKind != hookwire.AgentCodex || targets[0].SessionID != "sess-codex-1" {
		t.Fatalf("expected WakeTarget for idle codex sess-codex-1, got %+v", targets)
	}

	// agy BeforeTurn must NOT receive codex's peer notice.
	respAgy := eng.Handle(context.Background(), hookwire.Request{
		Event:     hookwire.EventBeforeTurn,
		Agent:     hookwire.AgentAgy,
		CWD:       repoDir,
		SessionID: "sess-agy-1",
	})
	if strings.Contains(respAgy.InjectContext, "Peer consult [msg=m-1") {
		t.Fatalf("codex peer notice leaked into agy BeforeTurn:\n%s", respAgy.InjectContext)
	}

	// codex BeforeTurn MUST receive its peer notice.
	respCodex := eng.Handle(context.Background(), hookwire.Request{
		Event:     hookwire.EventBeforeTurn,
		Agent:     hookwire.AgentCodex,
		CWD:       repoDir,
		SessionID: "sess-codex-1",
	})
	if !strings.Contains(respCodex.InjectContext, "Peer consult [msg=m-1") {
		t.Fatalf("expected codex BeforeTurn to receive peer notice, got:\n%s", respCodex.InjectContext)
	}
}
