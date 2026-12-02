package harness_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type noopOV struct{}

func (noopOV) Health(context.Context) error { return nil }
func (noopOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}

// TestTwoDevelopersLiveSSEDriftPropagation verifies the full E2E loop:
// Dev A works in a bound worktree under harnessd; Dev B updates the pinned spec
// in control-plane -> SSE pushes spec.updated -> harnessd updates Dev A's .context/brief.md
// and injects drift notice on Dev A's next before_turn hook.
func TestTwoDevelopersLiveSSEDriftPropagation(t *testing.T) {
	repo := store.NewMemoryStore()
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	setupCtx := context.Background()

	_ = repo.UpsertActor(setupCtx, store.Actor{ID: "dev-a", Name: "Dev A", Role: contracts.RoleMember, TokenHash: store.HashToken("tok-a"), Active: true})
	_ = repo.UpsertActor(setupCtx, store.Actor{ID: "dev-b", Name: "Dev B", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-b"), Active: true})

	sp, _, err := repo.UpsertSpec(setupCtx, "auth", "Auth Spec", "", "sha-v1")
	if err != nil {
		t.Fatal(err)
	}
	sp, err = repo.ApproveSpec(setupCtx, "auth", "sha-v1", sp.Revision, "dev-b")
	if err != nil {
		t.Fatal(err)
	}

	router, _ := api.NewRouter(api.Dependencies{Repo: repo, OV: noopOV{}, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	worktree := initTempGitRepo(t)
	// Use a short directory in /tmp so the Unix socket stays under macOS's 104-byte sun_path limit.
	sockDir, err := os.MkdirTemp("/tmp", "sdd-h-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "h.sock")
	daemon, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath:      sockPath,
		ControlPlaneURL: ts.URL,
		Token:           "tok-a",
		ActorID:         "dev-a",
		StateDir:        sockDir,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	daemon.Engine().RegisterSession(harness.SessionBinding{
		SessionID:    "sess-a",
		ActorID:      "dev-a",
		RepoName:     "demo",
		WorktreeRoot: worktree,
		Phase:        contracts.PhaseImplement,
		SpecID:       sp.ID,
		SpecSlug:     "auth",
		SpecTitle:    "Auth Spec",
		SpecSHA256:   "sha-v1",
		SpecApproved: true,
	})

	errCh := make(chan error, 1)
	go func() { errCh <- daemon.Start(ctx) }()

	// Wait for socket to come up and SSE to subscribe.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-errCh:
			t.Fatalf("daemon.Start failed early: %v", err)
		default:
		}
		if _, err := os.Stat(sockPath); err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)

	// Dev B updates the pinned spec -> control-plane appends spec.updated event.
	_, _, _ = repo.UpsertSpec(ctx, "auth", "Auth Spec v2", "", "sha-v2")
	_, _ = repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventSpecUpdated,
		EntityID: sp.ID,
		SpecID:   sp.ID,
		Revision: 3,
		Summary:  "Dev B updated auth spec to v2",
		Payload:  map[string]any{"slug": "auth", "current_sha256": "sha-v2"},
	})

	// Wait for harnessd to materialize updated .context/brief.md with SPEC DRIFT warning.
	briefPath := filepath.Join(worktree, ".context", "brief.md")
	var briefText string
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(briefPath); err == nil && strings.Contains(string(raw), "SPEC DRIFT") {
			briefText = string(raw)
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(briefText, "SPEC DRIFT") {
		t.Fatalf("expected SPEC DRIFT in .context/brief.md after SSE update, got:\n%s", briefText)
	}

	// Dev A's next before_turn receives the drift warning inline.
	resp := daemon.Engine().Handle(ctx, hookwire.Request{
		Agent:  hookwire.AgentPiGo,
		Event:  hookwire.EventBeforeTurn,
		CWD:    worktree,
		Prompt: "continue coding",
	})
	if !strings.Contains(resp.InjectContext, "SPEC DRIFT") {
		t.Fatalf("expected SPEC DRIFT in before_turn inject_context, got %+v", resp)
	}

	// Verify /health still 200 on control-plane.
	hResp, err := http.Get(ts.URL + "/health")
	if err != nil || hResp.StatusCode != http.StatusOK {
		t.Fatalf("health failed: %v", err)
	}
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(hResp.Body)
	hResp.Body.Close()
	var parsed map[string]any
	if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil || parsed["status"] != "ok" {
		t.Fatalf("unexpected health body: %s", buf.String())
	}
}
