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

func TestTaskMailUnifiedInboxACLStaleVersionAndGovernanceGuard(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer-tok"), Active: true})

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
		Title:           "Редизайн почты",
		TicketKey:       "SDD-4",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// Создаем v1 в workflow.
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "v1",
		Expected: 0,
		Action:   "draft",
		Version:  "v1",
		Spec:     &store.WorkflowVersion{Requirements: map[string]string{"R3": "Старая формулировка R3"}},
	}, false); err != nil {
		t.Fatalf("WriteWorkflow v1: %v", err)
	}

	doAuthJSON := func(method, path, token string, body any) (int, []byte) {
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
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, out
	}

	// 1. Настраиваем MAINTAINERS (capability -> admin-1) и проверяем резолвер.
	if code, raw := doAuthJSON(http.MethodPut, "/api/v1/maintainers/tui-cli", "admin-tok", map[string]string{"reviewer_actor_id": "admin-1"}); code != http.StatusOK {
		t.Fatalf("PUT maintainer failed %d: %s", code, string(raw))
	}
	if code, raw := doAuthJSON(http.MethodGet, "/api/v1/maintainers/resolve?capability=tui-cli", "dev1-tok", nil); code != http.StatusOK || !strings.Contains(string(raw), `"reviewer_actor_id":"admin-1"`) {
		t.Fatalf("GET resolve maintainer failed %d: %s", code, string(raw))
	}

	// 2. Агент dev-1 задает вопрос по R3/v1 с автоподбором адресата по capability=tui-cli и audience=restricted.
	code, raw := doAuthJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", "dev1-tok", map[string]any{
		"idempotency_key": "q-r3-v1",
		"capability":      "tui-cli",
		"audience":        "restricted",
		"kind":            "question",
		"requirement_ref": "R3",
		"version_ref":     "v1",
		"body_markdown":   "Нужно ли проверять R3 для <script>alert(1)</script>?",
	})
	if code != http.StatusOK {
		t.Fatalf("POST task message failed %d: %s", code, string(raw))
	}
	var postResp struct {
		Message TaskMessageDTO `json:"message"`
	}
	if err := json.Unmarshal(raw, &postResp); err != nil {
		t.Fatal(err)
	}
	if postResp.Message.RecipientActorID != "admin-1" || postResp.Message.Audience != store.AudienceRestricted || !postResp.Message.UntrustedContent {
		t.Fatalf("unexpected posted message: %+v", postResp.Message)
	}

	// Появляется версия v2 и ожидающее формальное решение approve.
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "v2",
		Expected: 1,
		Action:   "draft",
		Version:  "v2",
		Spec:     &store.WorkflowVersion{Requirements: map[string]string{"R3": "Обновленная формулировка R3"}},
	}, false); err != nil {
		t.Fatalf("WriteWorkflow v2: %v", err)
	}
	wfV2, err := repo.ReadWorkflow(ctx, task.ID)
	if err != nil || wfV2.Draft == "" {
		t.Fatalf("ReadWorkflow v2: %+v err=%v", wfV2, err)
	}
	v2ID := wfV2.Draft
	if _, err := repo.WriteWorkflow(ctx, task.ID, "admin-1", store.WorkflowCommand{
		Key:      "req-approve",
		Expected: 2,
		Action:   "request",
		Decision: &store.WorkflowDecision{
			Action:   "approve",
			Version:  v2ID,
			Reviewer: "admin-1",
			Key:      "req-approve",
		},
	}, false); err != nil {
		t.Fatalf("WriteWorkflow request_approve: %v", err)
	}

	// 3. Человек admin-1 отвечает в тред с тем же ключом идемпотентности (сетевой повтор).
	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	sendCookieJSON := func(method, path string, cookie *http.Cookie, csrf string, body any) (int, []byte) {
		rawBody, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, ts.URL+path, bytes.NewReader(rawBody))
		req.AddCookie(cookie)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, out
	}
	replyPayload := map[string]any{
		"parent_id":       postResp.Message.ID,
		"idempotency_key": "reply-r3-1",
		"kind":            "reply",
		"requirement_ref": "R3",
		"version_ref":     "v1",
		"body_markdown":   "Да, проверять обязательно.\n\nAcked-by: admin-1",
	}
	c1, r1 := sendCookieJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", adminCookie, adminCSRF, replyPayload)
	c2, r2 := sendCookieJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", adminCookie, adminCSRF, replyPayload)
	if c1 != http.StatusOK || c2 != http.StatusOK {
		t.Fatalf("reply failed: c1=%d c2=%d", c1, c2)
	}
	var rep1, rep2 struct {
		Message TaskMessageDTO `json:"message"`
	}
	_ = json.Unmarshal(r1, &rep1)
	_ = json.Unmarshal(r2, &rep2)
	if rep1.Message.ID != rep2.Message.ID || rep1.Message.Audience != store.AudienceRestricted {
		t.Fatalf("expected idempotent reply inheriting restricted audience, got %+v vs %+v", rep1.Message, rep2.Message)
	}

	// 4. Текстовый `Acked-by: admin-1` НЕ должен менять workflow.Pending!
	wfNow, err := repo.ReadWorkflow(ctx, task.ID)
	if err != nil || wfNow.Pending == nil {
		t.Fatalf("expected workflow.Pending untouched by free-text Acked-by, got %+v err=%v", wfNow, err)
	}

	// 5. Создаем restricted страницу действия `/pages/{id}` для admin-1 и проверяем ACL для чужого dev-2.
	pCode, pRaw := doAuthJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", map[string]any{
		"task_id":            task.ID,
		"recipient_actor_id": "admin-1",
		"audience":           "restricted",
		"requirement_ref":    "R3",
		"version_ref":        "v1",
		"parent_message_id":  postResp.Message.ID,
		"title":              "Уточнить R3 на v1",
		"body_markdown":      "Выберите вариант",
		"mode":               "single",
		"options":            []map[string]any{{"id": "opt1", "label": "Вариант 1"}},
	})
	if pCode != http.StatusOK {
		t.Fatalf("POST /api/v1/pages failed %d: %s", pCode, string(pRaw))
	}
	var createdPage struct {
		Page store.ActionPage `json:"page"`
	}
	_ = json.Unmarshal(pRaw, &createdPage)

	// Чужой dev-2 не видит restricted страницу, тред, входящие и SSE-события!
	if code, _ := doAuthJSON(http.MethodGet, "/api/v1/pages/"+createdPage.Page.ID, "dev2-tok", nil); code != http.StatusNotFound {
		t.Fatalf("expected 404 for restricted page from dev-2, got %d", code)
	}
	if code, rawInbox := doAuthJSON(http.MethodGet, "/api/v1/inbox?scope=all", "dev2-tok", nil); code != http.StatusOK || strings.Contains(string(rawInbox), createdPage.Page.ID) || strings.Contains(string(rawInbox), postResp.Message.ID) {
		t.Fatalf("expected dev-2 not to see restricted items in inbox, code=%d body=%s", code, string(rawInbox))
	}
	dev2Cookie, _ := loginCookieSession(t, ts.URL, "dev2-tok")
	reqHTML, _ := http.NewRequest(http.MethodGet, ts.URL+"/tasks/"+task.ID, nil)
	reqHTML.AddCookie(dev2Cookie)
	respHTML, err := http.DefaultClient.Do(reqHTML)
	if err != nil {
		t.Fatal(err)
	}
	dev2HTMLBytes, _ := io.ReadAll(respHTML.Body)
	respHTML.Body.Close()
	// F4: /tasks/{task_id} отдает 200 OK с пустым списком (как GET /api/v1/tasks/{id}/messages), без existence oracle и без утечки restricted-сообщений.
	if respHTML.StatusCode != http.StatusOK || strings.Contains(string(dev2HTMLBytes), postResp.Message.ID) || strings.Contains(string(dev2HTMLBytes), "Нужно ли проверять R3") {
		t.Fatalf("expected 200 empty thread without restricted leak on /tasks/{task_id} for dev-2, status=%d body=%s", respHTML.StatusCode, string(dev2HTMLBytes))
	}

	// SSE GET /api/v1/events?once=true для dev-2 не должен содержать restricted task_message.posted!
	reqSSE, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/events?once=true", nil)
	reqSSE.Header.Set("Authorization", "Bearer dev2-tok")
	reqSSE.Header.Set("Recovery-Version", RecoveryV1Version)
	respSSE, err := http.DefaultClient.Do(reqSSE)
	if err != nil {
		t.Fatal(err)
	}
	sseBytes, _ := io.ReadAll(respSSE.Body)
	respSSE.Body.Close()
	if strings.Contains(string(sseBytes), postResp.Message.ID) {
		t.Fatalf("restricted event leaked over SSE to dev-2:\n%s", string(sseBytes))
	}

	// 6. Проверяем единый HTML /inbox и /tasks/{task_id} от имени admin-1:
	// видны /pages/{id}, /review/{id}, тред, предупреждение v1 -> v2, и экранирован <script>.
	reqInbox, _ := http.NewRequest(http.MethodGet, ts.URL+"/inbox?scope=mine", nil)
	reqInbox.AddCookie(adminCookie)
	respInbox, err := http.DefaultClient.Do(reqInbox)
	if err != nil {
		t.Fatal(err)
	}
	inboxHTML, _ := io.ReadAll(respInbox.Body)
	respInbox.Body.Close()
	for _, want := range []string{"/pages/" + createdPage.Page.ID, "/reviews/" + task.ID, v2ID, "Ограниченный доступ"} {
		if !strings.Contains(string(inboxHTML), want) {
			t.Fatalf("expected %q in /inbox HTML:\n%s", want, string(inboxHTML))
		}
	}

	reqThread, _ := http.NewRequest(http.MethodGet, ts.URL+"/tasks/"+task.ID, nil)
	reqThread.AddCookie(adminCookie)
	respThread, err := http.DefaultClient.Do(reqThread)
	if err != nil {
		t.Fatal(err)
	}
	threadHTML, _ := io.ReadAll(respThread.Body)
	respThread.Body.Close()
	if strings.Contains(string(threadHTML), "<script>alert(1)</script>") {
		t.Fatalf("raw <script> tag was not escaped in /tasks/{task_id}")
	}
	if !strings.Contains(string(threadHTML), "Устарело: "+v2ID) {
		t.Fatalf("expected stale version badge in /tasks/{task_id} HTML:\n%s", string(threadHTML))
	}

	// 7. Транзакционный ответ на /pages/{id}/respond добавляет reply в task_messages и НЕ сливает комментарий в SSE.
	form := url.Values{
		"_csrf":       {adminCSRF},
		"page_sha256": {createdPage.Page.ContentSHA256},
		"option_id":   {"opt1"},
		"comment":     {"Секретный комментарий человека для треда"},
	}
	reqResp, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+createdPage.Page.ID+"/respond", strings.NewReader(form.Encode()))
	reqResp.AddCookie(adminCookie)
	reqResp.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqResp.Header.Set("Accept", "application/json")
	respResp, err := http.DefaultClient.Do(reqResp)
	if err != nil {
		t.Fatal(err)
	}
	respResp.Body.Close()
	if respResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /pages/{id}/respond, got %d", respResp.StatusCode)
	}

	// Новая сессия dev-1 читает тред и страницу из БД (без SSE): тред сохраняет R3/v1 + latest v2 без эхо-дубля,
	// исходное сообщение сохраняет ссылку action_page_id на связанную страницу,
	// а ответ на ActionPage хранится и читается напрямую через GET /api/v1/pages/{id}.
	codeThread, rawThread := doAuthJSON(http.MethodGet, "/api/v1/tasks/"+task.ID+"/messages", "dev1-tok", nil)
	if codeThread != http.StatusOK || !strings.Contains(string(rawThread), `"latest_version":"`+v2ID+`"`) || !strings.Contains(string(rawThread), `"stale_version":true`) {
		t.Fatalf("expected clean thread with stale version metadata, code=%d body=%s", codeThread, string(rawThread))
	}
	var threadResp struct {
		Messages []TaskMessageDTO `json:"messages"`
	}
	if err := json.Unmarshal(rawThread, &threadResp); err != nil {
		t.Fatalf("decode thread messages: %v body=%s", err, string(rawThread))
	}
	if len(threadResp.Messages) != 2 {
		t.Fatalf("expected exactly 2 messages without synthetic page echo reply, got %d: %s", len(threadResp.Messages), string(rawThread))
	}
	if threadResp.Messages[0].ID != postResp.Message.ID || threadResp.Messages[0].ActionPageID != createdPage.Page.ID {
		t.Fatalf("expected parent message %s to resolve action_page_id=%s, got %+v", postResp.Message.ID, createdPage.Page.ID, threadResp.Messages[0])
	}
	for _, msg := range threadResp.Messages {
		if strings.Contains(msg.BodyMarkdown, createdPage.Page.ID) || strings.Contains(msg.BodyMarkdown, "Секретный комментарий") {
			t.Fatalf("unexpected page response echo in message body: %+v", msg)
		}
	}
	codePage, rawPage := doAuthJSON(http.MethodGet, "/api/v1/pages/"+createdPage.Page.ID, "dev1-tok", nil)
	if codePage != http.StatusOK || !strings.Contains(string(rawPage), `"status":"answered"`) || !strings.Contains(string(rawPage), "Секретный комментарий человека для треда") {
		t.Fatalf("expected answered action page from GET /api/v1/pages/{id}, code=%d body=%s", codePage, string(rawPage))
	}

	// Проверяем, что в SSE событии action_page.responded нет сырого комментария.
	reqSSEAdmin, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/events?once=true", nil)
	reqSSEAdmin.Header.Set("Authorization", "Bearer admin-tok")
	reqSSEAdmin.Header.Set("Recovery-Version", RecoveryV1Version)
	respSSEAdmin, err := http.DefaultClient.Do(reqSSEAdmin)
	if err != nil {
		t.Fatal(err)
	}
	sseAdminBytes, _ := io.ReadAll(respSSEAdmin.Body)
	respSSEAdmin.Body.Close()
	if strings.Contains(string(sseAdminBytes), "Секретный комментарий") {
		t.Fatalf("raw comment leaked into SSE:\n%s", string(sseAdminBytes))
	}

	// 8. Штатное подтверждение через /review/{id} (/workflow/decision/confirm) добавляет системную decision_note в тред.
	preview, err := decisionBody(task.ID, wfNow)
	if err != nil {
		t.Fatal(err)
	}
	snap := store.HashBytes([]byte(preview))
	sig := ed25519.Sign(priv, []byte("sdd-harness/chat-confirmation/v1\n"+task.ID+"\n"+snap))
	cConf, rConf := sendCookieJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/workflow/decision/confirm", adminCookie, adminCSRF, map[string]string{
		"snapshot":  snap,
		"signature": base64.StdEncoding.EncodeToString(sig),
	})
	if cConf != http.StatusOK {
		t.Fatalf("decision confirm failed %d: %s", cConf, string(rConf))
	}
	_, rawAfterConfirm := doAuthJSON(http.MethodGet, "/api/v1/tasks/"+task.ID+"/messages", "dev1-tok", nil)
	if !strings.Contains(string(rawAfterConfirm), `"kind":"decision_note"`) || !strings.Contains(string(rawAfterConfirm), "/reviews/"+task.ID+"?snapshot="+snap) {
		t.Fatalf("expected system decision_note with ?snapshot=<sha> in thread after /r confirm, got: %s", string(rawAfterConfirm))
	}
}

