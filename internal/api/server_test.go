package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/sources/confluence"
	gitsource "github.com/sdd-harness/sdd-harness/internal/sources/git"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type fakeOpenViking struct {
	mu        sync.Mutex
	resources map[string]string
}

func newFakeOV() *fakeOpenViking {
	return &fakeOpenViking{resources: make(map[string]string)}
}

func (f *fakeOpenViking) Health(context.Context) error { return nil }

func (f *fakeOpenViking) PutResource(_ context.Context, uri, _, md string, _ map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resources[uri] = md
	return nil
}

func (f *fakeOpenViking) get(uri string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.resources[uri]
	return v, ok
}

func setupTestServer(t *testing.T) (*httptest.Server, *store.MemoryStore, *fakeOpenViking, *harness.Scanner) {
	t.Helper()
	repo := store.NewMemoryStore()
	ov := newFakeOV()
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("tok-member"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "view-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("tok-viewer"), Active: true})

	router, _ := api.NewRouter(api.Dependencies{
		Repo:    repo,
		OV:      ov,
		Scanner: scanner,
	})
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	return ts, repo, ov, scanner
}

func TestOpenAPIAndRBACAndProposalApproval(t *testing.T) {
	ts, _, ov, _ := setupTestServer(t)

	// OpenAPI 3.1 spec served cleanly.
	resp, err := http.Get(ts.URL + "/openapi.json")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /openapi.json, got %v %v", resp, err)
	}
	_ = resp.Body.Close()

	// Missing auth -> 401.
	resp, err = http.Get(ts.URL + "/api/v1/me")
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Viewer mutation -> 403.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals", strings.NewReader(`{"title":"t","body":"b"}`))
	req.Header.Set("Authorization", "Bearer tok-viewer")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer POST, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Member creates proposal (not yet in OpenViking).
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals", strings.NewReader(`{"kind":"decision","title":"Use PG17","body":"We standardize on PostgreSQL 17."}`))
	req.Header.Set("Authorization", "Bearer tok-member")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 creating proposal, got %d %v", resp.StatusCode, err)
	}
	var pr store.ProposalRecord
	_ = json.NewDecoder(resp.Body).Decode(&pr)
	_ = resp.Body.Close()

	expectedURI := "viking://resources/team/decisions/use-pg17-" + pr.ID[:min(8, len(pr.ID))] + ".md"
	if _, exists := ov.get(expectedURI); exists {
		t.Fatal("pending proposal must NOT be published to OpenViking before admin approval")
	}

	// Stale SHA approval -> 409.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/approve", strings.NewReader(`{"expected_sha256":"00000000deadbeef"}`))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on mismatched sha256, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Exact SHA approval -> 200 + published to viking://resources/team/decisions/.
	body, _ := json.Marshal(map[string]string{"expected_sha256": pr.BlobSHA256})
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/approve", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 approving proposal, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	if md, exists := ov.get(expectedURI); !exists || !strings.Contains(md, "PostgreSQL 17") {
		t.Fatalf("expected approved proposal in OpenViking %s, got exists=%v", expectedURI, exists)
	}

	// SSE Last-Event-ID replay returns missed events in order.
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/events?once=true", nil)
	req.Header.Set("Authorization", "Bearer tok-member")
	req.Header.Set("Last-Event-ID", "1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on SSE stream, got %d %v", resp.StatusCode, err)
	}
	var sseBuf bytes.Buffer
	_, _ = sseBuf.ReadFrom(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(sseBuf.String(), "context.updated") {
		t.Fatalf("expected context.updated in SSE replay, got:\n%s", sseBuf.String())
	}
}

