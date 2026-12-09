package hubclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewValidation(t *testing.T) {
	for _, bad := range []string{"", "   ", "ftp://example.com", "not-a-url", "http://"} {
		if _, err := New(bad, "tok", nil); err == nil {
			t.Errorf("New(%q) expected error, got nil", bad)
		}
	}
}

func TestHubClientGetMeAndAgentLeaseHeaders(t *testing.T) {
	var gotAuth string
	var gotExec, gotAgent, gotSess string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/me":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":   "dev-1",
				"name": "Dev One",
				"role": "developer",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/leases/heartbeat":
			gotExec = r.Header.Get("X-Executor-Kind")
			gotAgent = r.Header.Get("X-Agent-Kind")
			gotSess = r.Header.Get("X-Agent-Session")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"lease": map[string]any{
					"worktree_key": "repo/feat-x",
					"actor_id":     "dev-1",
					"session_id":   "sess-1",
					"phase":        "implement",
					"state":        "working",
					"heartbeat_at": time.Now().UTC(),
					"expires_at":   time.Now().UTC().Add(time.Minute),
					"updated_at":   time.Now().UTC(),
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/leases":
			if r.URL.Query().Get("active_only") != "true" {
				http.Error(w, "missing active_only=true", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"leases": []map[string]any{
					{
						"worktree_key": "repo/feat-x",
						"actor_id":     "dev-1",
						"session_id":   "sess-1",
						"phase":        "implement",
						"state":        "working",
						"heartbeat_at": time.Now().UTC(),
						"expires_at":   time.Now().UTC().Add(time.Minute),
						"updated_at":   time.Now().UTC(),
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := New(srv.URL, "secret-token-xyz", nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	meResp, err := c.GetMeWithResponse(context.Background())
	if err != nil {
		t.Fatalf("GetMeWithResponse: %v", err)
	}
	if meResp.StatusCode() != http.StatusOK || meResp.JSON200 == nil || meResp.JSON200.Id != "dev-1" {
		t.Fatalf("unexpected GetMe response: status=%d json200=%+v", meResp.StatusCode(), meResp.JSON200)
	}
	if gotAuth != "Bearer secret-token-xyz" {
		t.Fatalf("Authorization = %q, want Bearer secret-token-xyz", gotAuth)
	}

	state := LeaseHeartbeatInputBodyState("working")
	hbResp, err := c.HeartbeatAgentLeaseWithResponse(
		context.Background(),
		LeaseHeartbeatInputBody{
			WorktreeKey: "repo/feat-x",
			SessionId:   Ptr("sess-1"),
			AgentKind:   Ptr("agy"),
			Phase:       Ptr("implement"),
			State:       &state,
		},
		WithAgentHeaders("agent", "agy", "sess-1"),
	)
	if err != nil {
		t.Fatalf("HeartbeatAgentLeaseWithResponse: %v", err)
	}
	if hbResp.StatusCode() != http.StatusOK || hbResp.JSON200 == nil || hbResp.JSON200.Lease.WorktreeKey != "repo/feat-x" {
		t.Fatalf("unexpected Heartbeat response: status=%d json200=%+v", hbResp.StatusCode(), hbResp.JSON200)
	}
	if gotExec != "agent" || gotAgent != "agy" || gotSess != "sess-1" {
		t.Fatalf("agent headers = (%q,%q,%q), want (agent,agy,sess-1)", gotExec, gotAgent, gotSess)
	}

	listResp, err := c.ListAgentLeasesWithResponse(context.Background(), &ListAgentLeasesParams{
		ActiveOnly: Ptr("true"),
	})
	if err != nil {
		t.Fatalf("ListAgentLeasesWithResponse: %v", err)
	}
	if listResp.StatusCode() != http.StatusOK || listResp.JSON200 == nil || listResp.JSON200.Leases == nil || len(*listResp.JSON200.Leases) != 1 {
		t.Fatalf("unexpected ListAgentLeases response: status=%d json200=%+v", listResp.StatusCode(), listResp.JSON200)
	}
}

func TestHubClientNoRedirectAndTimeoutZeroSecret(t *testing.T) {
	const secretTok = "super-secret-bearer-token-999"

	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/other", http.StatusFound)
	}))
	defer redirectSrv.Close()

	c, err := New(redirectSrv.URL, secretTok, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	resp, err := c.GetMeWithResponse(context.Background())
	if err != nil {
		t.Fatalf("GetMeWithResponse on redirect: %v", err)
	}
	if resp.StatusCode() != http.StatusFound {
		t.Fatalf("expected 302 (no-redirect), got %d", resp.StatusCode())
	}

	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()

	fastClient, err := New(slowSrv.URL, secretTok, &http.Client{Timeout: 25 * time.Millisecond})
	if err != nil {
		t.Fatalf("New slow: %v", err)
	}
	_, err = fastClient.GetMeWithResponse(context.Background())
	if err == nil {
		t.Fatalf("expected timeout error, got nil")
	}
	if strings.Contains(err.Error(), secretTok) {
		t.Fatalf("error leaked bearer token: %v", err)
	}
}

func TestHubClientPostAuditV1BatchRaw(t *testing.T) {
	var gotBody []byte
	var gotAuth string
	var gotCT string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/audit/batch" {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"version":"audit.v1","events":[]}`))
	}))
	defer srv.Close()

	c, err := New(srv.URL, "audit-tok", nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	reqPayload := []byte(`{"version":"audit.v1","producer_id":"p1","batch_id":"b1","events":[]}`)
	status, respBytes, err := c.PostAuditV1BatchRaw(context.Background(), reqPayload)
	if err != nil {
		t.Fatalf("PostAuditV1BatchRaw: %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if gotAuth != "Bearer audit-tok" || gotCT != "application/json" {
		t.Fatalf("headers = (%q, %q)", gotAuth, gotCT)
	}
	if string(gotBody) != string(reqPayload) {
		t.Fatalf("sent body mismatch: %s", string(gotBody))
	}
	if string(respBytes) != `{"version":"audit.v1","events":[]}` {
		t.Fatalf("resp body mismatch: %s", string(respBytes))
	}
}
