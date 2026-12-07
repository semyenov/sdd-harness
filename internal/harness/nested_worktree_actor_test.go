package harness_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func writeSessionJSON(t *testing.T, dir string, b harness.SessionBinding) {
	t.Helper()
	p := harness.SessionFilePath(dir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestEngineAutoResolvesSingleActiveNestedWorktree(t *testing.T) {
	root := t.TempDir()
	// Холостой корень: phase=spec, spec_slug="".
	writeSessionJSON(t, root, harness.SessionBinding{
		SessionID:    "root-sess",
		ActorID:      "dev",
		WorktreeRoot: root,
		Phase:        contracts.PhaseSpec,
	})

	wt1 := filepath.Join(root, ".worktrees", "feat-alpha")
	writeSessionJSON(t, wt1, harness.SessionBinding{
		SessionID:    "wt1-sess",
		ActorID:      "dev",
		WorktreeRoot: wt1,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "alpha",
		SpecSHA256:   "abcdef1234567890",
		SpecApproved: true,
	})

	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}

	// 1. При ровно одном активном worktree в implement SessionStart, BeforeTurn и Stop из корня резолвят wt1.
	respStart := eng.Handle(context.Background(), hookwire.Request{
		Event: hookwire.EventSessionStart,
		CWD:   root,
	})
	if respStart.Decision != hookwire.DecisionAllow || !strings.Contains(respStart.InjectContext, "phase=implement") || !strings.Contains(respStart.InjectContext, "alpha") {
		t.Fatalf("expected SessionStart to resolve nested worktree alpha, got %+v", respStart)
	}
	resp := eng.Handle(context.Background(), hookwire.Request{
		Event: hookwire.EventBeforeTurn,
		CWD:   root,
	})
	if resp.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow on BeforeTurn with single active worktree, got %+v", resp)
	}
	if !strings.Contains(resp.InjectContext, "phase=implement") || !strings.Contains(resp.InjectContext, "alpha") {
		t.Fatalf("expected guidance for nested worktree alpha (implement), got:\n%s", resp.InjectContext)
	}

	// Stop на корне с единственным активным implement worktree запускает проверки из wt1/.harness/checks.json.
	wt1Git := initTempGitRepo(t)
	_ = os.RemoveAll(wt1)
	if err := os.Symlink(wt1Git, wt1); err != nil {
		t.Fatal(err)
	}
	writeSessionJSON(t, wt1Git, harness.SessionBinding{
		SessionID:    "wt1-sess",
		ActorID:      "dev",
		WorktreeRoot: wt1Git,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "alpha",
		SpecSHA256:   "abcdef1234567890",
		SpecApproved: true,
	})
	if err := os.MkdirAll(filepath.Join(wt1Git, ".harness"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt1Git, ".harness", "checks.json"), []byte(`{"steps":[{"name":"fail-check","command":["false"],"timeout_seconds":5}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	respStop := eng.Handle(context.Background(), hookwire.Request{
		Event: hookwire.EventStop,
		CWD:   root,
	})
	if respStop.Decision != hookwire.DecisionContinue || !strings.Contains(respStop.Reason, "fail-check") {
		t.Fatalf("expected Stop from root to run nested wt1 checks.json and return DecisionContinue, got %+v", respStop)
	}

	// Если единственный worktree находится в phase=review, он также авто-резолвится; если в phase=spec -- корень не перехватывается.
	writeSessionJSON(t, wt1, harness.SessionBinding{
		SessionID:    "wt1-sess",
		ActorID:      "dev",
		WorktreeRoot: wt1,
		Phase:        contracts.PhaseReview,
		SpecSlug:     "alpha",
		SpecSHA256:   "abcdef1234567890",
		SpecApproved: true,
	})
	respRev := eng.Handle(context.Background(), hookwire.Request{Event: hookwire.EventBeforeTurn, CWD: root})
	if !strings.Contains(respRev.InjectContext, "phase=review") || !strings.Contains(respRev.InjectContext, "alpha") {
		t.Fatalf("expected review nested worktree to auto-resolve, got:\n%s", respRev.InjectContext)
	}
	writeSessionJSON(t, wt1, harness.SessionBinding{
		SessionID:    "wt1-sess",
		ActorID:      "dev",
		WorktreeRoot: wt1,
		Phase:        contracts.PhaseSpec,
		SpecSlug:     "alpha",
	})
	respSpec := eng.Handle(context.Background(), hookwire.Request{Event: hookwire.EventBeforeTurn, CWD: root})
	if !strings.Contains(respSpec.InjectContext, "phase=spec") || strings.Contains(respSpec.InjectContext, "worktree="+wt1) {
		t.Fatalf("nested worktree in phase=spec must not hijack root, got:\n%s", respSpec.InjectContext)
	}

	// Возвращаем wt1 в implement и добавляем второй активный worktree -> корень НЕ должен угадывать случайный worktree.
	writeSessionJSON(t, wt1, harness.SessionBinding{
		SessionID:    "wt1-sess",
		ActorID:      "dev",
		WorktreeRoot: wt1,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "alpha",
		SpecSHA256:   "abcdef1234567890",
		SpecApproved: true,
	})
	wt2 := filepath.Join(root, ".worktrees", "feat-beta")
	writeSessionJSON(t, wt2, harness.SessionBinding{
		SessionID:    "wt2-sess",
		ActorID:      "dev",
		WorktreeRoot: wt2,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "beta",
		SpecSHA256:   "1234567890abcdef",
		SpecApproved: true,
	})
	resp2 := eng.Handle(context.Background(), hookwire.Request{
		Event: hookwire.EventBeforeTurn,
		CWD:   root,
	})
	if strings.Contains(resp2.InjectContext, "spec=alpha") || strings.Contains(resp2.InjectContext, "spec=beta") {
		t.Fatalf("with 2 active worktrees engine must not guess either one, got:\n%s", resp2.InjectContext)
	}
}

func TestDaemonResolvesRealActorIDFromControlPlaneForSSENotices(t *testing.T) {
	cp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/me" && r.Header.Get("Authorization") == "Bearer tok-real" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"dev-1","name":"Developer 1","role":"member"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer cp.Close()

	stateDir := t.TempDir()
	d, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath:      filepath.Join(stateDir, "harnessd.sock"),
		StateDir:        stateDir,
		ControlPlaneURL: cp.URL,
		Token:           "tok-real",
		ActorID:         "agent-host",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	wt := t.TempDir()
	writeSessionJSON(t, wt, harness.SessionBinding{
		SessionID:    "s1",
		ActorID:      "dev", // placeholder из .ctx/session.json
		WorktreeRoot: wt,
		Phase:        contracts.PhaseSpec,
	})

	// Сначала загружаем сессию с placeholder "dev", затем резолвим реальный actor_id через /api/v1/me.
	_ = d.Engine().Handle(context.Background(), hookwire.Request{Event: hookwire.EventSessionStart, CWD: wt})
	gotActor := d.ResolveActorFromControlPlane(context.Background())
	if gotActor != "dev-1" {
		t.Fatalf("expected resolved actor dev-1, got %q", gotActor)
	}

	// Целевое SSE-уведомление для dev-1 должно попасть в PendingNotices и в BeforeTurn.
	d.Engine().BroadcastNoticeForActors(1, "Action page answered for dev-1", "dev-1")
	resp := d.Engine().Handle(context.Background(), hookwire.Request{Event: hookwire.EventBeforeTurn, CWD: wt})
	if !strings.Contains(resp.InjectContext, "Action page answered for dev-1") {
		t.Fatalf("expected targeted SSE notice for resolved actor dev-1 in BeforeTurn, got:\n%s", resp.InjectContext)
	}
}

func TestLocalSpecDriftDetectedEvenWithSpecIDSet(t *testing.T) {
	wt := t.TempDir()
	specDir := filepath.Join(wt, "openspec", "changes", "demo", "specs", "team-context-hub")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(wt, "openspec", "changes", "demo", "proposal.md"), []byte("# Demo\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wt, "openspec", "changes", "demo", "tasks.md"), []byte("- [ ] task 1\n"), 0o644)
	specContent := "# Capability: team-context-hub\n\n## ADDED Requirements\n\n### Requirement: Demo\nThe system SHALL work.\n\n#### Scenario: Works\n- **WHEN** called\n- **THEN** ok\n"
	_ = os.WriteFile(filepath.Join(specDir, "spec.md"), []byte(specContent), 0o644)

	writeSessionJSON(t, wt, harness.SessionBinding{
		SessionID:    "s-drift",
		ActorID:      "dev-1",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseImplement,
		SpecID:       "server-spec-id-1",
		SpecSlug:     "demo",
		SpecSHA256:   "0000000000000000000000000000000000000000000000000000000000000000",
		SpecApproved: true,
	})

	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	resp := eng.Handle(context.Background(), hookwire.Request{Event: hookwire.EventBeforeTurn, CWD: wt})
	if !strings.Contains(resp.InjectContext, "LOCAL SPEC CHANGED") {
		t.Fatalf("expected LOCAL SPEC CHANGED even when SpecID is also set, got:\n%s", resp.InjectContext)
	}
}
