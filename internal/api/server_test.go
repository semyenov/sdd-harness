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
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/security"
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

func setupTestServer(t *testing.T) (*httptest.Server, *store.MemoryStore, *fakeOpenViking, *security.Scanner) {
	t.Helper()
	repo := store.NewMemoryStore()
	ov := newFakeOV()
	scanner, err := security.NewScanner()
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

	// Спецификация OpenAPI 3.1 отдается корректно.
	resp, err := http.Get(ts.URL + "/openapi.json")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /openapi.json, got %v %v", resp, err)
	}
	_ = resp.Body.Close()

	// Отсутствие аутентификации -> 401.
	resp, err = http.Get(ts.URL + "/api/v1/me")
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Мутация от viewer -> 403.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals", strings.NewReader(`{"title":"t","body":"b"}`))
	req.Header.Set("Authorization", "Bearer tok-viewer")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer POST, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Участник создает предложение (еще не опубликовано в OpenViking).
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

	// Утверждение с устаревшим SHA -> 409.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/approve", strings.NewReader(`{"expected_sha256":"00000000deadbeef"}`))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on mismatched sha256, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Утверждение с точным SHA -> 200 + публикация в viking://resources/team/decisions/.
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

	// Воспроизведение SSE по Last-Event-ID возвращает пропущенные события по порядку в рамках recovery.v1.
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/events?once=true", nil)
	req.Header.Set("Authorization", "Bearer tok-member")
	req.Header.Set("Recovery-Version", api.RecoveryV1Version)
	req.Header.Set("Stream-Epoch", "e1")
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

	// 1. Временный Git-репозиторий с файлом OpenSpec и файлом, содержащим секрет.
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

	// 2. Мок-сервер Confluence Data Center (PAT-аутентификация + body.view HTML -> Markdown + проверка сбоя 503).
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

	// При сбое сохраняется предыдущий снимок.
	outage = true
	if _, err := confluence.Sync(ctx, repo, ov, scanner, "src-conf", confluence.Config{
		BaseURL:  confSrv.URL,
		AuthMode: "pat",
		PAT:      "pat-secret",
		PageIDs:  []string{"12345"},
	}); err == nil {
		t.Fatal("expected error during Confluence 503 outage")
	}

	// 3. Поиск возвращает совпадения по RISKINT-168 и исключает отозванные материалы.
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

	// Очищаем мок OpenViking и проверяем, что повторная публикация пересобирает проекции из Postgres.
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