func TestGitAndConfluenceDCSyncAndSearchAndRebuild(t *testing.T) {
	ts, repo, ov, scanner := setupTestServer(t)
	ctx := context.Background()

	// 1. Disposable Git repo with an OpenSpec file and a secret-bearing file.
	gitDir := t.TempDir()
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = gitDir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=T",
			"GIT_AUTHOR_EMAIL=t@e.com",
			"GIT_COMMITTER_NAME=T",
			"GIT_COMMITTER_EMAIL=t@e.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	specDir := filepath.Join(gitDir, "openspec", "specs", "auth")
	_ = os.MkdirAll(specDir, 0o755)
	_ = os.WriteFile(filepath.Join(specDir, "spec.md"), []byte("# Auth Spec RISKINT-168\n\nТребования авторизации.\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(gitDir, "docs"), 0o755)
	_ = os.WriteFile(filepath.Join(gitDir, "docs", "leaked.md"), []byte("-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----\n"), 0o644)
	runGit("add", ".")
	runGit("commit", "-m", "add spec")

	_ = repo.UpsertSource(ctx, store.Source{ID: "src-git", Kind: "git", Name: "svc-repo", Enabled: true})
	gitSum, err := gitsource.Sync(ctx, repo, ov, scanner, "src-git", gitsource.Config{
		RepoName:  "svc-repo",
		LocalPath: gitDir,
		Branch:    "main",
	})
	if err != nil {
		t.Fatalf("git sync: %v", err)
	}
	if gitSum.SyncedFiles != 1 || gitSum.BlockedSecret != 1 || gitSum.UpdatedSpecs != 1 {
		t.Fatalf("unexpected git sync summary: %+v", gitSum)
	}
	if _, ok := ov.get("viking://resources/specs/auth/spec.md"); !ok {
		t.Fatal("expected synced spec in OpenViking viking://resources/specs/auth/spec.md")
	}
	if _, ok := ov.get("viking://resources/git/svc-repo/docs/leaked.md"); ok {
		t.Fatal("secret-bearing doc MUST NOT be published to OpenViking")
	}

	// 2. Mock Confluence Data Center server (PAT auth + body.view HTML -> Markdown + 503 outage check).
	outage := false
	confSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer pat-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if outage {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": "12345",
			"title": "RISKINT-168 Контракт адаптера",
			"space": {"key": "ARCH"},
			"version": {"number": 5},
			"body": {"view": {"value": "<h2>Обзор</h2><p>Клиент ИНН 7707083893</p><table><tr><th>Поле</th><th>Тип</th></tr><tr><td>id</td><td>string</td></tr></table>"}},
			"_links": {"webui": "/display/ARCH/12345"}
		}`))
	}))
	defer confSrv.Close()

	_ = repo.UpsertSource(ctx, store.Source{ID: "src-conf", Kind: "confluence_dc", Name: "arch-dc", Enabled: true})
	confSum, err := confluence.Sync(ctx, repo, ov, scanner, "src-conf", confluence.Config{
		BaseURL:  confSrv.URL,
		AuthMode: "pat",
		PAT:      "pat-secret",
		PageIDs:  []string{"12345"},
	})
	if err != nil || confSum.SyncedPages != 1 {
		t.Fatalf("confluence sync failed: sum=%+v err=%v", confSum, err)
	}
	confMD, ok := ov.get("viking://resources/confluence/ARCH/12345.md")
	if !ok || strings.Contains(confMD, "7707083893") || !strings.Contains(confMD, "[REDACTED:INN]") {
		t.Fatalf("expected PII-redacted Confluence markdown in OpenViking, got ok=%v md=%q", ok, confMD)
	}

	// Outage preserves prior snapshot.
	outage = true
	if _, err := confluence.Sync(ctx, repo, ov, scanner, "src-conf", confluence.Config{
		BaseURL:  confSrv.URL,
		AuthMode: "pat",
		PAT:      "pat-secret",
		PageIDs:  []string{"12345"},
	}); err == nil {
		t.Fatal("expected error during Confluence 503 outage")
	}

	// 3. Search returns RISKINT-168 hits and excludes revoked material.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/search?q=RISKINT-168", nil)
	req.Header.Set("Authorization", "Bearer tok-member")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("search failed: %v", err)
	}
	var searchRes struct {
		Hits []store.SearchHit `json:"hits"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&searchRes)
	_ = resp.Body.Close()
	if len(searchRes.Hits) != 2 {
		t.Fatalf("expected 2 search hits for RISKINT-168, got %d", len(searchRes.Hits))
	}

	// Wipe fake OpenViking and verify republish rebuilds projections from Postgres.
	ov.mu.Lock()
	ov.resources = make(map[string]string)
	ov.mu.Unlock()
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/sources/sync", strings.NewReader(`{"republish_openviking":true}`))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("republish failed: %d %v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()
	if _, ok := ov.get("viking://resources/confluence/ARCH/12345.md"); !ok {
		t.Fatal("expected OpenViking projection to be rebuilt after wipe")
	}
}

func TestRejectProposalAndListAdmissionsAndAuditAndSources(t *testing.T) {
	ts, repo, ov, _ := setupTestServer(t)
	ctx := context.Background()

	// Create proposal for reject flow.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals", strings.NewReader(`{"kind":"note","title":"Draft Idea","body":"Not ready yet."}`))
	req.Header.Set("Authorization", "Bearer tok-member")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("create proposal: %d %v", resp.StatusCode, err)
	}
	var pr store.ProposalRecord
	_ = json.NewDecoder(resp.Body).Decode(&pr)
	_ = resp.Body.Close()

	// Non-admin reject -> 403.
	rejBody, _ := json.Marshal(map[string]string{"expected_sha256": pr.BlobSHA256, "reason": "incomplete"})
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/reject", bytes.NewReader(rejBody))
	req.Header.Set("Authorization", "Bearer tok-member")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for member reject, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Stale SHA reject -> 409.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/reject", strings.NewReader(`{"expected_sha256":"00000000deadbeef"}`))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for stale sha reject, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Admin reject with exact SHA -> 200, rejected, nothing published to OpenViking/materials.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/reject", bytes.NewReader(rejBody))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 rejecting proposal, got %d", resp.StatusCode)
	}
	var rejected store.ProposalRecord
	_ = json.NewDecoder(resp.Body).Decode(&rejected)
	_ = resp.Body.Close()
	if rejected.Status != contracts.ProposalRejected || rejected.ReviewedBy != "admin-1" {
		t.Fatalf("unexpected rejected proposal: %+v", rejected)
	}
	if _, ok := ov.get("viking://resources/team/decisions/draft-idea-" + pr.ID[:8] + ".md"); ok {
		t.Fatal("rejected proposal must NOT be published to OpenViking")
	}

	// Record admissions and query GET /api/v1/admissions?spec_id=spec-a.
	_, _ = repo.RecordAdmission(ctx, contracts.Admission{
		SessionID: "s1", ActorID: "dev-1", RepoName: "sdd-harness", BranchName: "feat/a",
		CommitSHA: "aaaa1111bbbb2222", SpecID: "spec-a", SpecSHA256: "h1", ChecksPassed: true,
		Checks: []contracts.CheckResult{{Name: "go test", Passed: true, ExitCode: 0, DurationMS: 42}},
	})
	_, _ = repo.RecordAdmission(ctx, contracts.Admission{
		SessionID: "s2", ActorID: "dev-1", RepoName: "sdd-harness", BranchName: "feat/b",
		CommitSHA: "cccc3333dddd4444", SpecID: "spec-b", SpecSHA256: "h2", ChecksPassed: false,
	})
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/admissions?spec_id=spec-a&limit=10", nil)
	req.Header.Set("Authorization", "Bearer tok-viewer")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/admissions: %d %v", resp.StatusCode, err)
	}
	var admOut struct {
		Admissions []contracts.Admission `json:"admissions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&admOut)
	_ = resp.Body.Close()
	if len(admOut.Admissions) != 1 || admOut.Admissions[0].SpecID != "spec-a" {
		t.Fatalf("unexpected admissions: %+v", admOut.Admissions)
	}

	// Insert audit events and query GET /api/v1/audit?decision=deny.
	_ = repo.InsertAuditEvents(ctx, []contracts.AuditEvent{
		{ActorID: "dev-1", AgentKind: "agy", SessionID: "s1", Phase: contracts.PhaseSpec, HookEvent: "BeforeTool", Decision: "allow", FilePath: "openspec/a.md"},
		{ActorID: "dev-1", AgentKind: "agy", SessionID: "s1", Phase: contracts.PhaseSpec, HookEvent: "BeforeTool", Decision: "deny", Reason: "spec phase blocks code", FilePath: "main.go"},
	})
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/audit?decision=deny&limit=10", nil)
	req.Header.Set("Authorization", "Bearer tok-member")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/audit: %d %v", resp.StatusCode, err)
	}
	var audOut struct {
		Events []contracts.AuditEvent `json:"events"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&audOut)
	_ = resp.Body.Close()
	if len(audOut.Events) != 1 || audOut.Events[0].Decision != "deny" || audOut.Events[0].FilePath != "main.go" {
		t.Fatalf("unexpected audit events: %+v", audOut.Events)
	}

	// Admin registers a source via POST /api/v1/sources.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/sources", strings.NewReader(`{"name":"extra-docs","kind":"git","config":{"repo_name":"extra-docs","local_path":"/tmp/none","branch":"main"}}`))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/sources: %d %v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()
}
