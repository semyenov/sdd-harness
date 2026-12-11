package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestSourcesAPISanitizesSecretsAndURLUserinfoWithoutMutatingStore(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Admin",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("tok-admin"),
		Active:    true,
	})
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-dev"),
		Active:    true,
	})
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: mem, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. POST /api/v1/sources stores full config but returns sanitized response.
	body := `{
		"name": "corp-confluence",
		"kind": "confluence_dc",
		"config": {
			"base_url": "https://svcuser:supersecretpass@confluence.internal/wiki",
			"pat": "confluence-pat-raw-value-123456",
			"password": "raw-password-value",
			"token": "raw-token-value",
			"api_secret": "raw-secret-value",
			"space_key": "ARCH",
			"path": "/docs/architecture",
			"nested": {
				"access_token": "nested-token-999",
				"mirror_url": "https://bot:botpass@git.internal/org/repo.git"
			}
		}
	}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/sources", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/sources status=%d", resp.StatusCode)
	}
	var postSrc store.Source
	if err := json.NewDecoder(resp.Body).Decode(&postSrc); err != nil {
		t.Fatal(err)
	}
	assertSourceSanitized(t, "POST", postSrc)

	// 2. GET /api/v1/sources also returns sanitized config for any actor.
	getReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/sources", nil)
	getReq.Header.Set("Authorization", "Bearer tok-dev")
	getResp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	defer getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/sources status=%d", getResp.StatusCode)
	}
	var listOut struct {
		Sources []store.Source `json:"sources"`
	}
	if err := json.NewDecoder(getResp.Body).Decode(&listOut); err != nil {
		t.Fatal(err)
	}
	if len(listOut.Sources) != 1 {
		t.Fatalf("expected 1 source, got %d", len(listOut.Sources))
	}
	assertSourceSanitized(t, "GET", listOut.Sources[0])

	// 3. Stored config in DB must remain intact for background sync workers.
	stored, err := mem.GetSourceByName(ctx, "corp-confluence")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := stored.Config["pat"].(string); got != "confluence-pat-raw-value-123456" {
		t.Fatalf("expected stored pat to remain intact, got %q", got)
	}
}

func assertSourceSanitized(t *testing.T, label string, src store.Source) {
	t.Helper()
	raw, _ := json.Marshal(src)
	s := string(raw)
	for _, leaked := range []string{
		"confluence-pat-raw-value-123456",
		"raw-password-value",
		"raw-token-value",
		"raw-secret-value",
		"nested-token-999",
		"svcuser:supersecretpass",
		"bot:botpass",
	} {
		if strings.Contains(s, leaked) {
			t.Fatalf("%s /api/v1/sources leaked %q in response: %s", label, leaked, s)
		}
	}
	for _, key := range []string{"pat", "password", "token", "api_secret"} {
		if got, _ := src.Config[key].(string); got != "[REDACTED]" {
			t.Fatalf("%s expected config[%q] == [REDACTED], got %#v", label, key, src.Config[key])
		}
	}
	if got, _ := src.Config["base_url"].(string); got != "https://confluence.internal/wiki" {
		t.Fatalf("%s expected userinfo stripped from base_url, got %q", label, got)
	}
	if got, _ := src.Config["space_key"].(string); got != "ARCH" {
		t.Fatalf("%s expected space_key preserved, got %q", label, got)
	}
	if got, _ := src.Config["path"].(string); got != "/docs/architecture" {
		t.Fatalf("%s expected non-secret 'path' preserved, got %q", label, got)
	}
}

func TestRepoRegisterRejectsSecretsInRemotesAndArchAndInvalidSpecURIAndNoAutoApprove(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-dev"),
		Active:    true,
	})
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: mem, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	postReg := func(payload string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/repos/register", bytes.NewBufferString(payload))
		req.Header.Set("Authorization", "Bearer tok-dev")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 1. Secret in remote_urls -> 422.
	resp := postReg(`{"repo_id":"org/secret-remote","remote_urls":["https://user:ghp_123456789012345678901234567890123456@github.com/org/repo.git"]}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for secret in remote_urls, got %d", resp.StatusCode)
	}

	// 2. Secret in architecture_json -> 422.
	resp = postReg(`{"repo_id":"org/secret-arch","architecture_json":{"note":"token = ghp_123456789012345678901234567890123456"}}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for secret in architecture_json, got %d", resp.StatusCode)
	}

	// 3. Traversal spec slug -> 422 via openviking.ValidateResourceURI.
	resp = postReg(`{"repo_id":"org/bad-uri","specs":[{"slug":"../../escape","title":"Bad","markdown":"# Bad"}]}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for traversal spec slug, got %d", resp.StatusCode)
	}

	// 4. Clean spec registered by member MUST remain draft (no auto-approval).
	resp = postReg(`{"repo_id":"org/clean-repo","remote_urls":["git@github.com:org/clean-repo.git"],"specs":[{"slug":"payments","title":"Payments","markdown":"# Payments\n\nClean spec."}]}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for clean repo registration with SSH remote, got %d", resp.StatusCode)
	}
	sp, err := mem.GetSpecByRepoSlug(ctx, "org/clean-repo", "payments")
	if err != nil {
		t.Fatalf("GetSpecByRepoSlug: %v", err)
	}
	if sp.Status != contracts.SpecDraft || sp.ApprovedSHA256 != "" {
		t.Fatalf("expected synced spec to remain draft without auto-approve, got status=%q approved_sha=%q", sp.Status, sp.ApprovedSHA256)
	}
}

func TestMCPEndpointAttachesOpenVikingActorIdentity(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-mcp-1",
		Name:      "MCP Dev",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("tok-mcp"),
		Active:    true,
	})
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}

	var gotUser atomic.Value
	var gotRole atomic.Value
	ovSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser.Store(r.Header.Get("X-OpenViking-User"))
		gotRole.Store(r.Header.Get("X-OpenViking-Role"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","result":{"resources":[]}}`))
	}))
	defer ovSrv.Close()

	ovClient := openviking.NewClient(ovSrv.URL, "ov-key")
	router, _ := NewRouter(Dependencies{Repo: mem, OV: ovClient, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	httpClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			r2 := r.Clone(r.Context())
			r2.Header.Set("Authorization", "Bearer tok-mcp")
			return http.DefaultTransport.RoundTrip(r2)
		}),
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-mcp", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: httpClient,
	}, nil)
	if err != nil {
		t.Fatalf("MCP Connect: %v", err)
	}
	defer func() { _ = session.Close() }()

	_, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_search_context",
		Arguments: map[string]any{
			"query": "architecture",
			"mode":  "semantic",
		},
	})
	if err != nil {
		t.Fatalf("sdd_search_context: %v", err)
	}
	u, _ := gotUser.Load().(string)
	role, _ := gotRole.Load().(string)
	if u != "dev-mcp-1" || role != "user" {
		t.Fatalf("expected OpenViking identity (user=dev-mcp-1, role=user) on /mcp, got (user=%q, role=%q)", u, role)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestADRApproveRequiresHumanAdminRBAC(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Admin",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("tok-admin"),
		Active:    true,
	})
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "member-1",
		Name:      "Member",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-member"),
		Active:    true,
	})
	adr, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-1",
		Scope:      contracts.ADRScopeService,
		RepoName:   "org/svc",
		SourcePath: "docs/adr/0001.md",
		Title:      "ADR 1",
		Status:     contracts.ADRStatusProposed,
		BodyMD:     "Decision body",
	})
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: mem})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Human member -> 403.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/adrs/"+adr.ID+"/approve", nil)
	req.Header.Set("Authorization", "Bearer tok-member")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for member approving ADR, got %d", resp.StatusCode)
	}

	// 2. Agent with admin token -> 403.
	reqAgent, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/adrs/"+adr.ID+"/approve", nil)
	reqAgent.Header.Set("Authorization", "Bearer tok-admin")
	reqAgent.Header.Set(HeaderAgentKind, "codex")
	respAgent, err := http.DefaultClient.Do(reqAgent)
	if err != nil {
		t.Fatal(err)
	}
	_ = respAgent.Body.Close()
	if respAgent.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for agent approving ADR with admin token, got %d", respAgent.StatusCode)
	}

	// 3. Human admin -> 200.
	reqAdmin, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/adrs/"+adr.ID+"/approve", nil)
	reqAdmin.Header.Set("Authorization", "Bearer tok-admin")
	respAdmin, err := http.DefaultClient.Do(reqAdmin)
	if err != nil {
		t.Fatal(err)
	}
	_ = respAdmin.Body.Close()
	if respAdmin.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for human admin approving ADR, got %d", respAdmin.StatusCode)
	}
}

