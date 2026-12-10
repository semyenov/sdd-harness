package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestAgentLeasesAPITakeoverRBACAndLivePresenceUIACL(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Developer 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Волна 2: Leases",
		TicketKey:       "SDD-20",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Создаем restricted ActionPage от dev-1 для admin-1 (скрыта от dev-2 и viewer-1!).
	restrPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		CreatedByKind:    contracts.ExecutorAgent,
		CreatedByAgent:   "agy",
		CreatedBySession: "sess-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Приватный чекпоинт",
		BodyMarkdown:     "Только для dev-1 и admin-1.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "OK"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	doJSON := func(method, path, token string, hdrs map[string]string, body any) (int, []byte) {
		var r io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			r = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, ts.URL+path, r)
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range hdrs {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, out
	}

	// 1. dev-2 не может прикрепить чужую restricted waiting_page_id (404, без existence oracle).
	if c, _ := doJSON(http.MethodPost, "/api/v1/leases/heartbeat", "dev2-tok", map[string]string{
		HeaderExecutorKind: "agent",
		HeaderAgentKind:    "agy",
		HeaderAgentSession: "sess-dev2",
	}, map[string]any{
		"worktree_key":    "sdd-harness/feat-other",
		"phase":           "implement",
		"waiting_page_id": restrPage.ID,
	}); c != http.StatusNotFound {
		t.Fatalf("expected 404 when attaching inaccessible restricted waiting_page_id, got %d", c)
	}

	// 1b. dev-1 (agy/sess-1) берет lease в состоянии waiting_human с привязкой к своей restricted странице.
	code, raw := doJSON(http.MethodPost, "/api/v1/leases/heartbeat", "dev1-tok", map[string]string{
		HeaderExecutorKind: "agent",
		HeaderAgentKind:    "agy",
		HeaderAgentSession: "sess-1",
	}, map[string]any{
		"worktree_key":     "sdd-harness/feat-w2",
		"task_id":          task.ID,
		"repo_name":        "sdd-harness",
		"branch":           "feat/w2",
		"phase":            "implement",
		"state":            "waiting_human",
		"waiting_page_id":  restrPage.ID,
		"conflict_summary": "main: server.go",
	})
	if code != http.StatusOK {
		t.Fatalf("heartbeat sess-1 failed %d: %s", code, string(raw))
	}

	// 1c. GET /api/v1/leases скрывает restricted waiting_page_id от dev-2 и viewer-1, но показывает dev-1 и admin-1.
	for _, tc := range []struct {
		tok         string
		shouldSeeID bool
	}{
		{"dev1-tok", true},
		{"admin-tok", true},
		{"dev2-tok", false},
		{"viewer-tok", false},
	} {
		c, b := doJSON(http.MethodGet, "/api/v1/leases?active_only=true", tc.tok, nil, nil)
		if c != http.StatusOK {
			t.Fatalf("GET /api/v1/leases for %s: %d", tc.tok, c)
		}
		hasID := strings.Contains(string(b), restrPage.ID)
		if hasID != tc.shouldSeeID {
			t.Fatalf("GET /api/v1/leases ACL mismatch for %s: hasID=%v want=%v body=%s", tc.tok, hasID, tc.shouldSeeID, string(b))
		}
	}

	// 2. Вторая сессия dev-1 (codex/sess-2) получает 409 Conflict с указанием держателя sess-1.
	code, raw = doJSON(http.MethodPost, "/api/v1/leases/heartbeat", "dev1-tok", map[string]string{
		HeaderExecutorKind: "agent",
		HeaderAgentKind:    "codex",
		HeaderAgentSession: "sess-2",
	}, map[string]any{
		"worktree_key": "sdd-harness/feat-w2",
		"phase":        "implement",
	})
	if code != http.StatusConflict || !strings.Contains(string(raw), "sess-1") {
		t.Fatalf("expected 409 Conflict naming sess-1, got %d: %s", code, string(raw))
	}

	// 3. Чужой member dev-2 и viewer не могут сделать heartbeat/takeover/release (403).
	if c, _ := doJSON(http.MethodPost, "/api/v1/leases/takeover", "dev2-tok", map[string]string{HeaderAgentKind: "codex", HeaderAgentSession: "sess-dev2"}, map[string]any{"worktree_key": "sdd-harness/feat-w2"}); c != http.StatusForbidden {
		t.Fatalf("expected 403 for dev-2 takeover, got %d", c)
	}
	if c, _ := doJSON(http.MethodPost, "/api/v1/leases/release", "dev2-tok", nil, map[string]any{"worktree_key": "sdd-harness/feat-w2"}); c != http.StatusForbidden {
		t.Fatalf("expected 403 for dev-2 release, got %d", c)
	}
	if c, _ := doJSON(http.MethodPost, "/api/v1/leases/heartbeat", "viewer-tok", map[string]string{HeaderAgentKind: "agy", HeaderAgentSession: "v1"}, map[string]any{"worktree_key": "sdd-harness/feat-v"}); c != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer heartbeat, got %d", c)
	}
	if c, _ := doJSON(http.MethodPost, "/api/v1/leases/takeover", "viewer-tok", map[string]string{HeaderAgentKind: "agy", HeaderAgentSession: "v1"}, map[string]any{"worktree_key": "sdd-harness/feat-w2"}); c != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer takeover, got %d", c)
	}
	if c, _ := doJSON(http.MethodPost, "/api/v1/leases/release", "viewer-tok", nil, map[string]any{"worktree_key": "sdd-harness/feat-w2"}); c != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer release, got %d", c)
	}

	// 4. Панель "Активные агенты" в /inbox и /tasks: dev-1 и admin-1 видят /pages/<restrPage> и кнопку "Освободить",
	// а dev-2 и viewer-1 видят панель агента без скрытой ссылки и без кнопки "Освободить".
	dev1Cookie, dev1CSRF := loginCookieSession(t, ts.URL, "dev1-tok")
	dev2Cookie, dev2CSRF := loginCookieSession(t, ts.URL, "dev2-tok")
	adminCookie, _ := loginCookieSession(t, ts.URL, "admin-tok")
	viewerCookie, _ := loginCookieSession(t, ts.URL, "viewer-tok")
	fetchHTML := func(path string, c *http.Cookie) string {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(c)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, resp.StatusCode)
		}
		return string(b)
	}
	for _, path := range []string{"/inbox", "/tasks"} {
		for _, c := range []*http.Cookie{dev1Cookie, adminCookie, dev2Cookie, viewerCookie} {
			h := fetchHTML(path, c)
			if !strings.Contains(h, `id="ctx-nav-agents"`) || !strings.Contains(h, `data-count="1"`) {
				t.Fatalf("missing #ctx-nav-agents indicator on %s", path)
			}
			if strings.Contains(h, `class="ctx-agents-strip"`) {
				t.Fatalf("unexpected .ctx-agents-strip on %s", path)
			}
		}
	}
	for _, c := range []*http.Cookie{dev1Cookie, adminCookie} {
		h := fetchHTML("/agents", c)
		if !strings.Contains(h, "Агент · agy") || !strings.Contains(h, "/pages/"+restrPage.ID) || !strings.Contains(h, "Освободить") {
			t.Fatalf("authorized actor missing live agent card/link/release on /agents:\n%s", h)
		}
	}
	for _, c := range []*http.Cookie{dev2Cookie, viewerCookie} {
		h := fetchHTML("/agents", c)
		if !strings.Contains(h, "Developer 1") {
			t.Fatalf("other actor should see active agent card on /agents:\n%s", h)
		}
		if strings.Contains(h, "/pages/"+restrPage.ID) {
			t.Fatalf("ACL leak: unauthorized actor saw restricted waiting page link /pages/%s on /agents", restrPage.ID)
		}
		if strings.Contains(h, "Освободить") {
			t.Fatalf("unauthorized actor should not see release button for dev-1 lease on /agents")
		}
	}

	// 4b. HTML POST /leases/release с неверным CSRF или от чужого dev-2 -> 403.
	noRedir := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	postHTMLRelease := func(cookie *http.Cookie, csrf, key string) int {
		form := url.Values{"csrf_token": {csrf}, "worktree_key": {key}, "return_to": {"/inbox"}}
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/leases/release", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(cookie)
		resp, err := noRedir.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if status := postHTMLRelease(dev1Cookie, "bad-csrf", "sdd-harness/feat-w2"); status != http.StatusForbidden {
		t.Fatalf("expected 403 for bad csrf on /leases/release, got %d", status)
	}
	if status := postHTMLRelease(dev2Cookie, dev2CSRF, "sdd-harness/feat-w2"); status != http.StatusForbidden {
		t.Fatalf("expected 403 for dev-2 on /leases/release, got %d", status)
	}

	// 5. Свой takeover от dev-1 (codex/sess-2) -> 200 OK + audit_events + SSE agent_lease.updated.
	code, raw = doJSON(http.MethodPost, "/api/v1/leases/takeover", "dev1-tok", map[string]string{
		HeaderExecutorKind: "agent",
		HeaderAgentKind:    "codex",
		HeaderAgentSession: "sess-2",
	}, map[string]any{
		"worktree_key": "sdd-harness/feat-w2",
		"task_id":      task.ID,
		"phase":        "implement",
		"reason":       "switching to codex",
	})
	if code != http.StatusOK || !strings.Contains(string(raw), `"session_id":"sess-2"`) {
		t.Fatalf("expected takeover 200 by dev-1, got %d: %s", code, string(raw))
	}

	// 5b. Admin takeover чужого активного lease -> 200 OK.
	code, raw = doJSON(http.MethodPost, "/api/v1/leases/takeover", "admin-tok", map[string]string{
		HeaderExecutorKind: "agent",
		HeaderAgentKind:    "pigo",
		HeaderAgentSession: "sess-admin",
	}, map[string]any{
		"worktree_key": "sdd-harness/feat-w2",
		"phase":        "review",
		"reason":       "admin recovery",
	})
	if code != http.StatusOK || !strings.Contains(string(raw), `"actor_id":"admin-1"`) {
		t.Fatalf("expected admin takeover 200, got %d: %s", code, string(raw))
	}

	// 6. Admin освобождает lease через API, затем dev-1 снова берет и освобождает через HTML POST /leases/release.
	if c, b := doJSON(http.MethodPost, "/api/v1/leases/release", "admin-tok", nil, map[string]any{"worktree_key": "sdd-harness/feat-w2"}); c != http.StatusOK {
		t.Fatalf("admin release failed %d: %s", c, string(b))
	}
	if c, b := doJSON(http.MethodPost, "/api/v1/leases/heartbeat", "dev1-tok", map[string]string{
		HeaderExecutorKind: "agent",
		HeaderAgentKind:    "agy",
		HeaderAgentSession: "sess-3",
	}, map[string]any{"worktree_key": "sdd-harness/feat-w2", "phase": "implement"}); c != http.StatusOK {
		t.Fatalf("re-acquire failed %d: %s", c, string(b))
	}
	if status := postHTMLRelease(dev1Cookie, dev1CSRF, "sdd-harness/feat-w2"); status != http.StatusSeeOther {
		t.Fatalf("expected 303 on POST /leases/release, got %d", status)
	}

	// Проверяем SSE agent_lease.updated для takeover и released, а также audit_events.
	evs, _ := repo.ListEventsSince(ctx, 0, 100)
	var seenTakeoverSSE, seenReleaseSSE bool
	for _, ev := range evs {
		if ev.Kind == contracts.EventAgentLeaseUpdated && ev.EntityID == "sdd-harness/feat-w2" {
			if ev.Payload["action"] == "takeover" {
				seenTakeoverSSE = true
			}
			if ev.Payload["action"] == "released" {
				seenReleaseSSE = true
			}
		}
	}
	if !seenTakeoverSSE || !seenReleaseSSE {
		t.Fatalf("expected SSE agent_lease.updated for both takeover and released, got takeover=%v release=%v", seenTakeoverSSE, seenReleaseSSE)
	}
	audits, err := repo.ListAuditEvents(ctx, store.AuditFilter{Limit: 100})
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}
	var seenTakeoverAudit, seenReleaseAudit bool
	for _, a := range audits {
		if a.HookEvent == "agent_lease.takeover" {
			seenTakeoverAudit = true
		}
		if a.HookEvent == "agent_lease.released" {
			seenReleaseAudit = true
		}
	}
	if !seenTakeoverAudit || !seenReleaseAudit {
		t.Fatalf("expected audit_events for takeover and release, got takeover=%v release=%v", seenTakeoverAudit, seenReleaseAudit)
	}

	listCode, listRaw := doJSON(http.MethodGet, "/api/v1/leases?active_only=true", "viewer-tok", nil, nil)
	if listCode != http.StatusOK || strings.Contains(string(listRaw), "sdd-harness/feat-w2") {
		t.Fatalf("expected released lease excluded from active_only=true, got %d: %s", listCode, string(listRaw))
	}
}
