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

type identityFakeOV struct{}

func (identityFakeOV) Health(context.Context) error { return nil }
func (identityFakeOV) PutResource(context.Context, string, string, string, map[string]any) error {
	return nil
}

func TestDualIdentityActionPageMessageUIAndAudit(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Проверка двойной идентичности",
		TicketKey:       "SDD-12",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	doAgentJSON := func(method, path, token string, headers map[string]string, body any) (int, []byte) {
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
		for k, v := range headers {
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

	agentHdrs := map[string]string{
		HeaderExecutorKind: "agent",
		HeaderAgentKind:    "agy",
		HeaderAgentSession: "sess-wave-1",
	}

	// 1. Агент создает ActionPage и TaskMessage.
	code, raw := doAgentJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", agentHdrs, map[string]any{
		"task_id":            task.ID,
		"recipient_actor_id": "admin-1",
		"title":              "Чекпоинт агента",
		"body_markdown":      "Проверьте план.",
		"mode":               "single",
		"options":            []map[string]string{{"id": "A", "label": "Одобрить"}},
	})
	if code != http.StatusOK {
		t.Fatalf("create page failed %d: %s", code, string(raw))
	}
	var pageResp struct {
		Page store.ActionPage `json:"page"`
	}
	if err := json.Unmarshal(raw, &pageResp); err != nil {
		t.Fatal(err)
	}
	if pageResp.Page.CreatedByKind != contracts.ExecutorAgent || pageResp.Page.CreatedByAgent != "agy" || pageResp.Page.CreatedBySession != "sess-wave-1" {
		t.Fatalf("unexpected action page identity: %+v", pageResp.Page)
	}

	code, raw = doAgentJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", "dev1-tok", agentHdrs, map[string]any{
		"recipient_actor_id": "admin-1",
		"kind":               "question",
		"body_markdown":      "Нужно уточнить границу.",
	})
	if code != http.StatusOK {
		t.Fatalf("post message failed %d: %s", code, string(raw))
	}
	var msgResp struct {
		Message TaskMessageDTO `json:"message"`
	}
	if err := json.Unmarshal(raw, &msgResp); err != nil {
		t.Fatal(err)
	}
	if msgResp.Message.AuthorKind != store.TaskMessageAuthorAgent || msgResp.Message.AuthorAgent != "agy" || msgResp.Message.AuthorSession != "sess-wave-1" {
		t.Fatalf("unexpected task message identity: %+v", msgResp.Message)
	}

	// 2. Проверяем реальные agent_kind и session_id в audit_events (без заглушки "api").
	code, raw = doAgentJSON(http.MethodGet, "/api/v1/audit?limit=20", "admin-tok", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("audit list failed %d: %s", code, string(raw))
	}
	var auditResp struct {
		Events []contracts.AuditEvent `json:"events"`
	}
	if err := json.Unmarshal(raw, &auditResp); err != nil {
		t.Fatal(err)
	}
	foundPageAudit := false
	foundMsgAudit := false
	for _, ev := range auditResp.Events {
		if ev.HookEvent == "action_page.created" && ev.AgentKind == "agy" && ev.SessionID == "sess-wave-1" {
			foundPageAudit = true
		}
		if ev.HookEvent == "task_message.posted" && ev.AgentKind == "agy" && ev.SessionID == "sess-wave-1" {
			foundMsgAudit = true
		}
	}
	if !foundPageAudit || !foundMsgAudit {
		t.Fatalf("expected real agent_kind=agy and session_id=sess-wave-1 in audit_events, got %+v", auditResp.Events)
	}

	// 3. Проверяем рендер имен и бейджа "Агент · agy" на /inbox, /tasks/{id} и /pages/{id}.
	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	getHTML := func(path string) string {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(adminCookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", path, resp.StatusCode, string(b))
		}
		return string(b)
	}
	for _, path := range []string{"/inbox", "/tasks/" + task.ID, "/pages/" + pageResp.Page.ID} {
		html := getHTML(path)
		if !strings.Contains(html, "Developer 1") || !strings.Contains(html, "Агент · agy") {
			t.Fatalf("expected resolved name Developer 1 and badge 'Агент · agy' on %s, got:\n%s", path, html)
		}
	}

	// 4. Cookie-сессия с подставленными агентскими заголовками все равно фиксируется как human/web.
	form := url.Values{
		"_csrf":         {adminCSRF},
		"kind":          {"reply"},
		"body_markdown": {"Ответ живого человека."},
	}
	replyReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task.ID+"/reply", strings.NewReader(form.Encode()))
	replyReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	replyReq.Header.Set(HeaderExecutorKind, "agent")
	replyReq.Header.Set(HeaderAgentKind, "codex")
	replyReq.AddCookie(adminCookie)
	noRedirectClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noRedirectClient.Do(replyReq)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on cookie reply, got %d", resp.StatusCode)
	}
	threadHTML := getHTML("/tasks/" + task.ID)
	if !strings.Contains(threadHTML, "Lead Admin") || !strings.Contains(threadHTML, "Участник") {
		t.Fatalf("expected cookie reply rendered as human 'Участник', got:\n%s", threadHTML)
	}

	// 5. Небезопасный XSS-заголовок X-Agent-Kind отклоняется в санитизаторе, но fail-closed остается agent.
	code, raw = doAgentJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", map[string]string{
		HeaderExecutorKind: "human",
		HeaderAgentKind:    "<script>alert(1)</script>",
		HeaderAgentSession: "bad session with spaces!",
	}, map[string]any{
		"title":         "Тест санитизации заголовков",
		"body_markdown": "Текст страницы.",
		"mode":          "single",
		"options":       []map[string]string{{"id": "A", "label": "Да"}},
	})
	if code != http.StatusOK {
		t.Fatalf("create sanitized page failed %d: %s", code, string(raw))
	}
	var badHdrResp struct {
		Page store.ActionPage `json:"page"`
	}
	_ = json.Unmarshal(raw, &badHdrResp)
	if badHdrResp.Page.CreatedByKind != contracts.ExecutorAgent || badHdrResp.Page.CreatedByAgent != "agent" || badHdrResp.Page.CreatedBySession != "" {
		t.Fatalf("expected fail-closed sanitized agent identity, got %+v", badHdrResp.Page)
	}
	badPageHTML := getHTML("/pages/" + badHdrResp.Page.ID)
	if strings.Contains(badPageHTML, "<script>alert(1)</script>") {
		t.Fatalf("XSS payload from X-Agent-Kind leaked into HTML")
	}

	// 6. Cookie-вызов API (/api/v1/pages и /api/v1/tasks/{id}/messages) с подставленными агентскими заголовками
	// фиксируется как human/web, записывает web_sessions.id ТОЛЬКО в audit_events и НЕ утекает в created_by_session/author_session/SSE.
	cookiePageBody, _ := json.Marshal(map[string]any{
		"task_id":       task.ID,
		"title":         "Страница человека из браузера",
		"body_markdown": "Создано человеком.",
		"mode":          "single",
		"options":       []map[string]string{{"id": "Y", "label": "Да"}},
	})
	cpReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pages", bytes.NewReader(cookiePageBody))
	cpReq.Header.Set("Content-Type", "application/json")
	cpReq.Header.Set("X-CSRF-Token", adminCSRF)
	cpReq.Header.Set(HeaderExecutorKind, "agent")
	cpReq.Header.Set(HeaderAgentKind, "codex")
	cpReq.AddCookie(adminCookie)
	cpResp, err := http.DefaultClient.Do(cpReq)
	if err != nil {
		t.Fatal(err)
	}
	cpRaw, _ := io.ReadAll(cpResp.Body)
	cpResp.Body.Close()
	if cpResp.StatusCode != http.StatusOK {
		t.Fatalf("cookie POST /api/v1/pages failed %d: %s", cpResp.StatusCode, string(cpRaw))
	}
	var cpOut struct {
		Page store.ActionPage `json:"page"`
	}
	_ = json.Unmarshal(cpRaw, &cpOut)
	if cpOut.Page.CreatedByKind != contracts.ExecutorHuman || cpOut.Page.CreatedByAgent != "" || cpOut.Page.CreatedBySession != "" {
		t.Fatalf("human cookie page must NOT store agent or web_session id: %+v", cpOut.Page)
	}
	// Bearer-агент не может ответить на /pages/{id}/respond (403).
	bearerRespCode, _ := doAgentJSON(http.MethodPost, "/pages/"+pageResp.Page.ID+"/respond", "admin-tok", agentHdrs, map[string]any{
		"page_sha256":  pageResp.Page.ContentSHA256,
		"selected_ids": []string{"A"},
	})
	if bearerRespCode != http.StatusForbidden {
		t.Fatalf("expected 403 for bearer agent on /pages/{id}/respond, got %d", bearerRespCode)
	}

	// 7. Ответ человека на страницу агента публикует created_by_session в SSE action_page.responded.
	respPayload, _ := json.Marshal(map[string]any{
		"csrf_token":   adminCSRF,
		"page_sha256":  pageResp.Page.ContentSHA256,
		"selected_ids": []string{"A"},
	})
	respondReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+pageResp.Page.ID+"/respond", bytes.NewReader(respPayload))
	respondReq.Header.Set("Content-Type", "application/json")
	respondReq.Header.Set(HeaderExecutorKind, "agent")
	respondReq.Header.Set(HeaderAgentKind, "codex")
	respondReq.AddCookie(adminCookie)
	respondResp, err := http.DefaultClient.Do(respondReq)
	if err != nil {
		t.Fatal(err)
	}
	respondResp.Body.Close()
	if respondResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on cookie respond even with spoofed agent header, got %d", respondResp.StatusCode)
	}
	evs, err := repo.ListEventsSince(ctx, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	foundSSE := false
	for _, ev := range evs {
		if ev.Kind == contracts.EventActionPageResponded && ev.EntityID == pageResp.Page.ID {
			if ev.Payload["created_by_session"] == "sess-wave-1" && ev.Payload["created_by_agent"] == "agy" {
				foundSSE = true
			}
		}
	}
	if !foundSSE {
		t.Fatalf("expected created_by_session=sess-wave-1 in action_page.responded SSE payload, got %+v", evs)
	}
	// Проверяем, что cookie-создание страницы и ответ записали agent_kind="web" и непустой web_session_id в audit_events.
	code, raw = doAgentJSON(http.MethodGet, "/api/v1/audit?limit=50", "admin-tok", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("audit list 2 failed %d: %s", code, string(raw))
	}
	_ = json.Unmarshal(raw, &auditResp)
	foundWebAudit := false
	for _, ev := range auditResp.Events {
		if ev.HookEvent == "action_page.created" && ev.FilePath == "/pages/"+cpOut.Page.ID && ev.AgentKind == "web" && ev.SessionID != "" {
			foundWebAudit = true
		}
	}
	if !foundWebAudit {
		t.Fatalf("expected web_session id recorded strictly in audit_events for cookie page, got %+v", auditResp.Events)
	}
}

