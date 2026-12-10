package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func newDelegationTestRouter(t *testing.T) (http.Handler, *store.MemoryStore, string) {
	t.Helper()
	ctx := context.Background()
	repo := store.NewMemoryStore()
	token := "dev1-tok"
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken(token),
		Active:    true,
	})
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	return router, repo, token
}

func TestAgentLeaseDelegationAPI(t *testing.T) {
	srv, _, token := newDelegationTestRouter(t)

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	// Register parent lease.
	rec := doJSON(http.MethodPost, "/api/v1/leases/heartbeat", map[string]any{
		"worktree_key": "wt-parent",
		"session_id":   "sess-parent",
		"agent_kind":   "agy",
		"role":         "coordinator",
		"phase":        "implement",
		"state":        "working",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("parent heartbeat status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Register child lease with parent reference and role.
	rec = doJSON(http.MethodPost, "/api/v1/leases/heartbeat", map[string]any{
		"worktree_key":        "wt-child",
		"parent_worktree_key": "wt-parent",
		"parent_session_id":   "sess-parent",
		"session_id":          "sess-child",
		"agent_kind":          "agy",
		"role":                "spec-writer",
		"phase":               "spec",
		"state":               "working",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("child heartbeat status=%d body=%s", rec.Code, rec.Body.String())
	}
	var childResp struct {
		Lease store.AgentLease `json:"lease"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &childResp); err != nil {
		t.Fatalf("unmarshal child response: %v", err)
	}
	if childResp.Lease.ParentWorktreeKey != "wt-parent" || childResp.Lease.ParentSessionID != "sess-parent" || childResp.Lease.Role != "spec-writer" {
		t.Fatalf("unexpected child lease: %+v", childResp.Lease)
	}

	// Reject cyclic parent_worktree_key with 422.
	rec = doJSON(http.MethodPost, "/api/v1/leases/heartbeat", map[string]any{
		"worktree_key":        "wt-parent",
		"parent_worktree_key": "wt-child",
		"session_id":          "sess-parent",
		"agent_kind":          "agy",
		"phase":               "implement",
		"state":               "working",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for cycle, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Filter GET /api/v1/leases?parent_worktree_key=wt-parent.
	rec = doJSON(http.MethodGet, "/api/v1/leases?parent_worktree_key=wt-parent", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list by parent status=%d body=%s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Leases []store.AgentLease `json:"leases"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list response: %v", err)
	}
	if len(listResp.Leases) != 1 || listResp.Leases[0].WorktreeKey != "wt-child" {
		t.Fatalf("expected only wt-child, got %+v", listResp.Leases)
	}
}

func TestAgentsPageDelegationTree(t *testing.T) {
	srv, repo, token := newDelegationTestRouter(t)
	ctx := context.Background()

	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "wt-root",
		ActorID:     "dev-1",
		AgentKind:   "agy",
		SessionID:   "sess-root",
		Role:        "coordinator",
		Phase:       contracts.PhaseImplement,
		State:       store.AgentLeaseStateWorking,
	}, 120*time.Second, false, false); err != nil {
		t.Fatalf("seed root: %v", err)
	}
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:       "wt-sub-wait",
		ParentWorktreeKey: "wt-root",
		ParentSessionID:   "sess-root",
		Role:              "reviewer",
		ActorID:           "dev-1",
		AgentKind:         "agy",
		SessionID:         "sess-sub-wait",
		Phase:             contracts.PhaseReview,
		State:             store.AgentLeaseStateWaitingHuman,
	}, 120*time.Second, false, false); err != nil {
		t.Fatalf("seed waiting subagent: %v", err)
	}

	getAgents := func(path string) string {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, rec.Code)
		}
		return rec.Body.String()
	}

	// Full tree: child is nested inside parent's subleases container.
	html := getAgents("/agents")
	if !strings.Contains(html, `data-subleases-for="wt-root"`) {
		t.Fatalf("expected nested subleases block for wt-root")
	}
	if !strings.Contains(html, `data-sublease-key="wt-sub-wait"`) || !strings.Contains(html, `data-agent-role="reviewer"`) {
		t.Fatalf("expected nested subagent wt-sub-wait with reviewer role")
	}

	// Filter ?filter=waiting preserves parent context for matching waiting subagent.
	waitingHTML := getAgents("/agents?filter=waiting")
	if !strings.Contains(waitingHTML, `data-subleases-for="wt-root"`) || !strings.Contains(waitingHTML, `data-sublease-key="wt-sub-wait"`) {
		t.Fatalf("expected waiting filter to preserve parent wt-root with waiting subagent wt-sub-wait")
	}

	// Release parent -> child becomes top-level orphaned subagent with indicator.
	if _, err := repo.ReleaseAgentLease(ctx, "wt-root", "dev-1", false); err != nil {
		t.Fatalf("release root: %v", err)
	}
	orphanHTML := getAgents("/agents")
	if !strings.Contains(orphanHTML, `data-orphan-subagent="true"`) {
		t.Fatalf("expected orphan subagent badge after parent release")
	}
	if strings.Contains(orphanHTML, `data-subleases-for="wt-root"`) {
		t.Fatalf("did not expect released parent wt-root subleases block")
	}
}
