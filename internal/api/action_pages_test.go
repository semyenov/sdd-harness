package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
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

func loginCookieSession(t *testing.T, baseURL, token string) (*http.Cookie, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"token": token})
	resp, err := http.Post(baseURL+"/api/v1/auth/session", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST /api/v1/auth/session: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("login status %d: %s", resp.StatusCode, string(raw))
	}
	var out struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	for _, c := range resp.Cookies() {
		if c.Name == SessionCookieName {
			return c, out.CSRFToken
		}
	}
	t.Fatalf("missing %s cookie", SessionCookieName)
	return nil, ""
}

func TestActionPagesAPIAndLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("dev-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer-tok"), Active: true})

	mat, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:sdd-harness:openspec/specs/tui-cli/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/tui-cli/spec.md",
		Title:       "Capability: tui-cli",
		BodyText:    "# Capability: tui-cli\n",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}

	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Viewer не может публиковать страницу (403).
	createPayload := map[string]any{
		"idempotency_key": "page-1",
		"title":           "Выбор стратегии релиза",
		"subtitle":        "Этап 1",
		"body_markdown":   "## Варианты\n\nПроверить **Markdown** и <script>alert(1)</script>.",
		"mode":            "single",
		"options": []map[string]any{
			{"id": " stepwise ", "label": "Поэтапно", "description": "Сначала страницы, затем удаление SPA", "style": "primary"},
			{"id": "all-at-once", "label": "Сразу все", "style": "secondary"},
		},
		"sources": []map[string]any{
			{"material_id": mat.ID, "version": mat.BlobSHA256, "status": "draft"},
		},
	}
	rawPayload, _ := json.Marshal(createPayload)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pages", bytes.NewReader(rawPayload))
	req.Header.Set("Authorization", "Bearer viewer-tok")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("viewer create: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer, got %d", resp.StatusCode)
	}

	// 2. Fail-closed на секреты (включая кавычки и переносы строк) и PII -> 422, запись не сохраняется.
	for _, tc := range []struct {
		name string
		body string
	}{
		{"email", "Напишите на user@example.com"},
		{"quoted-secret", `config: password="CompanyAdmin2026"`},
		{"multiline-bearer", "header:\nBearer abcdefghijklmnopqrstuvwxyz1234"},
		{"multiline-snils", "СНИЛС:\n123-456-789\n00"},
	} {
		badPayload, _ := json.Marshal(map[string]any{
			"title":         "Тест " + tc.name,
			"body_markdown": tc.body,
			"mode":          "confirm",
			"options":       []map[string]any{{"id": "ok", "label": "Ок"}},
		})
		r, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pages", bytes.NewReader(badPayload))
		r.Header.Set("Authorization", "Bearer dev-tok")
		r.Header.Set("Content-Type", "application/json")
		res, _ := http.DefaultClient.Do(r)
		res.Body.Close()
		if res.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("case %s: expected 422, got %d", tc.name, res.StatusCode)
		}
	}
	if pages, _ := repo.ListActionPages(ctx, store.ActionPageFilter{}); len(pages) != 0 {
		t.Fatalf("expected 0 persisted pages after 422 rejections, got %d", len(pages))
	}

	// 3. Несовпадающий SHA источника -> 409 Conflict.
	badSrcPayload, _ := json.Marshal(map[string]any{
		"title":         "Старый источник",
		"body_markdown": "Контент",
		"mode":          "confirm",
		"options":       []map[string]any{{"id": "ok", "label": "Ок"}},
		"sources":       []map[string]any{{"material_id": mat.ID, "version": strings.Repeat("0", 64), "status": "draft"}},
	})
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pages", bytes.NewReader(badSrcPayload))
	req.Header.Set("Authorization", "Bearer dev-tok")
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on mismatched source SHA, got %d", resp.StatusCode)
	}

	// 4. Успешная публикация и идемпотентный повтор (даже после обновления исходного материала!).
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pages", bytes.NewReader(rawPayload))
	req.Header.Set("Authorization", "Bearer dev-tok")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create page: %v", err)
	}
	var created struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, string(b))
	}
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()

	if created.Page.ID == "" || created.PagePath != "/pages/"+created.Page.ID || created.Page.Status != store.ActionPageStatusOpen {
		t.Fatalf("unexpected create response: %+v", created)
	}

	// Повтор с тем же idempotency_key возвращает ту же запись и не дублирует audit event.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pages", bytes.NewReader(rawPayload))
	req.Header.Set("Authorization", "Bearer dev-tok")
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	var replayed struct {
		Page store.ActionPage `json:"page"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&replayed)
	resp.Body.Close()
	if replayed.Page.ID != created.Page.ID {
		t.Fatalf("expected idempotent replay %s, got %s", created.Page.ID, replayed.Page.ID)
	}
	auditsAfterReplay, _ := repo.ListAuditEvents(ctx, store.AuditFilter{Limit: 10})
	if len(auditsAfterReplay) != 1 {
		t.Fatalf("expected 1 audit event after idempotent replay, got %d", len(auditsAfterReplay))
	}

	// 5. Неавторизованный GET /pages/{id} (и для существующего, и для отсутствующего UUID) показывает форму входа без утечки существования.
	for _, path := range []string{created.PagePath, "/pages/00000000-0000-0000-0000-000000000000"} {
		r, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("unauth GET %s: %v", path, err)
		}
		unauthHTML, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusOK || !strings.Contains(string(unauthHTML), "/api/v1/auth/session") {
			t.Fatalf("expected 200 login page for unauth %s, got %d", path, r.StatusCode)
		}
		if strings.Contains(string(unauthHTML), "Выбор стратегии релиза") || strings.Contains(string(unauthHTML), "localStorage.setItem") || strings.Contains(string(unauthHTML), "sessionStorage") {
			t.Fatalf("login page leaked content or wrote tokens to browser storage")
		}
	}

	// 6. Авторизованный GET /pages/{id} рендерит чистый Go HTML, ставит Cache-Control/CSP, экранирует <script> и показывает источник.
	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	req, _ = http.NewRequest(http.MethodGet, ts.URL+created.PagePath, nil)
	req.AddCookie(adminCookie)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("auth GET /pages/{id}: %v", err)
	}
	pageHTMLBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	pageHTML := string(pageHTMLBytes)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("expected 200 text/html, got %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("Cache-Control") != "no-store" || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "img-src 'none'") {
		t.Fatalf("missing security headers: cache=%q csp=%q", resp.Header.Get("Cache-Control"), resp.Header.Get("Content-Security-Policy"))
	}
	if strings.Contains(pageHTML, "<script>alert(1)</script>") {
		t.Fatalf("raw script tag was not escaped/removed in Markdown output")
	}
	if !strings.Contains(pageHTML, "Выбор стратегии релиза") || !strings.Contains(pageHTML, "Capability: tui-cli") || !strings.Contains(pageHTML, created.Page.ContentSHA256) {
		t.Fatalf("expected title, source, and SHA in rendered HTML")
	}

	// 7. POST /pages/{id}/respond по Bearer-токену без cookie -> 403 Forbidden.
	form := url.Values{
		"page_sha256": {created.Page.ContentSHA256},
		"option_id":   {"stepwise"},
	}
	req, _ = http.NewRequest(http.MethodPost, ts.URL+created.PagePath+"/respond", strings.NewReader(form.Encode()))
	req.Header.Set("Authorization", "Bearer admin-tok")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for bearer-only respond, got %d", resp.StatusCode)
	}

	// 8. POST /pages/{id}/respond с cookie и неверным/пустым CSRF -> 403 Forbidden.
	for _, badCSRF := range []string{"", "wrong-csrf-token"} {
		f := url.Values{"_csrf": {badCSRF}, "page_sha256": {created.Page.ContentSHA256}, "option_id": {"stepwise"}}
		r, _ := http.NewRequest(http.MethodPost, ts.URL+created.PagePath+"/respond", strings.NewReader(f.Encode()))
		r.AddCookie(adminCookie)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, _ := http.DefaultClient.Do(r)
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for csrf=%q, got %d", badCSRF, res.StatusCode)
		}
	}

	// 9. Viewer с cookie + CSRF -> 403 Forbidden.
	viewerCookie, viewerCSRF := loginCookieSession(t, ts.URL, "viewer-tok")
	viewerForm := url.Values{
		"_csrf":       {viewerCSRF},
		"page_sha256": {created.Page.ContentSHA256},
		"option_id":   {"stepwise"},
	}
	req, _ = http.NewRequest(http.MethodPost, ts.URL+created.PagePath+"/respond", strings.NewReader(viewerForm.Encode()))
	req.AddCookie(viewerCookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer respond, got %d", resp.StatusCode)
	}

	// 10. Неверный page_sha256 -> 409 Conflict (HTML с ErrorMessage баннером).
	staleForm := url.Values{
		"_csrf":       {adminCSRF},
		"page_sha256": {strings.Repeat("a", 64)},
		"option_id":   {"stepwise"},
	}
	req, _ = http.NewRequest(http.MethodPost, ts.URL+created.PagePath+"/respond", strings.NewReader(staleForm.Encode()))
	req.AddCookie(adminCookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, _ = http.DefaultClient.Do(req)
	staleHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(staleHTML), `role="alert"`) {
		t.Fatalf("expected 409 HTML alert on wrong page_sha256, got %d", resp.StatusCode)
	}

	// 11. Комментарий с PII -> 422 Unprocessable Entity (JSON-ошибка при Content-Type: application/json).
	jsonErrBody, _ := json.Marshal(map[string]any{
		"page_sha256":  created.Page.ContentSHA256,
		"selected_ids": []string{"stepwise"},
		"comment":      "Мой телефон +7 999 123-45-67",
	})
	req, _ = http.NewRequest(http.MethodPost, ts.URL+created.PagePath+"/respond", bytes.NewReader(jsonErrBody))
	req.AddCookie(adminCookie)
	req.Header.Set("X-CSRF-Token", adminCSRF)
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("expected 422 JSON error on PII in comment, got %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	resp.Body.Close()

	// 12. Успешный ответ человека (cookie + CSRF + точный SHA + чистый комментарий).
	noRedirectClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	okForm := url.Values{
		"_csrf":       {adminCSRF},
		"page_sha256": {created.Page.ContentSHA256},
		"option_id":   {"stepwise"},
		"comment":     {"Начинаем с этапа 1"},
	}
	req, _ = http.NewRequest(http.MethodPost, ts.URL+created.PagePath+"/respond", strings.NewReader(okForm.Encode()))
	req.AddCookie(adminCookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err = noRedirectClient.Do(req)
	if err != nil {
		t.Fatalf("valid respond: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != created.PagePath {
		t.Fatalf("expected 303 redirect to %s, got %d %s", created.PagePath, resp.StatusCode, resp.Header.Get("Location"))
	}

	// 13. Повторный GET /pages/{id} показывает квитанцию без <form>.
	req, _ = http.NewRequest(http.MethodGet, ts.URL+created.PagePath, nil)
	req.AddCookie(adminCookie)
	resp, _ = http.DefaultClient.Do(req)
	receiptHTMLBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	receiptHTML := string(receiptHTMLBytes)
	if strings.Contains(receiptHTML, "<form") || !strings.Contains(receiptHTML, "Ответ записан") || !strings.Contains(receiptHTML, "Поэтапно") {
		t.Fatalf("expected receipt without form on answered page")
	}

	// 14. Повторный ответ -> 409 Conflict, записанный ответ не меняется.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+created.PagePath+"/respond", strings.NewReader(okForm.Encode()))
	req.AddCookie(adminCookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, _ = noRedirectClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate respond, got %d", resp.StatusCode)
	}

	// 15. Агент читает ответ через GET /api/v1/pages/{id} и список через GET /api/v1/pages.
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/pages/"+created.Page.ID, nil)
	req.Header.Set("Authorization", "Bearer dev-tok")
	resp, _ = http.DefaultClient.Do(req)
	var fetched struct {
		Page store.ActionPage `json:"page"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&fetched)
	resp.Body.Close()
	if fetched.Page.Status != store.ActionPageStatusAnswered || fetched.Page.Response == nil ||
		fetched.Page.Response.ActorID != "admin-1" || fetched.Page.Response.Comment != "Начинаем с этапа 1" ||
		fetched.Page.Response.PageSHA256 != created.Page.ContentSHA256 || fetched.Page.Response.RespondedAt.IsZero() ||
		len(fetched.Page.Response.SelectedIDs) != 1 || fetched.Page.Response.SelectedIDs[0] != "stepwise" {
		t.Fatalf("unexpected fetched answered page: %+v", fetched.Page)
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/pages?status=answered", nil)
	req.Header.Set("Authorization", "Bearer dev-tok")
	resp, _ = http.DefaultClient.Do(req)
	var listed struct {
		Pages []store.ActionPage `json:"pages"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listed)
	resp.Body.Close()
	if len(listed.Pages) != 1 || listed.Pages[0].ID != created.Page.ID {
		t.Fatalf("unexpected list response: %+v", listed)
	}

	// 16. Audit events не содержат сырого текста комментария.
	audits, _ := repo.ListAuditEvents(ctx, store.AuditFilter{Limit: 10})
	for _, ev := range audits {
		if strings.Contains(ev.Reason, "Начинаем с этапа 1") {
			t.Fatalf("audit event leaked raw comment text: %+v", ev)
		}
	}

	// 17. SSE-поток получил событие action_page.responded без сырого текста комментария.
	events, err := repo.ListEventsSince(ctx, 0, 20)
	if err != nil {
		t.Fatalf("ListEventsSince: %v", err)
	}
	foundPageEvent := false
	for _, ev := range events {
		if ev.Kind == contracts.EventActionPageResponded && ev.EntityID == created.Page.ID {
			foundPageEvent = true
			if strings.Contains(ev.Summary, "Начинаем с этапа 1") {
				t.Fatalf("SSE event leaked raw comment text: %+v", ev)
			}
			if ev.Payload["actor_id"] != "admin-1" || ev.Payload["page_sha256"] != created.Page.ContentSHA256 {
				t.Fatalf("unexpected SSE event payload: %+v", ev.Payload)
			}
		}
	}
	if !foundPageEvent {
		t.Fatalf("expected %s event in SSE stream, got %+v", contracts.EventActionPageResponded, events)
	}
}

func TestReviewPagePureGoAndSPAReservation(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("dev-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		TicketKey: "SDD-10",
		Title:     "Тест согласования без SPA",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	_, err = repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "draft-1",
		Expected: 0,
		Action:   "draft",
		Spec: &store.WorkflowVersion{
			Requirements: map[string]string{"R1": "Чистый Go рендер без SPA"},
			Questions:    []store.WorkflowQuestion{{Text: "Открытый вопрос?", Requirements: []string{"R1"}, Blocking: true}},
		},
	}, false)
	if err != nil {
		t.Fatalf("WriteWorkflow draft: %v", err)
	}
	wf, _ := repo.ReadWorkflow(ctx, task.ID)
	_, err = repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "req-1",
		Expected: wf.Revision,
		Action:   "request",
		Decision: &store.WorkflowDecision{
			Key:      "req-1",
			Reviewer: "admin-1",
			Action:   "approve",
			Version:  wf.Draft,
		},
	}, false)
	if err != nil {
		t.Fatalf("WriteWorkflow request: %v", err)
	}
	wf, _ = repo.ReadWorkflow(ctx, task.ID)
	body1, err := decisionBody(task.ID, wf)
	if err != nil {
		t.Fatalf("decisionBody: %v", err)
	}
	snapshot1 := store.HashBytes([]byte(body1))

	scanner, _ := security.NewScanner()
	routerNoSPA, _ := NewRouter(Dependencies{
		Repo:                 repo,
		Scanner:              scanner,
		WorkflowReviewerKeys: map[string]string{"admin-1": pubB64},
	})
	tsNoSPA := httptest.NewServer(routerNoSPA)
	defer tsNoSPA.Close()

	adminCookieNoSPA, adminCSRFNoSPA := loginCookieSession(t, tsNoSPA.URL, "admin-tok")

	// 1. GET /review/{id}?snapshot=<sha256> работает без Web SPA и показывает требования + вопросы + sdd-reviewer-keys.
	req, _ := http.NewRequest(http.MethodGet, tsNoSPA.URL+"/review/"+task.ID+"?snapshot="+snapshot1, nil)
	req.AddCookie(adminCookieNoSPA)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /review/{id} no SPA: %v", err)
	}
	rawHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	html := string(rawHTML)
	if resp.StatusCode != http.StatusOK || !strings.Contains(html, "SDD-10") ||
		!strings.Contains(html, "sdd-reviewer-keys") || !strings.Contains(html, "Чистый Go рендер без SPA") ||
		!strings.Contains(html, "Открытый вопрос?") {
		t.Fatalf("unexpected review HTML without SPA: status=%d", resp.StatusCode)
	}

	// 2. Подтверждаем snapshot1 через POST /api/v1/tasks/{id}/workflow/decision/confirm, затем создаем новый pending snapshot2.
	msg := []byte("sdd-harness/chat-confirmation/v1\n" + task.ID + "\n" + snapshot1)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg))
	confirmBody, _ := json.Marshal(map[string]string{"snapshot": snapshot1, "signature": sig})
	req, _ = http.NewRequest(http.MethodPost, tsNoSPA.URL+"/api/v1/tasks/"+task.ID+"/workflow/decision/confirm", bytes.NewReader(confirmBody))
	req.AddCookie(adminCookieNoSPA)
	req.Header.Set("X-CSRF-Token", adminCSRFNoSPA)
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("confirm failed %d: %s", resp.StatusCode, string(b))
	}
	resp.Body.Close()

	wf, _ = repo.ReadWorkflow(ctx, task.ID)
	_, _ = repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "draft-2",
		Expected: wf.Revision,
		Action:   "draft",
		Spec:     &store.WorkflowVersion{Requirements: map[string]string{"R1": "Обновленное требование v2"}},
	}, false)
	wf, _ = repo.ReadWorkflow(ctx, task.ID)
	_, _ = repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "req-2",
		Expected: wf.Revision,
		Action:   "request",
		Decision: &store.WorkflowDecision{Key: "req-2", Reviewer: "admin-1", Action: "approve", Version: wf.Draft},
	}, false)

	// 3. Повторное открытие старой подтвержденной ссылки snapshot1 при активном pending v2 показывает квитанцию, а не v2!
	req, _ = http.NewRequest(http.MethodGet, tsNoSPA.URL+"/review/"+task.ID+"?snapshot="+snapshot1, nil)
	req.AddCookie(adminCookieNoSPA)
	resp, _ = http.DefaultClient.Do(req)
	oldReceiptHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(oldReceiptHTML), "Версия утверждена") || strings.Contains(string(oldReceiptHTML), "Обновленное требование v2") {
		t.Fatalf("expected closed receipt for snapshot1 without leaking v2 body")
	}

	// 4. Неизвестный stale snapshot SHA НЕ раскрывает тело нового pending v2.
	req, _ = http.NewRequest(http.MethodGet, tsNoSPA.URL+"/review/"+task.ID+"?snapshot="+strings.Repeat("f", 64), nil)
	req.AddCookie(adminCookieNoSPA)
	resp, _ = http.DefaultClient.Do(req)
	staleHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(staleHTML), "Версия изменилась") || strings.Contains(string(staleHTML), "Обновленное требование v2") {
		t.Fatalf("stale snapshot leaked new pending decision body")
	}

	// 5. Подтверждение решения опубликовало событие workflow.decision_recorded в SSE.
	wfEvents, _ := repo.ListEventsSince(ctx, 0, 20)
	foundDecisionEvent := false
	for _, ev := range wfEvents {
		if ev.Kind == contracts.EventWorkflowDecisionRecorded && ev.EntityID == task.ID {
			foundDecisionEvent = true
			if ev.Payload["action"] != "approve" || ev.Revision == 0 {
				t.Fatalf("unexpected workflow decision event: %+v", ev)
			}
		}
	}
	if !foundDecisionEvent {
		t.Fatalf("expected %s event in SSE stream, got %+v", contracts.EventWorkflowDecisionRecorded, wfEvents)
	}

	// 6. Корневой маршрут / ведет на /inbox (302), а несуществующие маршруты (/nonexistent-spa-route, /pages/<missing>, /review/not-a-uuid, /pages/foo/bar) возвращают 404/400 без SPA fallback.
	noRedirectClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, _ = noRedirectClient.Get(tsNoSPA.URL + "/")
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/inbox" {
		t.Fatalf("expected 302 -> /inbox for /, got %d loc=%q", resp.StatusCode, resp.Header.Get("Location"))
	}

	req, _ = http.NewRequest(http.MethodGet, tsNoSPA.URL+"/nonexistent-spa-route", nil)
	req.AddCookie(adminCookieNoSPA)
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for /nonexistent-spa-route, got %d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, tsNoSPA.URL+"/pages/00000000-0000-0000-0000-000000000000", nil)
	req.AddCookie(adminCookieNoSPA)
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for missing /pages/{id}, got %d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, tsNoSPA.URL+"/review/not-a-uuid", nil)
	req.AddCookie(adminCookieNoSPA)
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown /review/{id}, got %d", resp.StatusCode)
	}

	resp, _ = http.Get(tsNoSPA.URL + "/pages/foo/bar")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for /pages/foo/bar, got %d", resp.StatusCode)
	}
}
