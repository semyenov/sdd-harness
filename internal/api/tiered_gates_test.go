package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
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

func TestTieredGatesInboxPriorityL1QuickRespondL3ConfirmAndAnnotations(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin 1", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
		WorkflowReviewerKeys: map[string]string{
			"admin-1": base64.StdEncoding.EncodeToString(pub),
		},
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Wave 3 API", TicketKey: "SDD-30", CreatedBy: "dev-1", AssigneeActorID: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	taskQ, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Wave 3 Thread", TicketKey: "SDD-31", CreatedBy: "dev-1", AssigneeActorID: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}

	doJSON := func(method, path, token string, body any) (int, []byte) {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, ts.URL+path, r)
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, out
	}

	// 1. Создаем L3 через HTTP POST /api/v1/pages, затем L2 (default) и L1, и проверяем GET /api/v1/pages?gate_level=L3.
	code, raw := doJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", map[string]any{
		"task_id":            task.ID,
		"recipient_actor_id": "admin-1",
		"gate_level":         "L3",
		"requirement_ref":    "R3",
		"title":              "Break-glass L3",
		"body_markdown":      "Critical change",
		"mode":               "single",
		"options":            []map[string]string{{"id": "A", "label": "Approve L3"}},
	})
	if code != http.StatusOK {
		t.Fatalf("POST /api/v1/pages L3 failed %d: %s", code, string(raw))
	}
	var pL3Resp struct {
		Page store.ActionPage `json:"page"`
	}
	_ = json.Unmarshal(raw, &pL3Resp)
	pL3 := pL3Resp.Page
	if pL3.GateLevel != store.GateLevelL3 {
		t.Fatalf("expected L3 gate_level, got %+v", pL3)
	}

	pL2, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID: task.ID, CreatedBy: "dev-1", RecipientActorID: "admin-1", RequirementRef: "R2",
		Title: "Checkpoint L2", BodyMarkdown: "Standard plan", Mode: store.ActionPageModeSingle,
		Options: []store.ActionPageOption{{ID: "A", Label: "Approve L2"}}, AllowComment: true,
		CreatedAt: time.Now().UTC().Add(-5 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	pL1, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID: task.ID, CreatedBy: "dev-1", RecipientActorID: "admin-1", GateLevel: store.GateLevelL1, RequirementRef: "R1",
		Title: "Clarify L1", BodyMarkdown: "Quick pick", Mode: store.ActionPageModeSingle,
		Options: []store.ActionPageOption{{ID: "yes", Label: "Да"}, {ID: "no", Label: "Нет"}}, AllowComment: true,
		CreatedAt: time.Now().UTC().Add(1 * time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	pNoComment, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID: task.ID, CreatedBy: "dev-1", RecipientActorID: "admin-1", GateLevel: store.GateLevelL2, RequirementRef: "R9",
		Title: "No comment page", BodyMarkdown: "Strict pick", Mode: store.ActionPageModeSingle,
		Options: []store.ActionPageOption{{ID: "A", Label: "OK"}}, AllowComment: false,
	})
	if err != nil {
		t.Fatal(err)
	}

	code, raw = doJSON(http.MethodGet, "/api/v1/pages?gate_level=L3", "admin-tok", nil)
	if code != http.StatusOK || !strings.Contains(string(raw), pL3.ID) || strings.Contains(string(raw), pL1.ID) {
		t.Fatalf("GET /api/v1/pages?gate_level=L3 failed: %d %s", code, string(raw))
	}

	// 1b. В taskQ отправляем вопрос команде, а ПОСЛЕ него status_note (L0) -> вопрос НЕ должен пропадать из scope=mine!
	if c, b := doJSON(http.MethodPost, "/api/v1/tasks/"+taskQ.ID+"/messages", "dev1-tok", map[string]any{
		"kind":          "question",
		"body_markdown": "Открытый вопрос команде",
	}); c != http.StatusOK {
		t.Fatalf("post question failed %d: %s", c, string(b))
	}
	evBefore, _ := repo.ListEventsSince(ctx, 0, 100)
	code, raw = doJSON(http.MethodPost, "/api/v1/tasks/"+taskQ.ID+"/messages", "dev1-tok", map[string]any{
		"kind":          "status_note",
		"body_markdown": "L0: main продвинулся на коммит abc123",
	})
	if code != http.StatusOK {
		t.Fatalf("status_note failed %d: %s", code, string(raw))
	}
	evAfter, _ := repo.ListEventsSince(ctx, 0, 100)
	if len(evAfter) != len(evBefore) {
		t.Fatalf("status_note should not emit waking SSE event, before=%d after=%d", len(evBefore), len(evAfter))
	}

	// 1c. Проверяем, что 22 агентских status_note не исчерпывают квоту DefaultAgentMailHourlyQuota (20/час).
	for i := range 22 {
		if _, _, qErr := repo.PostTaskMessage(ctx, store.TaskMessage{
			TaskID:        task.ID,
			AuthorActorID: "dev-1",
			AuthorKind:    store.TaskMessageAuthorAgent,
			Kind:          store.TaskMessageKindStatusNote,
			BodyMarkdown:  fmt.Sprintf("L0 fan-out %d", i),
		}, nil); qErr != nil {
			t.Fatalf("status_note #%d should be exempt from hourly agent mail quota: %v", i, qErr)
		}
	}

	// 2. GET /api/v1/inbox?scope=mine возвращает L3 -> L2 -> L1 (и открытый вопрос taskQ НЕ скрыт более новым status_note!).
	code, raw = doJSON(http.MethodGet, "/api/v1/inbox?scope=mine", "admin-tok", nil)
	if code != http.StatusOK {
		t.Fatalf("GET inbox failed %d: %s", code, string(raw))
	}
	var inboxResp struct {
		Items []InboxItem `json:"items"`
	}
	if err := json.Unmarshal(raw, &inboxResp); err != nil {
		t.Fatal(err)
	}
	if len(inboxResp.Items) != 5 {
		t.Fatalf("expected 5 items in mine (L3, 2xL2, L1, question thread), got %d: %+v", len(inboxResp.Items), inboxResp.Items)
	}
	if inboxResp.Items[0].ID != pL3.ID || inboxResp.Items[0].GateLevel != "L3" {
		t.Fatalf("expected L3 first, got %+v", inboxResp.Items[0])
	}
	if inboxResp.Items[1].GateLevel != "L2" || inboxResp.Items[2].GateLevel != "L2" {
		t.Fatalf("expected L2 next, got %+v %+v", inboxResp.Items[1], inboxResp.Items[2])
	}
	foundQThread := false
	for _, it := range inboxResp.Items {
		if it.ItemType == "thread" && it.TaskID == taskQ.ID && it.GateLevel == "L1" {
			foundQThread = true
		}
	}
	if !foundQThread {
		t.Fatalf("newer L0 status_note hid unanswered question in scope=mine: %+v", inboxResp.Items)
	}

	// Фильтр ?gate=L3 возвращает только L3, а ?gate=L0 (даже на дефолтном scope=mine!) возвращает L0 status_note!
	code, raw = doJSON(http.MethodGet, "/api/v1/inbox?scope=mine&gate=L3", "admin-tok", nil)
	if code != http.StatusOK || !strings.Contains(string(raw), pL3.ID) || strings.Contains(string(raw), pL1.ID) {
		t.Fatalf("gate=L3 filter failed: %d %s", code, string(raw))
	}
	code, raw = doJSON(http.MethodGet, "/api/v1/inbox?gate=L0", "admin-tok", nil)
	if code != http.StatusOK || !strings.Contains(string(raw), "status_note") {
		t.Fatalf("default-scope gate=L0 filter failed: %d %s", code, string(raw))
	}

	// 3. HTML /inbox показывает русские бейджи и 1-клик форму для L1 (но НЕ для L3!).
	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/inbox?scope=mine", nil)
	req.AddCookie(adminCookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	inboxHTMLBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	inboxHTML := string(inboxHTMLBytes)
	for _, want := range []string{"L3 · Эскалация", "L2 · Чекпоинт", "L1 · Уточнение", `action="/pages/` + pL1.ID + `/respond"`} {
		if !strings.Contains(inboxHTML, want) {
			t.Fatalf("missing %q in /inbox HTML:\n%s", want, inboxHTML)
		}
	}
	if strings.Contains(inboxHTML, `action="/pages/`+pL3.ID+`/respond"`) {
		t.Fatalf("L3 page must NOT have 1-click inline respond form in /inbox")
	}

	// 4. Быстрый 1-клик ответ на L1 из /inbox -> 303 See Other обратно на /inbox; небезопасный return_to игнорируется.
	noRedir := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	form := url.Values{
		"_csrf":       {adminCSRF},
		"page_sha256": {pL1.ContentSHA256},
		"option_id":   {"yes"},
		"return_to":   {"/inbox?scope=mine"},
	}
	l1Req, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+pL1.ID+"/respond", strings.NewReader(form.Encode()))
	l1Req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	l1Req.AddCookie(adminCookie)
	l1Resp, err := noRedir.Do(l1Req)
	if err != nil {
		t.Fatal(err)
	}
	l1Resp.Body.Close()
	if l1Resp.StatusCode != http.StatusSeeOther || l1Resp.Header.Get("Location") != "/inbox?scope=mine" {
		t.Fatalf("expected 303 to /inbox?scope=mine, got %d loc=%q", l1Resp.StatusCode, l1Resp.Header.Get("Location"))
	}

	// 4b. HTML-форма на pL2 с annotation_* полями и небезопасным return_to=//evil.com -> редирект строго на /pages/{id} и сохранение аннотации.
	formL2 := url.Values{
		"_csrf":                      {adminCSRF},
		"page_sha256":                {pL2.ContentSHA256},
		"option_id":                  {"A"},
		"return_to":                  {"//evil.com/phish"},
		"annotation_file_path":       {"internal/api/task_mail.go"},
		"annotation_line_range":      {"100-110"},
		"annotation_requirement_ref": {"R2"},
		"annotation_comment":         {"Замечание из HTML формы"},
	}
	l2Req, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+pL2.ID+"/respond", strings.NewReader(formL2.Encode()))
	l2Req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	l2Req.AddCookie(adminCookie)
	l2Resp, err := noRedir.Do(l2Req)
	if err != nil {
		t.Fatal(err)
	}
	l2Resp.Body.Close()
	if l2Resp.StatusCode != http.StatusSeeOther || l2Resp.Header.Get("Location") != "/pages/"+pL2.ID {
		t.Fatalf("expected safe redirect to /pages/%s, got %d loc=%q", pL2.ID, l2Resp.StatusCode, l2Resp.Header.Get("Location"))
	}

	// 5. Страница с AllowComment=false отклоняет annotations[] (422).
	postRespondJSON := func(pageID string, payload map[string]any) (int, []byte) {
		b, _ := json.Marshal(payload)
		r, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+pageID+"/respond", bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json")
		r.Header.Set("X-CSRF-Token", adminCSRF)
		r.AddCookie(adminCookie)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, out
	}
	if c, _ := postRespondJSON(pNoComment.ID, map[string]any{
		"page_sha256":  pNoComment.ContentSHA256,
		"selected_ids": []string{"A"},
		"annotations":  []map[string]string{{"comment": "not allowed"}},
	}); c != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for annotations when allow_comment=false, got %d", c)
	}

	// 5b. Ответ на L3 БЕЗ confirm_l3 -> 422; небезопасные пути (POSIX/Windows/~/URI) и секреты -> 422; с confirm_l3 -> 200 OK.
	if c, _ := postRespondJSON(pL3.ID, map[string]any{
		"page_sha256":  pL3.ContentSHA256,
		"selected_ids": []string{"A"},
	}); c != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for L3 without confirm_l3, got %d", c)
	}
	for _, badPath := range []string{"/Users/secret/.env", "C:/Users/secret/.env", "~/private", "file:///etc/passwd", "../escape.go"} {
		if c, _ := postRespondJSON(pL3.ID, map[string]any{
			"page_sha256":  pL3.ContentSHA256,
			"selected_ids": []string{"A"},
			"confirm_l3":   true,
			"annotations":  []map[string]string{{"file_path": badPath, "comment": "bad path"}},
		}); c != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for unsafe file_path %q, got %d", badPath, c)
		}
	}
	if c, _ := postRespondJSON(pL3.ID, map[string]any{
		"page_sha256":  pL3.ContentSHA256,
		"selected_ids": []string{"A"},
		"confirm_l3":   true,
		"annotations":  []map[string]string{{"file_path": "internal/api/server.go", "comment": "secret token ghp_1234567890abcdef1234567890abcdef1234"}},
	}); c != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for secret in annotations[], got %d", c)
	}

	c, b := postRespondJSON(pL3.ID, map[string]any{
		"page_sha256":  pL3.ContentSHA256,
		"selected_ids": []string{"A"},
		"confirm_l3":   true,
		"annotations": []map[string]string{{
			"file_path":       "internal/api/action_pages.go",
			"line_range":      "520-540",
			"requirement_ref": "R3",
			"comment":         "Проверить валидацию L3",
		}},
	})
	if c != http.StatusOK || !strings.Contains(string(b), "Проверить валидацию L3") {
		t.Fatalf("expected 200 with annotations on L3 confirm, got %d: %s", c, string(b))
	}

	// GET /api/v1/pages/{id} возвращает сохраненные annotations[].
	getCode, getBody := doJSON(http.MethodGet, "/api/v1/pages/"+pL3.ID, "admin-tok", nil)
	if getCode != http.StatusOK || !strings.Contains(string(getBody), "Проверить валидацию L3") {
		t.Fatalf("GET /api/v1/pages/{id} missing annotations: %d %s", getCode, string(getBody))
	}

	// Проверяем, что SSE action_page.responded содержит gate_level + annotations_count БЕЗ сырого текста комментария.
	allEvs, _ := repo.ListEventsSince(ctx, 0, 100)
	foundL3SSE := false
	for _, ev := range allEvs {
		if ev.Kind == contracts.EventActionPageResponded && ev.EntityID == pL3.ID {
			foundL3SSE = true
			if ev.Payload["gate_level"] != "L3" || ev.Payload["annotations_count"] != 1 {
				t.Fatalf("unexpected SSE metadata: %+v", ev.Payload)
			}
			rawEv, _ := json.Marshal(ev.Payload)
			if strings.Contains(string(rawEv), "Проверить валидацию L3") {
				t.Fatalf("raw annotation comment leaked into SSE payload: %s", string(rawEv))
			}
		}
	}
	if !foundL3SSE {
		t.Fatalf("missing action_page.responded SSE for L3")
	}

	// Проверяем рендер annotations[] на /pages/{id} и компактную карточку чекпоинта на /tasks/{task_id}.
	hReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/pages/"+pL3.ID, nil)
	hReq.AddCookie(adminCookie)
	hResp, err := http.DefaultClient.Do(hReq)
	if err != nil {
		t.Fatal(err)
	}
	hb, _ := io.ReadAll(hResp.Body)
	hResp.Body.Close()
	if !strings.Contains(string(hb), "internal/api/action_pages.go") || !strings.Contains(string(hb), "Проверить валидацию L3") {
		t.Fatalf("expected annotation rendered on /pages/%s", pL3.ID)
	}
	tReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/tasks/"+task.ID, nil)
	tReq.AddCookie(adminCookie)
	tResp, err := http.DefaultClient.Do(tReq)
	if err != nil {
		t.Fatal(err)
	}
	tb, _ := io.ReadAll(tResp.Body)
	tResp.Body.Close()
	if !strings.Contains(string(tb), "/pages/"+pL3.ID) || !strings.Contains(string(tb), "Ответ записан") {
		t.Fatalf("expected compact answered checkpoint card on /tasks/%s", task.ID)
	}

	// 6. Workflow decision confirmation (/reviews/{id} + /workflow/decision/confirm):
	//    - v1 подпись + annotations[] -> 403 Forbidden (защита от подмены без подписи!)
	//    - секрет/плохой путь в annotations[] -> 422 Unprocessable Entity
	//    - v2 подпись (включая HashReviewAnnotations) -> 200 OK
	//    - повтор с другими annotations[] -> 409 Conflict
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key: "d1", Expected: 0, Action: "draft",
		Spec: &store.WorkflowVersion{Requirements: map[string]string{"R1": "Must support L3"}},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ := repo.ReadWorkflow(ctx, task.ID)
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key: "req1", Expected: wf.Revision, Action: "request",
		Decision: &store.WorkflowDecision{Reviewer: "admin-1", Action: "approve", Version: wf.Draft, Key: "req1"},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ = repo.ReadWorkflow(ctx, task.ID)
	preview, err := decisionBody(task.ID, wf)
	if err != nil {
		t.Fatal(err)
	}
	snap := store.HashBytes([]byte(preview))
	anns := []store.ReviewAnnotation{{
		FilePath:       "openspec/specs/action-pages/spec.md",
		RequirementRef: "R1",
		Comment:        "Подтверждено в ревью",
	}}
	sigV1 := ed25519.Sign(priv, []byte("sdd-harness/chat-confirmation/v1\n"+task.ID+"\n"+snap))
	sigV2 := ed25519.Sign(priv, []byte("sdd-harness/chat-confirmation/v2\n"+task.ID+"\n"+snap+"\n"+store.HashReviewAnnotations(anns)))

	// v1 signature with unsigned annotations -> 403!
	if c, _ := doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/workflow/decision/confirm", "admin-tok", map[string]any{
		"snapshot":    snap,
		"signature":   base64.StdEncoding.EncodeToString(sigV1),
		"annotations": anns,
	}); c != http.StatusForbidden {
		t.Fatalf("expected 403 when attaching unsigned annotations to v1 signature, got %d", c)
	}
	// Unsafe path in /workflow/decision/confirm -> 422!
	if c, _ := doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/workflow/decision/confirm", "admin-tok", map[string]any{
		"snapshot":    snap,
		"signature":   base64.StdEncoding.EncodeToString(sigV2),
		"annotations": []map[string]string{{"file_path": "/etc/passwd", "comment": "bad"}},
	}); c != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for unsafe file_path on /workflow/decision/confirm, got %d", c)
	}
	// Valid v2 signature -> 200 OK!
	c, b = doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/workflow/decision/confirm", "admin-tok", map[string]any{
		"snapshot":    snap,
		"signature":   base64.StdEncoding.EncodeToString(sigV2),
		"annotations": anns,
	})
	if c != http.StatusOK {
		t.Fatalf("v2 confirm with annotations failed %d: %s", c, string(b))
	}
	// Replay with different annotations (even signed with v2) -> 409 Conflict!
	otherAnns := []store.ReviewAnnotation{{FilePath: "other.go", Comment: "Tampered"}}
	sigV2Other := ed25519.Sign(priv, []byte("sdd-harness/chat-confirmation/v2\n"+task.ID+"\n"+snap+"\n"+store.HashReviewAnnotations(otherAnns)))
	if c, _ := doJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/workflow/decision/confirm", "admin-tok", map[string]any{
		"snapshot":    snap,
		"signature":   base64.StdEncoding.EncodeToString(sigV2Other),
		"annotations": otherAnns,
	}); c != http.StatusConflict {
		t.Fatalf("expected 409 on replay with different annotations, got %d", c)
	}

	rReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/reviews/"+task.ID+"?snapshot="+snap, nil)
	rReq.AddCookie(adminCookie)
	rResp, err := http.DefaultClient.Do(rReq)
	if err != nil {
		t.Fatal(err)
	}
	rb, _ := io.ReadAll(rResp.Body)
	rResp.Body.Close()
	if !strings.Contains(string(rb), "Подтверждено в ревью") {
		t.Fatalf("expected recorded workflow annotation on /reviews/{id} receipt")
	}
}

