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
	"sync/atomic"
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

// TestTwoDevelopersLiveSSEDriftPropagation проверяет полный сквозной (E2E) цикл:
// Dev A работает в привязанном worktree под управлением harnessd; Dev B обновляет закрепленную спецификацию
// в control-plane -> SSE отправляет spec.updated -> harnessd обновляет .context/brief.md для Dev A
// и добавляет предупреждение о дрейфе при следующем хуке before_turn у Dev A.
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

	// Cancel SSE client before defer ts.Close() (LIFO) to avoid httptest.Server shutdown deadlock.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	worktree := initTempGitRepo(t)
	// Использовать короткий каталог в /tmp, чтобы путь Unix-сокета укладывался в лимит sun_path 104 байта в macOS.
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

	// Дождаться поднятия сокета и подписки SSE.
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

	// Dev B обновляет закрепленную спецификацию -> control-plane добавляет событие spec.updated.
	_, _, _ = repo.UpsertSpec(ctx, "auth", "Auth Spec v2", "", "sha-v2")
	_, _ = repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventSpecUpdated,
		EntityID: sp.ID,
		SpecID:   sp.ID,
		Revision: 3,
		Summary:  "Dev B updated auth spec to v2",
		Payload:  map[string]any{"slug": "auth", "current_sha256": "sha-v2"},
	})

	// Дождаться, пока harnessd материализует обновленный .context/brief.md с предупреждением SPEC DRIFT.
	briefPath := filepath.Join(worktree, ".ctx", "brief.md")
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

	// Следующий before_turn у Dev A получает предупреждение о дрейфе напрямую.
	resp := daemon.Engine().Handle(ctx, hookwire.Request{
		Agent:  hookwire.AgentPiGo,
		Event:  hookwire.EventBeforeTurn,
		CWD:    worktree,
		Prompt: "continue coding",
	})
	if !strings.Contains(resp.InjectContext, "SPEC DRIFT") {
		t.Fatalf("expected SPEC DRIFT in before_turn inject_context, got %+v", resp)
	}

	// Проверить, что /health в control-plane по-прежнему возвращает 200.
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

func TestDaemonSSEContextSyncUpdatesAndPreservesMaterials(t *testing.T) {
	ctx := context.Background()
	worktree := initTempGitRepo(t)

	var failPack bool
	mockCP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/context/pack" {
			http.NotFound(w, r)
			return
		}
		if failPack {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"materials": []map[string]any{
				{
					"material_id": "m-fresh",
					"title":       "Synced Architecture",
					"zone":        "confirmed",
					"reason":      "spec_match",
					"viking_uri":  "viking://resources/git/arch.md",
					"blob_sha256": "aaaabbbbccccdddd",
					"body_text":   "fresh architecture doc",
				},
			},
		})
	}))
	defer mockCP.Close()

	sockDir := t.TempDir()
	daemon, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath:      filepath.Join(sockDir, "h.sock"),
		ControlPlaneURL: mockCP.URL,
		Token:           "tok-dev",
		ActorID:         "dev-1",
		StateDir:        sockDir,
	}, nil)
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	daemon.Engine().RegisterSession(harness.SessionBinding{
		SessionID:    "sess-sync",
		ActorID:      "dev-1",
		RepoName:     "demo",
		WorktreeRoot: worktree,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "auth",
		SpecSHA256:   "sha-auth-1",
		SpecApproved: true,
	})

	// 1. При доступном control-plane SSE context.updated материализует свежие материалы.
	if err := daemon.ApplyEventEffectsDurably(ctx, contracts.Event{
		Seq:     10,
		Kind:    contracts.EventContextUpdated,
		Summary: "Updated architecture guide",
	}); err != nil {
		t.Fatalf("ApplyEventEffectsDurably online: %v", err)
	}
	syncedFile := filepath.Join(worktree, ".ctx", "materials", "01-synced-architecture.md")
	if _, err := os.Stat(syncedFile); err != nil {
		t.Fatalf("expected synced material %s: %v", syncedFile, err)
	}

	// 2. При недоступном control-plane SSE context.updated сохраняет ранее материализованные файлы.
	failPack = true
	if err := daemon.ApplyEventEffectsDurably(ctx, contracts.Event{
		Seq:     11,
		Kind:    contracts.EventContextUpdated,
		Summary: "Offline update event",
	}); err != nil {
		t.Fatalf("ApplyEventEffectsDurably offline: %v", err)
	}
	if _, err := os.Stat(syncedFile); err != nil {
		t.Fatalf("expected existing material %s to be preserved when control-plane fails: %v", syncedFile, err)
	}
	briefRaw, err := os.ReadFile(filepath.Join(worktree, ".ctx", "brief.md"))
	if err != nil {
		t.Fatalf("read brief.md: %v", err)
	}
	if !strings.Contains(string(briefRaw), "01-synced-architecture.md") || strings.Contains(string(briefRaw), "(none)") {
		t.Fatalf("expected brief.md to preserve material index during offline SSE sync, got:\n%s", string(briefRaw))
	}
}

func TestDaemonSSEReconnectBackOffAndCleanCancel(t *testing.T) {
	var attempts atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/events" {
			attempts.Add(1)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer ts.Close()

	sockDir, err := os.MkdirTemp("/tmp", "sdd-bo-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })

	d, err := harness.NewDaemon(harness.DaemonConfig{
		SocketPath:      filepath.Join(sockDir, "h.sock"),
		ControlPlaneURL: ts.URL,
		ActorID:         "dev-1",
		StateDir:        sockDir,
	}, nil)
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- d.Start(ctx) }()

	// Дождаться минимум 2 попыток переподключения (первая сразу + вторая после ~500ms backoff).
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && attempts.Load() < 2 {
		time.Sleep(25 * time.Millisecond)
	}
	if got := attempts.Load(); got < 2 {
		cancel()
		t.Fatalf("expected at least 2 SSE reconnect attempts, got %d", got)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("expected clean shutdown on cancel, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("daemon.Start did not exit promptly after context cancel")
	}
}
