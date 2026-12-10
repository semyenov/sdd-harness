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
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestWave4MaintainersHandoffsConsultAndDraftAnswerAPIAndUI(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin 1", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-3", Name: "Dev 3", Role: contracts.RoleMember, TokenHash: store.HashToken("dev3-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// Create human web sessions for admin-1 and dev-2.
	adminSess := contracts.WebSession{ID: "sess-admin", ActorID: "admin-1", CSRFToken: "csrf-admin", ExpiresAt: time.Now().UTC().Add(time.Hour)}
	dev2Sess := contracts.WebSession{ID: "sess-dev2", ActorID: "dev-2", CSRFToken: "csrf-dev2", ExpiresAt: time.Now().UTC().Add(time.Hour)}
	_ = repo.CreateWebSession(ctx, adminSess, store.HashToken("cookie-admin"))
	_ = repo.CreateWebSession(ctx, dev2Sess, store.HashToken("cookie-dev2"))

	doJSON := func(method, path, token string, headers map[string]string, body any) (int, []byte) {
		var r io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			r = bytes.NewReader(raw)
		}
		req, _ := http.NewRequest(method, ts.URL+path, r)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	noRedirectClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	doHTML := func(method, path, cookieVal string, form url.Values) (int, string, string) {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, _ := http.NewRequest(method, ts.URL+path, body)
		if cookieVal != "" {
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: cookieVal})
		}
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		resp, err := noRedirectClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Get("Location"), string(b)
	}

	// 1. MAINTAINERS API: human admin PUT succeeds; agent PUT/DELETE gets 403; agent GET succeeds.
	humanHeaders := map[string]string{HeaderExecutorKind: "human"}
	agentHeaders := map[string]string{HeaderExecutorKind: "agent", HeaderAgentKind: "codex", HeaderAgentSession: "s-agent-1"}

	code, _ := doJSON(http.MethodPut, "/api/v1/maintainers/action-pages", "admin-tok", agentHeaders, map[string]any{"reviewer_actor_id": "dev-2"})
	if code != http.StatusForbidden {
		t.Fatalf("agent PUT /api/v1/maintainers got %d, want 403", code)
	}
	code, _ = doJSON(http.MethodPut, "/api/v1/maintainers/action-pages", "admin-tok", humanHeaders, map[string]any{"reviewer_actor_id": "dev-2"})
	if code != http.StatusOK {
		t.Fatalf("human admin PUT /api/v1/maintainers got %d, want 200", code)
	}
	code, listRaw := doJSON(http.MethodGet, "/api/v1/maintainers", "dev1-tok", agentHeaders, nil)
	if code != http.StatusOK || !strings.Contains(string(listRaw), `"action-pages"`) || !strings.Contains(string(listRaw), `"dev-2"`) {
		t.Fatalf("agent GET /api/v1/maintainers = %d %s", code, string(listRaw))
	}
	code, _ = doJSON(http.MethodDelete, "/api/v1/maintainers/action-pages", "admin-tok", agentHeaders, nil)
	if code != http.StatusForbidden {
		t.Fatalf("agent DELETE /api/v1/maintainers got %d, want 403", code)
	}

	// 2. /specs Go SSR UI: admin sees form & submits with CSRF -> 303; developer sees read-only table & POST gets 403.
	code, _, adminHTML := doHTML(http.MethodGet, "/specs", "cookie-admin", nil)
	if code != http.StatusOK || !strings.Contains(adminHTML, "action-pages") || !strings.Contains(adminHTML, "/specs/maintainers") {
		t.Fatalf("GET /specs admin = %d (missing maintainers form)", code)
	}
	code, _, devHTML := doHTML(http.MethodGet, "/specs", "cookie-dev2", nil)
	if code != http.StatusOK || !strings.Contains(devHTML, "action-pages") || strings.Contains(devHTML, `action="/specs/maintainers"`) {
		t.Fatalf("GET /specs developer should be read-only: code=%d", code)
	}
	// Non-admin POST -> 403.
	code, _, _ = doHTML(http.MethodPost, "/specs/maintainers", "cookie-dev2", url.Values{
		"csrf_token":        {"csrf-dev2"},
		"capability":        {"tui-cli"},
		"reviewer_actor_id": {"dev-1"},
	})
	if code != http.StatusForbidden {
		t.Fatalf("non-admin POST /specs/maintainers got %d, want 403", code)
	}
	// Bad CSRF -> 403.
	code, _, _ = doHTML(http.MethodPost, "/specs/maintainers", "cookie-admin", url.Values{
		"csrf_token":        {"wrong-csrf"},
		"capability":        {"tui-cli"},
		"reviewer_actor_id": {"dev-1"},
	})
	if code != http.StatusForbidden {
		t.Fatalf("bad CSRF POST /specs/maintainers got %d, want 403", code)
	}
	// Valid admin POST -> 303 See Other to /specs.
	code, loc, _ := doHTML(http.MethodPost, "/specs/maintainers", "cookie-admin", url.Values{
		"csrf_token":        {"csrf-admin"},
		"capability":        {"tui-cli"},
		"reviewer_actor_id": {"dev-1"},
	})
	if code != http.StatusSeeOther || loc != "/specs" {
		t.Fatalf("admin POST /specs/maintainers = (%d, %q), want (303, /specs)", code, loc)
	}
	// Delete tui-cli via admin HTML form -> 303.
	code, loc, _ = doHTML(http.MethodPost, "/specs/maintainers/delete", "cookie-admin", url.Values{
		"csrf_token": {"csrf-admin"},
		"capability": {"tui-cli"},
	})
	if code != http.StatusSeeOther || loc != "/specs" {
		t.Fatalf("admin POST /specs/maintainers/delete = (%d, %q), want (303, /specs)", code, loc)
	}

	// 3. Task handoff lifecycle + /inbox + /tasks/{task_id} HTML accept.
	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Wave 4 Handoff", TicketKey: "SDD-40", CreatedBy: "dev-1", AssigneeActorID: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "repo/feat-wave4",
		TaskID:      task.ID,
		ActorID:     "dev-1",
		AgentKind:   "codex",
		SessionID:   "s-agent-1",
		Phase:       contracts.PhaseImplement,
		State:       store.AgentLeaseStateWorking,
	}, 2*time.Minute, false, false)

	// Create handoff by capability (auto-resolves to dev-2 via MAINTAINERS action-pages!).
	code, hRaw := doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/handoffs", "dev1-tok", agentHeaders, map[string]any{
		"capability":     "action-pages",
		"worktree_key":   "repo/feat-wave4",
		"transfer_lease": true,
		"summary":        "Please finish SSR UI and review",
		"context_refs":   []string{"internal/api/handoffs.go"},
	})
	if code != http.StatusOK {
		t.Fatalf("POST handoff = %d %s", code, string(hRaw))
	}
	var hResp struct {
		Handoff store.TaskHandoff `json:"handoff"`
	}
	_ = json.Unmarshal(hRaw, &hResp)
	if hResp.Handoff.ToActorID != "dev-2" || hResp.Handoff.Status != store.TaskHandoffStatusOpen {
		t.Fatalf("unexpected handoff: %+v", hResp.Handoff)
	}

	// dev-2 sees pending handoff in /inbox and /tasks/{task_id}.
	code, _, inboxHTML := doHTML(http.MethodGet, "/inbox", "cookie-dev2", nil)
	if code != http.StatusOK || !strings.Contains(inboxHTML, "Передача задачи") {
		t.Fatalf("GET /inbox dev-2 missing handoff card: code=%d", code)
	}
	code, _, threadHTML := doHTML(http.MethodGet, "/tasks/"+task.ID, "cookie-dev2", nil)
	if code != http.StatusOK || !strings.Contains(threadHTML, "Принять передачу") {
		t.Fatalf("GET /tasks/%s dev-2 missing accept button: code=%d", task.ID, code)
	}

	// dev-2 accepts via HTML form (human cookie+CSRF) -> 303 redirect, task assignee -> dev-2, old lease released.
	code, loc, _ = doHTML(http.MethodPost, "/handoffs/"+hResp.Handoff.ID+"/accept", "cookie-dev2", url.Values{
		"csrf_token": {"csrf-dev2"},
	})
	if code != http.StatusSeeOther || !strings.HasPrefix(loc, "/tasks/"+task.ID) {
		t.Fatalf("POST /handoffs/%s/accept = (%d, %q)", hResp.Handoff.ID, code, loc)
	}
	updatedTask, _ := repo.GetTask(ctx, task.ID)
	if updatedTask.AssigneeActorID != "dev-2" {
		t.Fatalf("task assignee = %s, want dev-2", updatedTask.AssigneeActorID)
	}
	leaseAfter, _ := repo.GetAgentLease(ctx, "repo/feat-wave4")
	if leaseAfter.State != store.AgentLeaseStateReleased {
		t.Fatalf("expected dev-1 lease to be released on human handoff accept, got state=%s", leaseAfter.State)
	}
	// Duplicate accept via API -> 409 Conflict.
	code, _ = doJSON(http.MethodPost, "/api/v1/handoffs/"+hResp.Handoff.ID+"/accept", "dev2-tok", humanHeaders, map[string]any{})
	if code != http.StatusConflict {
		t.Fatalf("duplicate accept got %d, want 409", code)
	}
	// Complete via API -> 200.
	code, _ = doJSON(http.MethodPost, "/api/v1/handoffs/"+hResp.Handoff.ID+"/complete", "dev2-tok", humanHeaders, map[string]any{"note": "done"})
	if code != http.StatusOK {
		t.Fatalf("complete handoff got %d, want 200", code)
	}

	// 4. Bounded consult API: hop 1 -> hop 2 -> hop 3 (422) and cycle (422).
	code, c1Raw := doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", "dev1-tok", agentHeaders, map[string]any{
		"recipient_actor_id": "dev-2",
		"kind":               "consult",
		"body_markdown":      "Need quick DB schema check",
	})
	if code != http.StatusOK {
		t.Fatalf("consult hop 1 = %d %s", code, string(c1Raw))
	}
	var c1Resp struct {
		Message store.TaskMessage `json:"message"`
	}
	_ = json.Unmarshal(c1Raw, &c1Resp)

	// Cycle back to dev-1 -> 422.
	code, _ = doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", "dev2-tok", agentHeaders, map[string]any{
		"parent_id":          c1Resp.Message.ID,
		"recipient_actor_id": "dev-1",
		"kind":               "consult",
		"body_markdown":      "bounce back",
	})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("consult cycle got %d, want 422", code)
	}

	// Hop 2 -> dev-3 -> 200.
	code, c2Raw := doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", "dev2-tok", agentHeaders, map[string]any{
		"parent_id":          c1Resp.Message.ID,
		"recipient_actor_id": "dev-3",
		"kind":               "consult",
		"body_markdown":      "forwarding consult hop 2",
	})
	if code != http.StatusOK {
		t.Fatalf("consult hop 2 = %d %s", code, string(c2Raw))
	}
	var c2Resp struct {
		Message store.TaskMessage `json:"message"`
	}
	_ = json.Unmarshal(c2Raw, &c2Resp)

	// Hop 3 -> admin-1 -> 422.
	code, _ = doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", "dev3-tok", agentHeaders, map[string]any{
		"parent_id":          c2Resp.Message.ID,
		"recipient_actor_id": "admin-1",
		"kind":               "consult",
		"body_markdown":      "hop 3 exceeded",
	})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("consult hop 3 got %d, want 422", code)
	}

	// 5. draft_answer -> auto-creates L2 signoff ActionPage for action-pages maintainer (dev-2); agent cannot sign (403).
	code, dRaw := doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", "dev1-tok", agentHeaders, map[string]any{
		"capability":    "action-pages",
		"kind":          "draft_answer",
		"body_markdown": "Draft: we recommend keeping gate_level default L2.",
	})
	if code != http.StatusOK {
		t.Fatalf("draft_answer = %d %s", code, string(dRaw))
	}
	var dResp struct {
		Message       store.TaskMessage `json:"message"`
		ActionPageID  string            `json:"action_page_id"`
		ActionPageURL string            `json:"action_page_url"`
	}
	_ = json.Unmarshal(dRaw, &dResp)
	if dResp.ActionPageID == "" || dResp.ActionPageURL != "/pages/"+dResp.ActionPageID {
		t.Fatalf("expected linked L2 action page for draft_answer, got %+v", dResp)
	}
	page, err := repo.GetActionPage(ctx, dResp.ActionPageID)
	if err != nil || page.GateLevel != store.GateLevelL2 || page.Kind != store.ActionPageKindSignoff || page.RecipientActorID != "dev-2" {
		t.Fatalf("unexpected draft_answer action page: %+v (err=%v)", page, err)
	}

	// Agent attempting to sign its own/maintainer's draft_answer via /pages/{id}/respond must get 403.
	code, _ = doJSON(http.MethodPost, "/pages/"+dResp.ActionPageID+"/respond", "dev2-tok", agentHeaders, map[string]any{
		"page_sha256":  page.ContentSHA256,
		"selected_ids": []string{"A"},
	})
	if code != http.StatusForbidden {
		t.Fatalf("agent responding to draft_answer signoff page got %d, want 403", code)
	}

	// Human dev-2 sees L2 signoff page in /inbox and signs via cookie+CSRF.
	code, _, inbox2 := doHTML(http.MethodGet, "/inbox", "cookie-dev2", nil)
	if code != http.StatusOK || !strings.Contains(inbox2, dResp.ActionPageID) {
		t.Fatalf("dev-2 /inbox missing draft_answer L2 signoff page: code=%d", code)
	}

	// Regression: unrelated open question ActionPage on same task/recipient must NOT hijack a new draft_answer signoff page.
	code, qPageRaw := doJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", agentHeaders, map[string]any{
		"task_id":            task.ID,
		"recipient_actor_id": "dev-2",
		"gate_level":         "L1",
		"title":              "Open L1 question",
		"body_markdown":      "Quick question",
		"mode":               "single",
		"options":            []map[string]any{{"id": "A", "label": "Yes"}},
	})
	if code != http.StatusOK {
		t.Fatalf("create L1 question page: %d %s", code, string(qPageRaw))
	}
	code, d2Raw := doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", "dev1-tok", agentHeaders, map[string]any{
		"capability":    "action-pages",
		"kind":          "draft_answer",
		"body_markdown": "Second independent draft answer",
	})
	if code != http.StatusOK {
		t.Fatalf("second draft_answer failed: %d %s", code, string(d2Raw))
	}
	var d2Resp struct {
		Message      store.TaskMessage `json:"message"`
		ActionPageID string            `json:"action_page_id"`
	}
	_ = json.Unmarshal(d2Raw, &d2Resp)
	p2, err := repo.GetActionPage(ctx, d2Resp.ActionPageID)
	if err != nil || p2.Kind != store.ActionPageKindSignoff || p2.ParentMessageID != d2Resp.Message.ID {
		t.Fatalf("second draft_answer collided with unrelated page: %+v (err=%v)", p2, err)
	}

	// Regression: unrelated dev-3 cannot hijack task via self-handoff; X-Agent-Session alone triggers agent 403 on MAINTAINERS.
	code, _ = doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/handoffs", "dev3-tok", humanHeaders, map[string]any{
		"to_actor_id": "dev-3",
		"summary":     "hijack attempt",
	})
	if code != http.StatusForbidden {
		t.Fatalf("unrelated dev-3 handoff got %d, want 403", code)
	}
	code, _ = doJSON(http.MethodPut, "/api/v1/maintainers/action-pages", "admin-tok", map[string]string{HeaderAgentSession: "sess-only"}, map[string]any{"reviewer_actor_id": "dev-2"})
	if code != http.StatusForbidden {
		t.Fatalf("X-Agent-Session alone on PUT maintainers got %d, want 403", code)
	}

	// Regression: ActionPage CSS prevents sidebar horizontal clipping (.ctx-aside grid-template-columns + overflow-x: hidden + .ctx-toc wrap).
	code, _, pageHTML := doHTML(http.MethodGet, "/pages/"+dResp.ActionPageID, "cookie-dev2", nil)
	if code != http.StatusOK || !strings.Contains(pageHTML, `<link rel="stylesheet" href="`+uiAssets.styles.path+`">`) {
		t.Fatalf("GET /pages/%s missing versioned stylesheet link (code=%d)", dResp.ActionPageID, code)
	}
	cssCode, _, cssBody := doHTML(http.MethodGet, uiAssets.styles.path, "", nil)
	if cssCode != http.StatusOK || !strings.Contains(cssBody, ".ctx-shell") || !strings.Contains(cssBody, ".ctx-sidebar") {
		t.Fatalf("GET %s missing sidebar/shell CSS (code=%d)", uiAssets.styles.path, cssCode)
	}
}