func TestTaskMailSecurityAndEdgeCaseRegressionsF1ToF13(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-3", Name: "Dev 3", Role: contracts.RoleMember, TokenHash: store.HashToken("dev3-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "inactive-1", Name: "Inactive", Role: contracts.RoleMember, TokenHash: store.HashToken("inact-tok"), Active: false})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task1, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Task One", TicketKey: "SDD-10", CreatedBy: "dev-1", AssigneeActorID: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	task2, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Task Two", TicketKey: "SDD-11", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}

	doAuthJSON := func(method, path, token string, body any) (int, []byte) {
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
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, out
	}

	// F1: dev-1 создает restricted ActionPage для admin-1; dev-3 с теми же ключами НЕ должен получить страницу dev-1 через dedup.
	cA, rA := doAuthJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", map[string]any{
		"task_id":            task1.ID,
		"recipient_actor_id": "admin-1",
		"audience":           "restricted",
		"requirement_ref":    "R9",
		"version_ref":        "v1",
		"title":              "Секретный вопрос dev-1",
		"body_markdown":      "СЕКРЕТНОЕ_ТЕЛО_F1",
		"mode":               "single",
		"options":            []map[string]any{{"id": "yes", "label": "Да"}},
	})
	if cA != http.StatusOK {
		t.Fatalf("dev-1 page create failed: %d %s", cA, string(rA))
	}
	var pageA struct {
		Page store.ActionPage `json:"page"`
	}
	_ = json.Unmarshal(rA, &pageA)

	cB, rB := doAuthJSON(http.MethodPost, "/api/v1/pages", "dev3-tok", map[string]any{
		"task_id":            task1.ID,
		"recipient_actor_id": "admin-1",
		"audience":           "team",
		"requirement_ref":    "R9",
		"version_ref":        "v1",
		"title":              "Попытка прочитать через dedup",
		"body_markdown":      "Обычный текст",
		"mode":               "single",
		"options":            []map[string]any{{"id": "yes", "label": "Да"}},
	})
	if cB != http.StatusOK {
		t.Fatalf("dev-3 page create failed: %d %s", cB, string(rB))
	}
	if strings.Contains(string(rB), pageA.Page.ID) || strings.Contains(string(rB), "СЕКРЕТНОЕ_ТЕЛО_F1") {
		t.Fatalf("F1 ACL bypass via open-page dedup! dev-3 got dev-1 restricted page: %s", string(rB))
	}

	// F2 & F9: Restricted parent message -> POST /api/v1/pages и POST /api/v1/tasks/{id}/messages.
	cMsg, rMsg := doAuthJSON(http.MethodPost, "/api/v1/tasks/"+task1.ID+"/messages", "dev1-tok", map[string]any{
		"recipient_actor_id": "admin-1",
		"audience":           "restricted",
		"kind":               "question",
		"requirement_ref":    "R7",
		"version_ref":        "v1",
		"body_markdown":      "Приватный вопрос по R7",
	})
	if cMsg != http.StatusOK {
		t.Fatalf("post restricted parent failed: %d %s", cMsg, string(rMsg))
	}
	var parentResp struct {
		Message TaskMessageDTO `json:"message"`
	}
	_ = json.Unmarshal(rMsg, &parentResp)

	// F2: dev-3 не может привязать страницу к чужому restricted parent_message_id (404).
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/pages", "dev3-tok", map[string]any{
		"task_id":           task1.ID,
		"parent_message_id": parentResp.Message.ID,
		"title":             "Probe parent",
		"body_markdown":     "Probe",
		"mode":              "confirm",
		"options":           []map[string]any{{"id": "ok", "label": "OK"}},
	}); code != http.StatusNotFound {
		t.Fatalf("F2: expected 404 when dev-3 attaches unauthorized parent_message_id, got %d", code)
	}
	// F2: parent_message_id без task_id -> 422; из другой задачи -> 404.
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", map[string]any{
		"parent_message_id": parentResp.Message.ID,
		"title":             "No task",
		"body_markdown":     "No task",
		"mode":              "confirm",
		"options":           []map[string]any{{"id": "ok", "label": "OK"}},
	}); code != http.StatusUnprocessableEntity {
		t.Fatalf("F2: expected 422 for parent_message_id without task_id, got %d", code)
	}
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", map[string]any{
		"task_id":           task2.ID,
		"parent_message_id": parentResp.Message.ID,
		"title":             "Cross task",
		"body_markdown":     "Cross task",
		"mode":              "confirm",
		"options":           []map[string]any{{"id": "ok", "label": "OK"}},
	}); code != http.StatusNotFound {
		t.Fatalf("F2: expected 404 for cross-task parent_message_id, got %d", code)
	}
	// F2: валидный restricted parent форсирует audience=restricted и наследует R7/v1!
	cChildPage, rChildPage := doAuthJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", map[string]any{
		"task_id":           task1.ID,
		"parent_message_id": parentResp.Message.ID,
		"audience":          "team",
		"title":             "Дочерняя страница",
		"body_markdown":     "Унаследует restricted и R7/v1",
		"mode":              "confirm",
		"options":           []map[string]any{{"id": "ok", "label": "OK"}},
	})
	if cChildPage != http.StatusOK {
		t.Fatalf("F2 child page failed: %d %s", cChildPage, string(rChildPage))
	}
	var childPage struct {
		Page store.ActionPage `json:"page"`
	}
	_ = json.Unmarshal(rChildPage, &childPage)
	if childPage.Page.Audience != store.AudienceRestricted || childPage.Page.RequirementRef != "R7" || childPage.Page.VersionRef != "v1" {
		t.Fatalf("F2: expected inherited restricted + R7/v1, got %+v", childPage.Page)
	}

	// F4: dev-3 получает одинаковый 404 "parent message not found" для чужого parent в task1 и task2.
	c4a, r4a := doAuthJSON(http.MethodPost, "/api/v1/tasks/"+task1.ID+"/messages", "dev3-tok", map[string]any{
		"parent_id":     parentResp.Message.ID,
		"body_markdown": "probe same task",
	})
	c4b, r4b := doAuthJSON(http.MethodPost, "/api/v1/tasks/"+task2.ID+"/messages", "dev3-tok", map[string]any{
		"parent_id":     parentResp.Message.ID,
		"body_markdown": "probe other task",
	})
	if c4a != http.StatusNotFound || c4b != http.StatusNotFound || string(r4a) != string(r4b) {
		t.Fatalf("F4 oracle detected: same=(%d %s) other=(%d %s)", c4a, string(r4a), c4b, string(r4b))
	}

	// F9: API reply без requirement_ref/version_ref наследует их от parent.
	cRep, rRep := doAuthJSON(http.MethodPost, "/api/v1/tasks/"+task1.ID+"/messages", "admin-tok", map[string]any{
		"parent_id":     parentResp.Message.ID,
		"body_markdown": "Ответ без явных ref/version",
	})
	if cRep != http.StatusOK {
		t.Fatalf("F9 reply failed: %d %s", cRep, string(rRep))
	}
	var repDTO struct {
		Message TaskMessageDTO `json:"message"`
	}
	_ = json.Unmarshal(rRep, &repDTO)
	if repDTO.Message.RequirementRef != "R7" || repDTO.Message.VersionRef != "v1" {
		t.Fatalf("F9: expected inherited R7/v1, got %+v", repDTO.Message)
	}

	// F6 & F3: dev-1 создает restricted страницу для dev-2 (не creator/assignee задачи task1),
	// admin-1 отвечает на нее -> dev-2 должен видеть авто-reply в треде, а dev-3 не должен видеть restricted audit events!
	cBobPage, rBobPage := doAuthJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", map[string]any{
		"task_id":            task1.ID,
		"recipient_actor_id": "dev-2",
		"audience":           "restricted",
		"title":              "Вопрос для dev-2",
		"body_markdown":      "Выберите опцию",
		"mode":               "single",
		"options":            []map[string]any{{"id": "secret_opt", "label": "Секретная опция"}},
	})
	if cBobPage != http.StatusOK {
		t.Fatalf("F6 create page for dev-2 failed: %d %s", cBobPage, string(rBobPage))
	}
	var bobPage struct {
		Page store.ActionPage `json:"page"`
	}
	_ = json.Unmarshal(rBobPage, &bobPage)

	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	form := url.Values{
		"_csrf":       {adminCSRF},
		"page_sha256": {bobPage.Page.ContentSHA256},
		"option_id":   {"secret_opt"},
	}
	reqAns, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+bobPage.Page.ID+"/respond", strings.NewReader(form.Encode()))
	reqAns.AddCookie(adminCookie)
	reqAns.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqAns.Header.Set("Accept", "application/json")
	respAns, err := http.DefaultClient.Do(reqAns)
	if err != nil {
		t.Fatal(err)
	}
	respAns.Body.Close()
	if respAns.StatusCode != http.StatusOK {
		t.Fatalf("F6 admin respond failed: %d", respAns.StatusCode)
	}

	// F6: dev-2 видит ответ admin-1 по своей restricted ActionPage через GET /api/v1/pages/{id} и /api/v1/pages?task_id=..., без эхо-дубля в task_messages.
	cBobPage, rBobPageResp := doAuthJSON(http.MethodGet, "/api/v1/pages/"+bobPage.Page.ID, "dev2-tok", nil)
	if cBobPage != http.StatusOK || !strings.Contains(string(rBobPageResp), `"status":"answered"`) || !strings.Contains(string(rBobPageResp), "secret_opt") {
		t.Fatalf("F6: dev-2 lost visibility of admin reply on dev-2's restricted page: %d %s", cBobPage, string(rBobPageResp))
	}
	cBobList, rBobList := doAuthJSON(http.MethodGet, "/api/v1/pages?task_id="+task1.ID, "dev2-tok", nil)
	if cBobList != http.StatusOK || !strings.Contains(string(rBobList), bobPage.Page.ID) {
		t.Fatalf("F6: dev-2 lost visibility of restricted page in GET /api/v1/pages: %d %s", cBobList, string(rBobList))
	}

	// F3: GET /api/v1/audit для dev-3 не показывает restricted события; для admin-1 в Reason нет secret_opt.
	cAuditDev3, rAuditDev3 := doAuthJSON(http.MethodGet, "/api/v1/audit?limit=100", "dev3-tok", nil)
	if cAuditDev3 != http.StatusOK || strings.Contains(string(rAuditDev3), bobPage.Page.ID) || strings.Contains(string(rAuditDev3), "secret_opt") {
		t.Fatalf("F3: restricted audit event leaked to dev-3: %d %s", cAuditDev3, string(rAuditDev3))
	}
	cAuditAdmin, rAuditAdmin := doAuthJSON(http.MethodGet, "/api/v1/audit?limit=100", "admin-tok", nil)
	if cAuditAdmin != http.StatusOK || strings.Contains(string(rAuditAdmin), "secret_opt") {
		t.Fatalf("F3: restricted selected option leaked into audit Reason: %d %s", cAuditAdmin, string(rAuditAdmin))
	}

	// F7: latestWorkflowVersion не откатывается с v2 на v1 после события на v1.
	wfCheck := store.Workflow{
		Approved: "v1-sha",
		Draft:    "v2-sha",
		Events: []store.WorkflowEvent{
			{Version: "v2-sha"},
			{Version: "v1-sha"},
		},
	}
	if gotVer := latestWorkflowVersion(wfCheck); gotVer != "v2-sha" {
		t.Fatalf("F7: expected latestWorkflowVersion=v2-sha, got %q", gotVer)
	}

	// F11: POST /tasks/{task_id}/reply отвергает несуществующего/неактивного адресата (422).
	formBadRecip := url.Values{
		"_csrf":              {adminCSRF},
		"body_markdown":      {"Нормальный текст"},
		"recipient_actor_id": {"inactive-1"},
	}
	reqBadRecip, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task1.ID+"/reply", strings.NewReader(formBadRecip.Encode()))
	reqBadRecip.AddCookie(adminCookie)
	reqBadRecip.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respBadRecip, err := http.DefaultClient.Do(reqBadRecip)
	if err != nil {
		t.Fatal(err)
	}
	respBadRecip.Body.Close()
	if respBadRecip.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("F11: expected 422 for inactive recipient_actor_id on /tasks/{id}/reply, got %d", respBadRecip.StatusCode)
	}

	// F13: неактивный/viewer актор отвергается в PUT /api/v1/maintainers и POST /api/v1/pages.
	if code, _ := doAuthJSON(http.MethodPut, "/api/v1/maintainers/sec", "admin-tok", map[string]string{"reviewer_actor_id": "inactive-1"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("F13: expected 422 for inactive maintainer, got %d", code)
	}
	if code, _ := doAuthJSON(http.MethodPut, "/api/v1/maintainers/sec", "admin-tok", map[string]string{"reviewer_actor_id": "viewer-1"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("F13: expected 422 for viewer maintainer, got %d", code)
	}
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", map[string]any{
		"recipient_actor_id": "viewer-1",
		"title":              "Viewer recipient",
		"body_markdown":      "Text",
		"mode":               "confirm",
		"options":            []map[string]any{{"id": "ok", "label": "OK"}},
	}); code != http.StatusUnprocessableEntity {
		t.Fatalf("F13: expected 422 for viewer recipient on page create, got %d", code)
	}
}