func TestRecordAdmissionOverwritesSpoofedActorID(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "member-1",
		Name:      "Member",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-member"),
		Active:    true,
	})
	router, _ := NewRouter(Dependencies{Repo: mem})
	ts := httptest.NewServer(router)
	defer ts.Close()

	payload := `{"id":"","session_id":"sess-1","actor_id":"admin-1","spec_id":"spec-1","spec_sha256":"abc","repo_name":"org/svc","branch_name":"main","commit_sha":"deadbeef123456","checks_passed":true,"checks":[],"created_at":"2026-12-11T12:00:00Z"}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admissions", bytes.NewBufferString(payload))
	req.Header.Set("Authorization", "Bearer tok-member")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/admissions status=%d", resp.StatusCode)
	}
	var saved contracts.Admission
	if err := json.NewDecoder(resp.Body).Decode(&saved); err != nil {
		t.Fatal(err)
	}
	if saved.ActorID != "member-1" {
		t.Fatalf("expected ActorID overwritten to authenticated member-1, got %q", saved.ActorID)
	}
}

func TestApproveProposalCorePropagatesScopeAndBindsAutoCreatedTask(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	admin := &store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, Active: true}
	_ = mem.UpsertActor(ctx, *admin)
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var publishedURI string
	var publishedMeta map[string]any
	stubOV := &capturePutOV{
		onPut: func(uri string, meta map[string]any) {
			mu.Lock()
			defer mu.Unlock()
			if publishedURI == "" {
				publishedURI = uri
				publishedMeta = meta
			}
		},
	}

	if _, err := mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:    "acme/billing-api",
		ProjectID: "payments",
	}); err != nil {
		t.Fatal(err)
	}
	pr, err := mem.CreateProposalForRepo(ctx, "acme/billing-api", "", "admin-1", contracts.ProposalDecision, "Idempotency Policy", "Use UUIDv7 keys.")
	if err != nil {
		t.Fatal(err)
	}

	approved, status, msg := approveProposalCore(ctx, Dependencies{
		Repo:    mem,
		OV:      stubOV,
		Scanner: scanner,
	}, admin, pr.ID, pr.BlobSHA256)
	if status != http.StatusOK {
		t.Fatalf("approveProposalCore status=%d msg=%q", status, msg)
	}

	mu.Lock()
	gotURI := publishedURI
	gotMeta := publishedMeta
	mu.Unlock()

	if !strings.HasPrefix(gotURI, "viking://resources/projects/payments/repos/acme/billing-api/decisions/") {
		t.Fatalf("expected project+repo-scoped vikingURI, got %q", gotURI)
	}
	if got, _ := gotMeta["project_id"].(string); got != "payments" {
		t.Fatalf("expected provenance project_id=payments, got %#v", gotMeta)
	}
	if got, _ := gotMeta["repo_name"].(string); got != "acme/billing-api" {
		t.Fatalf("expected provenance repo_name=acme/billing-api, got %#v", gotMeta)
	}
	if got, _ := gotMeta["repo_id"].(string); got != "acme/billing-api" {
		t.Fatalf("expected provenance repo_id=acme/billing-api, got %#v", gotMeta)
	}
	if approved.TaskUUID == "" {
		t.Fatalf("expected auto-created TaskUUID for decision proposal")
	}
	links, err := mem.ListTaskRepositories(ctx, approved.TaskUUID)
	if err != nil {
		t.Fatalf("ListTaskRepositories: %v", err)
	}
	if len(links) != 1 || links[0].RepoID != "acme/billing-api" || links[0].Role != "primary" {
		t.Fatalf("expected auto-created task bound to acme/billing-api, got %+v", links)
	}

	events, err := mem.ListEventsSince(ctx, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	foundApprovedEvent := false
	for _, ev := range events {
		if ev.Kind == contracts.EventProposalApproved && ev.EntityID == approved.ID {
			foundApprovedEvent = true
			if got, _ := ev.Payload["repo_name"].(string); got != "acme/billing-api" {
				t.Fatalf("expected EventProposalApproved payload repo_name=acme/billing-api, got %+v", ev.Payload)
			}
			if got, _ := ev.Payload["repo_id"].(string); got != "acme/billing-api" {
				t.Fatalf("expected EventProposalApproved payload repo_id=acme/billing-api, got %+v", ev.Payload)
			}
		}
	}
	if !foundApprovedEvent {
		t.Fatalf("EventProposalApproved not found")
	}
}

type capturePutOV struct {
	onPut func(uri string, meta map[string]any)
}

func (c *capturePutOV) PutResource(_ context.Context, uri, _, _ string, meta map[string]any) error {
	if c.onPut != nil {
		c.onPut(uri, meta)
	}
	return nil
}
func (c *capturePutOV) PutSkill(context.Context, string, string) error { return nil }
func (c *capturePutOV) Health(context.Context) error                   { return nil }

func TestActionPageStripedLockAndUINotificationReadStoreEviction(t *testing.T) {
	// 1. Striped lock serializes concurrent calls on the same pageID and stays bounded across many IDs.
	for i := range 1000 {
		unlock := lockActionPageRespond(fmt.Sprintf("page-%d", i))
		unlock()
	}
	var active atomic.Int32
	var maxActive atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			unlock := lockActionPageRespond("same-page-id")
			defer unlock()
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(1 * time.Millisecond)
			active.Add(-1)
		})
	}
	wg.Wait()
	if maxActive.Load() != 1 {
		t.Fatalf("expected strict mutual exclusion on same pageID, max concurrent=%d", maxActive.Load())
	}

	// 2. uiNotificationReadStore enforces per-actor cap, actor cap, and TTL eviction.
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	st := newUINotificationReadStoreWithLimits(10*time.Minute, 2, 3, func() time.Time { return now })

	st.MarkRead("actor-1", "i1")
	now = now.Add(time.Second)
	st.MarkRead("actor-1", "i2")
	now = now.Add(time.Second)
	st.MarkRead("actor-1", "i3")
	now = now.Add(time.Second)
	st.MarkRead("actor-1", "i4") // exceeds per-actor cap 3 -> evicts oldest i1

	if st.IsRead("actor-1", "i1") {
		t.Fatalf("expected oldest item i1 evicted when exceeding per-actor cap")
	}
	if !st.IsRead("actor-1", "i2") || !st.IsRead("actor-1", "i3") || !st.IsRead("actor-1", "i4") {
		t.Fatalf("expected newest 3 items retained for actor-1")
	}

	now = now.Add(time.Second)
	st.MarkRead("actor-2", "a2-1")
	now = now.Add(time.Second)
	st.MarkRead("actor-3", "a3-1") // exceeds actor cap 2 -> evicts least-recently-used actor-1

	if st.IsRead("actor-1", "i4") {
		t.Fatalf("expected oldest actor-1 evicted when exceeding actor cap")
	}
	if !st.IsRead("actor-2", "a2-1") || !st.IsRead("actor-3", "a3-1") {
		t.Fatalf("expected newest 2 actors retained")
	}

	// Advance past TTL -> items expire.
	now = now.Add(11 * time.Minute)
	if st.IsRead("actor-2", "a2-1") || st.IsRead("actor-3", "a3-1") {
		t.Fatalf("expected items older than TTL to report unread")
	}
}