func TestProposalRejectAdmissionsAuditAndSourcesEndpoints(t *testing.T) {
	ts, repo, ov, _ := setupTestServer(t)

	// Участник создает предложение в статусе pending.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals", strings.NewReader(`{"kind":"note","title":"Reject me","body":"Draft note for review."}`))
	req.Header.Set("Authorization", "Bearer tok-member")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 creating proposal, got %v %v", resp, err)
	}
	var pr store.ProposalRecord
	_ = json.NewDecoder(resp.Body).Decode(&pr)
	_ = resp.Body.Close()

	// Отклонение не-админом (member) -> 403.
	body, _ := json.Marshal(map[string]string{"expected_sha256": pr.BlobSHA256, "reason": "nope"})
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/reject", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok-member")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for member reject, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Отклонение от viewer -> 403.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/reject", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok-viewer")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer reject, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Отклонение админом с устаревшим SHA -> 409.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/reject", strings.NewReader(`{"expected_sha256":"00000000deadbeef"}`))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for stale sha reject, got %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Отклонение админом с точным SHA -> 200, без публикации в OpenViking, генерируется событие proposal.rejected.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/reject", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 rejecting proposal, got %d", resp.StatusCode)
	}
	var rej store.ProposalRecord
	_ = json.NewDecoder(resp.Body).Decode(&rej)
	_ = resp.Body.Close()
	if rej.Status != contracts.ProposalRejected || rej.ReviewedBy != "admin-1" {
		t.Fatalf("unexpected rejected proposal: %+v", rej)
	}
	if _, exists := ov.get("viking://resources/team/decisions/reject-me-" + pr.ID[:8] + ".md"); exists {
		t.Fatal("rejected proposal must NOT be published to OpenViking")
	}

	events, err := repo.ListEventsSince(context.Background(), 0, 50)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	foundRejectEvent := false
	for _, ev := range events {
		if ev.Kind == contracts.EventProposalRejected && ev.EntityID == pr.ID {
			foundRejectEvent = true
		}
	}
	if !foundRejectEvent {
		t.Fatalf("expected proposal.rejected event, got %+v", events)
	}

	// Записываем admissions для spec-a и spec-b, затем запрашиваем GET /api/v1/admissions.
	for _, adm := range []contracts.Admission{
		{
			SessionID: "s1", ActorID: "dev-1", RepoName: "sdd", BranchName: "feat-a",
			CommitSHA: "111111111111", SpecID: "spec-a", SpecSHA256: "aaa", ChecksPassed: true,
			Checks: []contracts.CheckResult{{Name: "go-test", Passed: true, ExitCode: 0, DurationMS: 120}},
		},
		{
			SessionID: "s2", ActorID: "dev-1", RepoName: "sdd", BranchName: "feat-b",
			CommitSHA: "222222222222", SpecID: "spec-b", SpecSHA256: "bbb", ChecksPassed: false,
			Checks: []contracts.CheckResult{{Name: "go-test", Passed: false, ExitCode: 1, DurationMS: 90}},
		},
	} {
		rawAdm, _ := json.Marshal(adm)
		req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admissions", bytes.NewReader(rawAdm))
		req.Header.Set("Authorization", "Bearer tok-member")
		req.Header.Set("Content-Type", "application/json")
		resp, err = http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("record admission failed: %v %v", resp, err)
		}
		_ = resp.Body.Close()
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/admissions?spec_id=spec-a&limit=10", nil)
	req.Header.Set("Authorization", "Bearer tok-viewer")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("list admissions failed: %v %v", resp, err)
	}
	var admRes struct {
		Admissions []contracts.Admission `json:"admissions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&admRes)
	_ = resp.Body.Close()
	if len(admRes.Admissions) != 1 || admRes.Admissions[0].SpecID != "spec-a" || len(admRes.Admissions[0].Checks) != 1 {
		t.Fatalf("unexpected admissions response: %+v", admRes.Admissions)
	}

	// Загружаем очищенный пакет аудита через audit.v1 и запрашиваем GET /api/v1/audit с фильтром decision.
	producerID := "11111111-1111-4111-8111-111111111111"
	if err := repo.ProvisionAuditProducer(context.Background(), producerID, "dev-1", true); err != nil {
		t.Fatalf("provision producer: %v", err)
	}
	ev1 := contracts.AuditEvent{OccurredAt: time.Date(2025, 1, 1, 0, 0, 1, 0, time.UTC), ActorID: "dev-1", AgentKind: "agy", SessionID: "sess-a", Phase: contracts.PhaseImplement, HookEvent: "pre_tool", ToolName: "read_file", Decision: "allow", FilePath: "README.md", DurationMS: 2}
	ev2 := contracts.AuditEvent{OccurredAt: time.Date(2025, 1, 1, 0, 0, 2, 0, time.UTC), ActorID: "dev-1", AgentKind: "agy", SessionID: "sess-a", Phase: contracts.PhaseImplement, HookEvent: "pre_tool", ToolName: "write_file", Decision: "deny", Reason: "frozen spec", FilePath: "openspec/specs/auth/spec.md", FileSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", DurationMS: 3}
	m1, _ := contracts.CanonicalAuditPayloadMap(ev1)
	_, h1, _ := contracts.CanonicalAuditPayloadBytes(ev1)
	m2, _ := contracts.CanonicalAuditPayloadMap(ev2)
	_, h2, _ := contracts.CanonicalAuditPayloadBytes(ev2)
	auditBatchRaw, _ := json.Marshal(map[string]any{
		"version":     contracts.AuditV1Version,
		"producer_id": producerID,
		"batch_id":    "22222222-2222-4222-8222-222222222222",
		"events": []contracts.AuditV1WireEvent{
			{EventID: "33333333-3333-4333-8333-333333333333", PayloadHash: h1, Payload: m1},
			{EventID: "44444444-4444-4444-8444-444444444444", PayloadHash: h2, Payload: m2},
		},
	})
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/audit/batch", bytes.NewReader(auditBatchRaw))
	req.Header.Set("Authorization", "Bearer tok-member")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("audit batch upload failed: %v %v", resp, err)
	}
	_ = resp.Body.Close()

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/audit?decision=deny&limit=50", nil)
	req.Header.Set("Authorization", "Bearer tok-viewer")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("list audit failed: %v %v", resp, err)
	}
	var auditRes struct {
		Events []contracts.AuditEvent `json:"events"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&auditRes)
	_ = resp.Body.Close()
	if len(auditRes.Events) != 1 || auditRes.Events[0].Decision != "deny" || auditRes.Events[0].FileSHA256 != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("unexpected audit response: %+v", auditRes.Events)
	}

	// Админ регистрирует источник через POST /api/v1/sources.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/sources", strings.NewReader(`{"name":"extra-docs","kind":"git","config":{"repo_name":"extra-docs","local_path":"/tmp/none","branch":"main"}}`))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/sources: %d %v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()
}