func TestWorkflowDecisionV2AnnotationsWithHTMLSpecialChars(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin 1", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:    repo,
		Scanner: scanner,
		WorkflowReviewerKeys: map[string]string{
			"admin-1": base64.StdEncoding.EncodeToString(pub),
		},
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Canonical hash check",
		TicketKey:       "SDD-32",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key: "d1", Expected: 0, Action: "draft",
		Spec: &store.WorkflowVersion{Requirements: map[string]string{"R1": "Must hash unescaped JSON"}},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ := repo.ReadWorkflow(ctx, task.ID)
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key: "req1", Expected: wf.Revision, Action: "request",
		Decision: &store.WorkflowDecision{Reviewer: "admin-1", Action: "approve", Version: wf.Draft, Key: "req1"},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ = repo.ReadWorkflow(ctx, task.ID)
	preview, err := decisionBody(task.ID, wf)
	if err != nil {
		t.Fatal(err)
	}
	snap := store.HashBytes([]byte(preview))

	anns := []store.ReviewAnnotation{{
		FilePath:       "internal/api/a&b.go",
		LineRange:      "10-20",
		RequirementRef: "R1&R2",
		Comment:        "a -> b && x < 10",
	}}
	// Exact output of browser JSON.stringify(payload.annotations) without HTML escaping.
	browserJSON := `[{"file_path":"internal/api/a&b.go","line_range":"10-20","requirement_ref":"R1&R2","comment":"a -> b && x < 10"}]`
	browserSHA := store.HashBytes([]byte(browserJSON))
	sigV2 := ed25519.Sign(priv, []byte("sdd-harness/chat-confirmation/v2\n"+task.ID+"\n"+snap+"\n"+browserSHA))

	postConfirm := func(payload map[string]any) (int, []byte) {
		raw, _ := json.Marshal(payload)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tasks/"+task.ID+"/workflow/decision/confirm", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer admin-tok")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	payload := map[string]any{
		"snapshot":    snap,
		"signature":   base64.StdEncoding.EncodeToString(sigV2),
		"annotations": anns,
	}
	if c, b := postConfirm(payload); c != http.StatusOK {
		t.Fatalf("expected 200 for v2 signature over unescaped browser JSON, got %d: %s", c, string(b))
	}
	// Idempotent replay with identical annotations -> 200 OK.
	if c, b := postConfirm(payload); c != http.StatusOK {
		t.Fatalf("expected 200 for idempotent replay, got %d: %s", c, string(b))
	}
	// Replay with modified annotation -> 409 Conflict.
	otherAnns := []store.ReviewAnnotation{{
		FilePath:       "internal/api/a&b.go",
		LineRange:      "10-20",
		RequirementRef: "R1&R2",
		Comment:        "a -> b && x < 11",
	}}
	otherJSON := `[{"file_path":"internal/api/a&b.go","line_range":"10-20","requirement_ref":"R1&R2","comment":"a -> b && x < 11"}]`
	otherSig := ed25519.Sign(priv, []byte("sdd-harness/chat-confirmation/v2\n"+task.ID+"\n"+snap+"\n"+store.HashBytes([]byte(otherJSON))))
	if c, b := postConfirm(map[string]any{
		"snapshot":    snap,
		"signature":   base64.StdEncoding.EncodeToString(otherSig),
		"annotations": otherAnns,
	}); c != http.StatusConflict {
		t.Fatalf("expected 409 on replay with modified annotation, got %d: %s", c, string(b))
	}
}
