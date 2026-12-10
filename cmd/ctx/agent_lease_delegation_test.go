package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestAgentLeaseRegisterWithParentFlagsAndEnv(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("SDD_PARENT_WORKTREE_KEY", "wt-env-parent")
	t.Setenv("SDD_PARENT_SESSION_ID", "sess-env-parent")

	var gotPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/leases/heartbeat" && r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&gotPayload)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"lease":{"worktree_key":"wt-child","parent_worktree_key":"wt-env-parent","parent_session_id":"sess-env-parent","role":"reviewer"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	workDir := t.TempDir()
	var out bytes.Buffer
	cli := &CLI{
		URL:   srv.URL,
		Token: "test-token",
		out:   &out,
	}
	cmd := &AgentLeaseRegisterCmd{
		Dir:       workDir,
		Key:       "wt-child",
		Role:      "reviewer",
		SessionID: "sess-child",
		Phase:     "review",
		JSON:      true,
	}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("register run: %v", err)
	}
	if gotPayload["parent_worktree_key"] != "wt-env-parent" {
		t.Fatalf("expected parent_worktree_key=wt-env-parent, got %v", gotPayload["parent_worktree_key"])
	}
	if gotPayload["parent_session_id"] != "sess-env-parent" {
		t.Fatalf("expected parent_session_id=sess-env-parent, got %v", gotPayload["parent_session_id"])
	}
	if gotPayload["role"] != "reviewer" {
		t.Fatalf("expected role=reviewer, got %v", gotPayload["role"])
	}
	if !strings.Contains(out.String(), `"parent_worktree_key": "wt-env-parent"`) {
		t.Fatalf("expected JSON output to include parent_worktree_key, got %s", out.String())
	}
}

func TestAgentLeaseListDelegationTree(t *testing.T) {
	leases := []store.AgentLease{
		{
			WorktreeKey: "wt-parent",
			ActorID:     "alice",
			AgentKind:   "agy",
			SessionID:   "sess-p",
			Role:        "coordinator",
			Phase:       contracts.PhaseImplement,
			State:       store.AgentLeaseStateWorking,
		},
		{
			WorktreeKey:       "wt-child",
			ParentWorktreeKey: "wt-parent",
			ParentSessionID:   "sess-p",
			ActorID:           "alice",
			AgentKind:         "agy",
			SessionID:         "sess-c",
			Role:              "spec-writer",
			Phase:             contracts.PhaseSpec,
			State:             store.AgentLeaseStateWorking,
		},
		{
			WorktreeKey:       "wt-orphan",
			ParentWorktreeKey: "wt-gone",
			ActorID:           "alice",
			AgentKind:         "agy",
			SessionID:         "sess-o",
			Role:              "worker",
			Phase:             contracts.PhaseImplement,
			State:             store.AgentLeaseStateWorking,
		},
	}

	var buf bytes.Buffer
	printAgentLeaseTree(&buf, leases)
	out := buf.String()
	if !strings.Contains(out, "  - wt-parent [alice/agy, role=coordinator") {
		t.Fatalf("expected parent root line, got:\n%s", out)
	}
	if !strings.Contains(out, "    |- wt-child [alice/agy, role=spec-writer") {
		t.Fatalf("expected indented child line, got:\n%s", out)
	}
	if !strings.Contains(out, "  - wt-orphan [alice/agy, role=worker") || !strings.Contains(out, "(parent=wt-gone, неактивен)") {
		t.Fatalf("expected orphan line with inactive parent note, got:\n%s", out)
	}
}