func TestTaskPinKeepsReviewedEditionAcrossActors(t *testing.T) {
	ts, repo, _, _ := setupTestServer(t)
	in := store.UpsertMaterialInput{Title: "Decision", ExternalKey: "docs:auth", Zone: contracts.ZoneConfirmed, BodyText: "version one"}
	first, _, err := repo.UpsertMaterial(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	task, err := repo.CreateTask(t.Context(), store.CreateTaskInput{Title: "Pin review task", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	member := ctxclient.New(ts.URL, "tok-member")
	viewer := ctxclient.New(ts.URL, "tok-viewer")
	path := "/api/v1/tasks/" + task.ID + "/pins"
	change := func(expected, next string) error {
		_, err := member.DoJSON(t.Context(), "PUT", path+"/"+first.ID, map[string]string{"expected": expected, "next": next})
		return err
	}
	if err = change("", first.BlobSHA256); err != nil {
		t.Fatal(err)
	}
	in.BodyText = "version two"
	second, _, err := repo.UpsertMaterial(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := viewer.DoJSON(t.Context(), "GET", path, nil)
	if err != nil {
		t.Fatal(err)
	}
	var pins []store.PinnedMaterial
	if err = json.Unmarshal(raw, &pins); err != nil || len(pins) != 1 || pins[0].Body != "version one" {
		t.Fatalf("unexpected pins %v %v", pins, err)
	}
	if err = change("", second.BlobSHA256); err == nil {
		t.Fatal("overwrote a pinned revision")
	}
	if err = change(first.BlobSHA256, second.BlobSHA256); err != nil {
		t.Fatal(err)
	}
	if _, err = viewer.DoJSON(t.Context(), "GET", "/api/v1/materials/"+first.ID+"?sha256="+first.BlobSHA256, nil); err == nil {
		t.Fatal("served mismatched edition")
	}
	if err = change(second.BlobSHA256, ""); err != nil {
		t.Fatal(err)
	}
}

func TestTaskDecisionPublicationIsRecoverable(t *testing.T) {
	ts, repo, _, scanner := setupTestServer(t)
	member := ctxclient.New(ts.URL, "tok-member")
	task, err := repo.CreateTask(t.Context(), store.CreateTaskInput{Title: "SSO decision task", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	origin := task.ID
	p, err := member.CreateProposal(t.Context(), ctxclient.CreateProposalRequest{TaskUUID: origin, Kind: contracts.ProposalDecision, Title: "SSO", Body: "Reviewed decision"})
	if err != nil || p.TaskUUID != origin {
		t.Fatalf("submit: %v %v", p, err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: repo, Scanner: scanner})
	offline := httptest.NewServer(router)
	defer offline.Close()
	reviewer := ctxclient.New(offline.URL, "tok-admin")
	if _, err = reviewer.ApproveProposal(t.Context(), p.ID, p.BlobSHA256); err == nil {
		t.Fatal("publication succeeded without publisher")
	}
	if _, err = reviewer.RejectProposal(t.Context(), p.ID, p.BlobSHA256, "race"); err == nil {
		t.Fatal("rejected committed decision")
	}
	hits, err := member.Search(t.Context(), "SSO", "team", "", 20)
	if err != nil || len(hits) != 0 {
		t.Fatalf("premature publication: %v %v", hits, err)
	}
	reviewer = ctxclient.New(ts.URL, "tok-admin")
	published, err := reviewer.ApproveProposal(t.Context(), p.ID, p.BlobSHA256)
	if err != nil || published.PublishedMaterialID == "" {
		t.Fatalf("retry: %v %v", published, err)
	}
	hits, err = member.Search(t.Context(), "SSO", "team", "", 20)
	if err != nil || len(hits) != 1 || hits[0].MaterialID != published.PublishedMaterialID {
		t.Fatalf("published: %v %v", hits, err)
	}
}

func TestConcurrentReviewHasOneDecision(t *testing.T) {
	ts, _, _, _ := setupTestServer(t)
	client := ctxclient.New(ts.URL, "tok-admin")
	p, err := client.CreateProposal(t.Context(), ctxclient.CreateProposalRequest{Title: "DecisionRace", Body: "same edition"})
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		accepted bool
		err      error
	}
	gate := make(chan struct{})
	results := make(chan result, 2)
	go func() {
		<-gate
		_, e := client.ApproveProposal(t.Context(), p.ID, p.BlobSHA256)
		results <- result{true, e}
	}()
	go func() {
		<-gate
		_, e := client.RejectProposal(t.Context(), p.ID, p.BlobSHA256, "outdated")
		results <- result{false, e}
	}()
	close(gate)
	a, b := <-results, <-results
	if (a.err == nil) == (b.err == nil) {
		t.Fatalf("expected exactly one decision: %v %v", a.err, b.err)
	}
	approved := a.accepted && a.err == nil || b.accepted && b.err == nil
	hits, err := client.Search(t.Context(), "DecisionRace", "team", "", 20)
	if err != nil || (len(hits) == 1) != approved {
		t.Fatalf("search inconsistent with decision: %v %v", hits, err)
	}
}