func TestTaskMailLoop2CoverageAndRegressions(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Loop2 Task", TicketKey: "SDD-20", CreatedBy: "dev-1", AssigneeActorID: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}

	doAuthJSON := func(method, path, token string, body any) (int, []byte) {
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
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, out
	}

	// 1. Fail-closed 422 на секрет/PII в POST /api/v1/tasks/{id}/messages.
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", "dev1-tok", map[string]any{
		"kind":          "question",
		"body_markdown": "Контакт клиента ivan.petrov@example.com",
	}); code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on PII in POST /api/v1/tasks/{id}/messages, got %d", code)
	}

	// 2. Same-creator dedup через HTTP POST /api/v1/pages + проверка GET /pages/{id} (404) и GET /api/v1/pages (фильтр) для dev-2.
	cP1, rP1 := doAuthJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", map[string]any{
		"task_id":            task.ID,
		"recipient_actor_id": "admin-1",
		"audience":           "restricted",
		"requirement_ref":    "R4",
		"version_ref":        "v1",
		"title":              "Закрытый вопрос R4",
		"body_markdown":      "Выберите опцию",
		"mode":               "single",
		"options":            []map[string]any{{"id": "a", "label": "A"}},
	})
	if cP1 != http.StatusOK {
		t.Fatalf("page 1 failed: %d %s", cP1, string(rP1))
	}
	var p1 struct {
		Page store.ActionPage `json:"page"`
	}
	_ = json.Unmarshal(rP1, &p1)

	cP2, rP2 := doAuthJSON(http.MethodPost, "/api/v1/pages", "dev1-tok", map[string]any{
		"task_id":            task.ID,
		"recipient_actor_id": "admin-1",
		"audience":           "restricted",
		"requirement_ref":    "R4",
		"version_ref":        "v1",
		"title":              "Дубликат вопроса R4",
		"body_markdown":      "Другой текст",
		"mode":               "single",
		"options":            []map[string]any{{"id": "b", "label": "B"}},
	})
	if cP2 != http.StatusOK || !strings.Contains(string(rP2), p1.Page.ID) {
		t.Fatalf("expected same-creator HTTP dedup returning %s, got %d %s", p1.Page.ID, cP2, string(rP2))
	}

	dev2Cookie, dev2CSRF := loginCookieSession(t, ts.URL, "dev2-tok")
	reqHTMLPage, _ := http.NewRequest(http.MethodGet, ts.URL+"/pages/"+p1.Page.ID, nil)
	reqHTMLPage.AddCookie(dev2Cookie)
	respHTMLPage, err := http.DefaultClient.Do(reqHTMLPage)
	if err != nil {
		t.Fatal(err)
	}
	respHTMLPage.Body.Close()
	if respHTMLPage.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on GET /pages/{id} for restricted page from dev-2, got %d", respHTMLPage.StatusCode)
	}
	if code, rawList := doAuthJSON(http.MethodGet, "/api/v1/pages?task_id="+task.ID, "dev2-tok", nil); code != http.StatusOK || strings.Contains(string(rawList), p1.Page.ID) {
		t.Fatalf("expected GET /api/v1/pages to filter restricted page for dev-2, got %d %s", code, string(rawList))
	}

	// 3. G5 (scope=waiting) + happy-path & PII 422 на POST /tasks/{task_id}/reply.
	cQ, rQ := doAuthJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", "dev1-tok", map[string]any{
		"recipient_actor_id": "dev-2",
		"kind":               "question",
		"body_markdown":      "Вопрос для dev-2",
	})
	if cQ != http.StatusOK {
		t.Fatalf("post question failed: %d %s", cQ, string(rQ))
	}
	var qResp struct {
		Message TaskMessageDTO `json:"message"`
	}
	_ = json.Unmarshal(rQ, &qResp)

	// Пока ответа нет — тред в scope=waiting у dev-1.
	if code, rawWait := doAuthJSON(http.MethodGet, "/api/v1/inbox?scope=waiting&task_id="+task.ID, "dev1-tok", nil); code != http.StatusOK || !strings.Contains(string(rawWait), `"item_type":"thread"`) {
		t.Fatalf("G5: expected unanswered question thread in dev-1 waiting inbox, got %d %s", code, string(rawWait))
	}

	// Fail-closed 422 на PII в POST /tasks/{task_id}/reply.
	noRedirectClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	badReplyForm := url.Values{
		"_csrf":         {dev2CSRF},
		"parent_id":     {qResp.Message.ID},
		"body_markdown": {"Пишите на secret@example.com"},
	}
	reqBadReply, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task.ID+"/reply", strings.NewReader(badReplyForm.Encode()))
	reqBadReply.AddCookie(dev2Cookie)
	reqBadReply.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respBadReply, err := noRedirectClient.Do(reqBadReply)
	if err != nil {
		t.Fatal(err)
	}
	respBadReply.Body.Close()
	if respBadReply.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on PII in POST /tasks/{task_id}/reply, got %d", respBadReply.StatusCode)
	}

	// Happy-path POST /tasks/{task_id}/reply (cookie + CSRF + parent_id + цитата -> 303 See Other + depth-1).
	okReplyForm := url.Values{
		"_csrf":         {dev2CSRF},
		"parent_id":     {qResp.Message.ID},
		"body_markdown": {"> Вопрос для dev-2\n\nОтвечаю из браузера!"},
	}
	reqOkReply, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task.ID+"/reply", strings.NewReader(okReplyForm.Encode()))
	reqOkReply.AddCookie(dev2Cookie)
	reqOkReply.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respOkReply, err := noRedirectClient.Do(reqOkReply)
	if err != nil {
		t.Fatal(err)
	}
	respOkReply.Body.Close()
	if respOkReply.StatusCode != http.StatusSeeOther || !strings.HasPrefix(respOkReply.Header.Get("Location"), "/tasks/"+task.ID+"#msg-") {
		t.Fatalf("expected 303 redirect to /tasks/{task_id}#msg-..., got %d loc=%q", respOkReply.StatusCode, respOkReply.Header.Get("Location"))
	}

	// Проверяем отображение depth-1 на /tasks/{task_id}.
	reqThread, _ := http.NewRequest(http.MethodGet, ts.URL+"/tasks/"+task.ID, nil)
	reqThread.AddCookie(dev2Cookie)
	respThread, err := http.DefaultClient.Do(reqThread)
	if err != nil {
		t.Fatal(err)
	}
	threadBody, _ := io.ReadAll(respThread.Body)
	respThread.Body.Close()
	if respThread.StatusCode != http.StatusOK || !strings.Contains(string(threadBody), "pl-10") || !strings.Contains(string(threadBody), "Отвечаю из браузера!") {
		t.Fatalf("expected depth-1 reply in /tasks/{task_id}, status=%d body=%s", respThread.StatusCode, string(threadBody))
	}

	// G5: после ответа тред уходит из scope=waiting у dev-1 и НЕ попадает в scope=waiting у dev-2!
	if code, rawWait1 := doAuthJSON(http.MethodGet, "/api/v1/inbox?scope=waiting&task_id="+task.ID, "dev1-tok", nil); code != http.StatusOK || strings.Contains(string(rawWait1), `"item_type":"thread"`) {
		t.Fatalf("G5: answered thread must leave dev-1 waiting inbox, got %d %s", code, string(rawWait1))
	}
	if code, rawWait2 := doAuthJSON(http.MethodGet, "/api/v1/inbox?scope=waiting&task_id="+task.ID, "dev2-tok", nil); code != http.StatusOK || strings.Contains(string(rawWait2), `"item_type":"thread"`) {
		t.Fatalf("G5: dev-2 reply must NOT put thread in dev-2 waiting inbox, got %d %s", code, string(rawWait2))
	}

	// 4. G6: limit применяется ПОСЛЕ ACL — 2 старых team + 3 новых restricted -> limit=2 для dev-2 вернет 2 team-сообщения!
	for i := range 3 {
		if code, raw := doAuthJSON(http.MethodPost, "/api/v1/tasks/"+task.ID+"/messages", "dev1-tok", map[string]any{
			"recipient_actor_id": "admin-1",
			"audience":           "restricted",
			"kind":               "question",
			"body_markdown":      "Приватный вопрос для admin",
		}); code != http.StatusOK {
			t.Fatalf("restricted msg %d failed: %d %s", i, code, string(raw))
		}
	}
	cLim, rLim := doAuthJSON(http.MethodGet, "/api/v1/tasks/"+task.ID+"/messages?limit=2", "dev2-tok", nil)
	if cLim != http.StatusOK {
		t.Fatalf("GET messages limit=2 failed: %d %s", cLim, string(rLim))
	}
	var limResp struct {
		Messages []TaskMessageDTO `json:"messages"`
	}
	_ = json.Unmarshal(rLim, &limResp)
	if len(limResp.Messages) != 2 {
		t.Fatalf("G6: expected 2 visible team messages with limit=2 despite 3 newer restricted messages, got %d (%s)", len(limResp.Messages), string(rLim))
	}

	// 5. HTTP 429 Too Many Requests после исчерпания квоты агента (20/час).
	taskQuota, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Quota HTTP", TicketKey: "SDD-21", CreatedBy: "dev-2"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range store.DefaultAgentMailHourlyQuota {
		if code, raw := doAuthJSON(http.MethodPost, "/api/v1/tasks/"+taskQuota.ID+"/messages", "dev2-tok", map[string]any{
			"recipient_actor_id": "admin-1",
			"kind":               "question",
			"body_markdown":      "Quota message",
		}); code != http.StatusOK {
			t.Fatalf("quota msg %d failed: %d %s", i, code, string(raw))
		}
	}
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/tasks/"+taskQuota.ID+"/messages", "dev2-tok", map[string]any{
		"recipient_actor_id": "admin-1",
		"kind":               "question",
		"body_markdown":      "Quota overflow",
	}); code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests on agent quota overflow, got %d", code)
	}
}