func TestAgentExecutorBlockedOnL2L3GovernanceEndpointsAndProposalsUI(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner, OV: identityFakeOV{}})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// Создаем draft spec.
	mat, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:demo:spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/demo/spec.md",
		Title:       "Demo Spec",
		BodyText:    "# Demo Spec\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	sp, _, err := repo.UpsertSpec(ctx, "demo", "Demo Spec", mat.ID, mat.BlobSHA256)
	if err != nil {
		t.Fatal(err)
	}

	doReq := func(method, path, token string, headers map[string]string, body any) (int, []byte) {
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
		for k, v := range headers {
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

	// 1. Агент создает proposal с X-Agent-Kind: agy.
	code, raw := doReq(http.MethodPost, "/api/v1/proposals", "dev1-tok", map[string]string{
		HeaderExecutorKind: "agent",
		HeaderAgentKind:    "agy",
		HeaderAgentSession: "sess-prop-1",
	}, map[string]any{
		"kind":  "decision",
		"title": "Архитектурное решение агента",
		"body":  "Предлагается использовать явный ExecutorIdentity.",
	})
	if code != http.StatusOK {
		t.Fatalf("create proposal failed %d: %s", code, string(raw))
	}
	var pr store.ProposalRecord
	if err := json.Unmarshal(raw, &pr); err != nil {
		t.Fatal(err)
	}
	if pr.AuthorKind != contracts.ExecutorAgent || pr.AuthorAgent != "agy" {
		t.Fatalf("expected proposal author_kind=agent, author_agent=agy, got %+v", pr)
	}

	// Проверяем рендер бейджа в /proposals.
	adminCookie, _ := loginCookieSession(t, ts.URL, "admin-tok")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/proposals", nil)
	req.AddCookie(adminCookie)
	htmlResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	htmlBytes, _ := io.ReadAll(htmlResp.Body)
	htmlResp.Body.Close()
	if !strings.Contains(string(htmlBytes), "Developer 1") || !strings.Contains(string(htmlBytes), "Агент · agy") {
		t.Fatalf("expected Developer 1 and 'Агент · agy' on /proposals, got:\n%s", string(htmlBytes))
	}

	// 2. Агент с токеном admin-1 блокируется (403) на всех L2/L3 эндпоинтах, в т.ч. при конфликте/неизвестном значении/дубликате заголовков и при обмене токена на cookie.
	agentVariants := []map[string][]string{
		{HeaderExecutorKind: {"agent"}},
		{HeaderExecutorKind: {"bot"}},
		{HeaderAgentKind: {"codex"}},
		{HeaderExecutorKind: {"human"}, HeaderAgentKind: {"codex"}},
		{HeaderExecutorKind: {"human"}, HeaderAgentKind: {"<bad>"}},
		{HeaderExecutorKind: {"human", "agent"}},
		{HeaderAgentKind: {"", "codex"}},
	}
	doMultiHdrReq := func(method, path, token string, headers map[string][]string, body any) (int, []byte) {
		rawBody, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, ts.URL+path, bytes.NewReader(rawBody))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		for k, vals := range headers {
			for _, v := range vals {
				req.Header.Add(k, v)
			}
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, out
	}
	for _, hdrs := range agentVariants {
		if c, b := doMultiHdrReq(http.MethodPost, "/api/v1/auth/session", "", hdrs, map[string]any{"token": "admin-tok"}); c != http.StatusForbidden {
			t.Fatalf("expected 403 for agent creating cookie session with %v, got %d: %s", hdrs, c, string(b))
		}
		if c, b := doMultiHdrReq(http.MethodPost, "/api/v1/proposals/"+pr.ID+"/approve", "admin-tok", hdrs, map[string]any{"expected_sha256": pr.BlobSHA256}); c != http.StatusForbidden {
			t.Fatalf("expected 403 for agent approve proposal with %v, got %d: %s", hdrs, c, string(b))
		}
		if c, b := doMultiHdrReq(http.MethodPost, "/api/v1/proposals/"+pr.ID+"/reject", "admin-tok", hdrs, map[string]any{"expected_sha256": pr.BlobSHA256, "reason": "no"}); c != http.StatusForbidden {
			t.Fatalf("expected 403 for agent reject proposal with %v, got %d: %s", hdrs, c, string(b))
		}
		if c, b := doMultiHdrReq(http.MethodPost, "/api/v1/specs/"+sp.Slug+"/approve", "admin-tok", hdrs, map[string]any{"expected_sha256": sp.CurrentSHA256, "expected_revision": sp.Revision}); c != http.StatusForbidden {
			t.Fatalf("expected 403 for agent approve spec with %v, got %d: %s", hdrs, c, string(b))
		}
	}

	// 3. Человеческое предложение (без агентских заголовков) сохраняет author_kind=human и пустой author_agent.
	code, raw = doReq(http.MethodPost, "/api/v1/proposals", "dev1-tok", nil, map[string]any{
		"kind":  "note",
		"title": "Заметка человека",
		"body":  "Без агентских заголовков.",
	})
	if code != http.StatusOK {
		t.Fatalf("create human proposal failed %d: %s", code, string(raw))
	}
	var humanPr store.ProposalRecord
	_ = json.Unmarshal(raw, &humanPr)
	if humanPr.AuthorKind != contracts.ExecutorHuman || humanPr.AuthorAgent != "" {
		t.Fatalf("expected human proposal author_kind=human and empty author_agent, got %+v", humanPr)
	}

	// 4. MCP sdd_propose_note всегда фиксирует author_kind=agent (mcp или X-Agent-Kind) и пишет proposal.created в audit_events.
	callMCPPropose := func(hdrs map[string]string, title string) string {
		rpcBody, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params": map[string]any{
				"name": "sdd_propose_note",
				"arguments": map[string]any{
					"kind":  "note",
					"title": title,
					"body":  "MCP proposal body for " + title,
				},
			},
		})
		mReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", bytes.NewReader(rpcBody))
		mReq.Header.Set("Authorization", "Bearer dev1-tok")
		mReq.Header.Set("Content-Type", "application/json")
		mReq.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range hdrs {
			mReq.Header.Set(k, v)
		}
		mResp, err := http.DefaultClient.Do(mReq)
		if err != nil {
			t.Fatalf("POST /mcp: %v", err)
		}
		mOut, _ := io.ReadAll(mResp.Body)
		mResp.Body.Close()
		if mResp.StatusCode != http.StatusOK {
			t.Fatalf("POST /mcp status=%d body=%s", mResp.StatusCode, string(mOut))
		}
		return string(mOut)
	}
	_ = callMCPPropose(map[string]string{HeaderExecutorKind: "human"}, "MCP Default Note")
	_ = callMCPPropose(map[string]string{HeaderAgentKind: "codex", HeaderAgentSession: "sess-mcp-1"}, "MCP Codex Note")

	props, err := repo.ListProposals(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	foundMCPDefault, foundMCPCodex := false, false
	for _, item := range props {
		if item.Title == "MCP Default Note" && item.AuthorKind == contracts.ExecutorAgent && item.AuthorAgent == "mcp" {
			foundMCPDefault = true
		}
		if item.Title == "MCP Codex Note" && item.AuthorKind == contracts.ExecutorAgent && item.AuthorAgent == "codex" {
			foundMCPCodex = true
		}
	}
	if !foundMCPDefault || !foundMCPCodex {
		t.Fatalf("expected MCP proposals with author_kind=agent (mcp and codex), got %+v", props)
	}
	audits, _ := repo.ListAuditEvents(ctx, store.AuditFilter{ViewerIsAdmin: true, Limit: 50})
	foundMCPAudit := false
	for _, ev := range audits {
		if ev.HookEvent == "proposal.created" && ev.AgentKind == "codex" && ev.SessionID == "sess-mcp-1" {
			foundMCPAudit = true
		}
	}
	if !foundMCPAudit {
		t.Fatalf("expected MCP proposal.created audit with agent_kind=codex, session_id=sess-mcp-1, got %+v", audits)
	}

	// 5. Человек-администратор без агентских заголовков успешно утверждает proposal и spec (а также cookie + CSRF со спуфингом заголовков).
	if c, b := doReq(http.MethodPost, "/api/v1/proposals/"+pr.ID+"/approve", "admin-tok", nil, map[string]any{"expected_sha256": pr.BlobSHA256}); c != http.StatusOK {
		t.Fatalf("expected human admin approve proposal 200, got %d: %s", c, string(b))
	}
	if c, b := doReq(http.MethodPost, "/api/v1/specs/"+sp.Slug+"/approve", "admin-tok", nil, map[string]any{"expected_sha256": sp.CurrentSHA256, "expected_revision": sp.Revision}); c != http.StatusOK {
		t.Fatalf("expected human admin approve spec 200, got %d: %s", c, string(b))
	}
	adminCookie2, adminCSRF2 := loginCookieSession(t, ts.URL, "admin-tok")
	rejBody, _ := json.Marshal(map[string]any{"expected_sha256": humanPr.BlobSHA256, "reason": "duplicate"})
	rejReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+humanPr.ID+"/reject", bytes.NewReader(rejBody))
	rejReq.Header.Set("Content-Type", "application/json")
	rejReq.Header.Set("X-CSRF-Token", adminCSRF2)
	rejReq.Header.Set(HeaderExecutorKind, "agent")
	rejReq.AddCookie(adminCookie2)
	rejResp, err := http.DefaultClient.Do(rejReq)
	if err != nil {
		t.Fatal(err)
	}
	rejResp.Body.Close()
	if rejResp.StatusCode != http.StatusOK {
		t.Fatalf("expected cookie admin reject 200 even with spoofed agent header, got %d", rejResp.StatusCode)
	}
}
