package ctxclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func TestSyncWorktreeLeaseState(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// Create .ctx/session.json with phase=review
	if err := SaveSessionBinding(dir, harness.SessionBinding{
		WorktreeRoot: dir,
		Branch:       "feat/demo-change",
		Phase:        contracts.PhaseReview,
		SpecSlug:     "demo-change",
		TaskID:       "11111111-1111-1111-1111-111111111111",
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}
	// Create openspec/changes/demo-change/tasks.md with 3/3 done
	tasksPath := filepath.Join(dir, "openspec", "changes", "demo-change", "tasks.md")
	if err := os.MkdirAll(filepath.Dir(tasksPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(tasksPath, []byte("# Tasks\n- [x] 1. One\n- [x] 2. Two\n- [x] 3. Three\n"), 0o644); err != nil {
		t.Fatalf("write tasks.md: %v", err)
	}

	var got leaseHeartbeatPayload
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/leases":
			_, _ = w.Write([]byte(`{"leases":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/leases/heartbeat":
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Errorf("decode heartbeat: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"lease":{}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	cl := New(ts.URL, "tok")
	err := SyncWorktreeLeaseState(context.Background(), cl, dir, LeaseSyncOptions{
		Change:          "demo-change",
		State:           "waiting_human",
		WaitingPageID:   "22222222-2222-2222-2222-222222222222",
		ActivitySummary: "waiting on checkpoint",
	})
	if err != nil {
		t.Fatalf("SyncWorktreeLeaseState: %v", err)
	}
	if got.Phase != contracts.PhaseReview {
		t.Fatalf("expected phase=review, got %q", got.Phase)
	}
	if got.TaskProgress != "3/3" {
		t.Fatalf("expected task_progress=3/3, got %q", got.TaskProgress)
	}
	if got.State != "waiting_human" {
		t.Fatalf("expected state=waiting_human, got %q", got.State)
	}
	if got.WaitingPageID != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("expected waiting_page_id, got %q", got.WaitingPageID)
	}
	if got.TaskID != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("expected task_id, got %q", got.TaskID)
	}
	if got.SessionID == "" {
		t.Fatalf("expected non-empty session_id")
	}
}

func TestSyncWorktreeLeaseStateSessionIDPriority(t *testing.T) {
	dir := t.TempDir()
	if err := SaveSessionBinding(dir, harness.SessionBinding{
		WorktreeRoot:        dir,
		Branch:              "feat/session-prio",
		Phase:               contracts.PhaseImplement,
		SpecSlug:            "session-prio",
		AgentConversationID: "conv-from-binding",
	}); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	var gotSessionID string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/leases":
			_, _ = w.Write([]byte(`{"leases":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/leases/heartbeat":
			var p leaseHeartbeatPayload
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				t.Errorf("decode heartbeat: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			gotSessionID = p.SessionID
			_, _ = w.Write([]byte(`{"lease":{}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	cl := New(ts.URL, "tok")
	clearEnv := func(t *testing.T) {
		t.Helper()
		for _, k := range []string{"SDD_SESSION_ID", "AGY_CONVERSATION_ID", "CODEX_SESSION_ID", "PI_SESSION_ID", "SDD_AGENT_SESSION_ID"} {
			t.Setenv(k, "")
		}
	}

	t.Run("binding_agent_conversation_id", func(t *testing.T) {
		clearEnv(t)
		gotSessionID = ""
		if err := SyncWorktreeLeaseState(context.Background(), cl, dir, LeaseSyncOptions{}); err != nil {
			t.Fatalf("SyncWorktreeLeaseState: %v", err)
		}
		if gotSessionID != "conv-from-binding" {
			t.Fatalf("expected conv-from-binding, got %q", gotSessionID)
		}
	})

	t.Run("pi_session_id", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("PI_SESSION_ID", "pi-sess-1")
		gotSessionID = ""
		if err := SyncWorktreeLeaseState(context.Background(), cl, dir, LeaseSyncOptions{}); err != nil {
			t.Fatalf("SyncWorktreeLeaseState: %v", err)
		}
		if gotSessionID != "pi-sess-1" {
			t.Fatalf("expected pi-sess-1, got %q", gotSessionID)
		}
	})

	t.Run("codex_overrides_pi", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("PI_SESSION_ID", "pi-sess-1")
		t.Setenv("CODEX_SESSION_ID", "codex-sess-2")
		gotSessionID = ""
		if err := SyncWorktreeLeaseState(context.Background(), cl, dir, LeaseSyncOptions{}); err != nil {
			t.Fatalf("SyncWorktreeLeaseState: %v", err)
		}
		if gotSessionID != "codex-sess-2" {
			t.Fatalf("expected codex-sess-2, got %q", gotSessionID)
		}
	})

	t.Run("agy_overrides_codex", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("CODEX_SESSION_ID", "codex-sess-2")
		t.Setenv("AGY_CONVERSATION_ID", "agy-42")
		gotSessionID = ""
		if err := SyncWorktreeLeaseState(context.Background(), cl, dir, LeaseSyncOptions{}); err != nil {
			t.Fatalf("SyncWorktreeLeaseState: %v", err)
		}
		if gotSessionID != "agy-42" {
			t.Fatalf("expected agy-42, got %q", gotSessionID)
		}
	})

	t.Run("sdd_session_id_highest_priority", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("AGY_CONVERSATION_ID", "agy-42")
		t.Setenv("SDD_SESSION_ID", "sdd-99")
		gotSessionID = ""
		if err := SyncWorktreeLeaseState(context.Background(), cl, dir, LeaseSyncOptions{}); err != nil {
			t.Fatalf("SyncWorktreeLeaseState: %v", err)
		}
		if gotSessionID != "sdd-99" {
			t.Fatalf("expected sdd-99, got %q", gotSessionID)
		}
	})
}
