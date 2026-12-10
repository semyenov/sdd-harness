package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func loginTestCookie(t *testing.T, ts *httptest.Server, token string) *http.Cookie {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/session", strings.NewReader(`{"token":"`+token+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("login failed: %d %s", resp.StatusCode, string(body))
	}
	for _, c := range resp.Cookies() {
		if c.Name == "ctx_session" || c.Name == "sdd_session" || strings.Contains(c.Name, "session") {
			return c
		}
	}
	if len(resp.Cookies()) > 0 {
		return resp.Cookies()[0]
	}
	t.Fatal("no session cookie returned")
	return nil
}

func TestInboxKeyboardTriageMarkupAndSplitPreview(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})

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

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Keyboard triage task",
		TicketKey:       "SDD-26",
		Description:     "Описание задачи для превью",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	l1Page, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		Kind:             store.ActionPageKindCheckpoint,
		GateLevel:        store.GateLevelL1,
		Title:            "L1 Быстрое решение",
		BodyMarkdown:     "Текст L1 для сплит-превью",
		Mode:             store.ActionPageModeSingle,
		CreatedBy:        "dev-2",
		RecipientActorID: "dev-1",
		Audience:         store.AudienceTeam,
		Options: []store.ActionPageOption{
			{ID: "approve", Label: "Утвердить", Style: "primary"},
			{ID: "revise", Label: "На доработку", Style: "secondary"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	restrictedTask, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Private dev-2 task",
		TicketKey:       "SDD-27",
		CreatedBy:       "dev-2",
		AssigneeActorID: "dev-2",
	})
	if err != nil {
		t.Fatal(err)
	}

	restrictedPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           restrictedTask.ID,
		Kind:             store.ActionPageKindQuestion,
		GateLevel:        store.GateLevelL2,
		Title:            "Секретный вопрос только для dev-2",
		BodyMarkdown:     "Скрытое содержимое",
		Mode:             store.ActionPageModeSingle,
		CreatedBy:        "dev-2",
		RecipientActorID: "dev-2",
		Audience:         store.AudienceRestricted,
		Options: []store.ActionPageOption{
			{ID: "ok", Label: "Ок", Style: "primary"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-2",
		Kind:          store.TaskMessageKindQuestion,
		BodyMarkdown:  "Вопрос в треде для превью",
		Audience:      store.AudienceTeam,
		CreatedAt:     time.Now().UTC(),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	dev1Cookie := loginTestCookie(t, ts, "dev1-tok")

	// 1. Проверяем HTML-разметку /inbox (навигация, сплит-превью вне #inbox-list-wrap, шпаргалка ?)
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/inbox?scope=mine", nil)
	req.AddCookie(dev1Cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /inbox status = %d", resp.StatusCode)
	}
	html := string(bodyBytes)
	for _, want := range []string{
		`id="inbox-triage-layout"`,
		`data-split-open="false"`,
		`id="inbox-list-wrap"`,
		`id="inbox-split-preview"`,
		`id="inbox-kbd-help"`,
		`data-inbox-help-trigger`,
		`data-inbox-item`,
		`data-inbox-url=`,
		`data-inbox-preview-trigger`,
		`data-triage-action="approve"`,
		`data-triage-action="revise"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("/inbox HTML missing %q", want)
		}
	}
	// #inbox-split-preview должен быть после закрытия #inbox-list-wrap (вне его)
	listIdx := strings.Index(html, `id="inbox-list-wrap"`)
	previewIdx := strings.Index(html, `id="inbox-split-preview"`)
	if listIdx < 0 || previewIdx < 0 || previewIdx < listIdx {
		t.Fatalf("expected #inbox-split-preview after #inbox-list-wrap")
	}

	// 2. GET /inbox/preview без авторизации -> 401
	unauthResp, err := http.Get(ts.URL + "/inbox/preview?item_type=action_page&id=" + l1Page.ID)
	if err != nil {
		t.Fatal(err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated preview status = %d, want 401", unauthResp.StatusCode)
	}

	// 3. GET /inbox/preview для чужого restricted action_page -> 404 (без утечки)
	reqForbidden, _ := http.NewRequest(http.MethodGet, ts.URL+"/inbox/preview?item_type=action_page&id="+restrictedPage.ID, nil)
	reqForbidden.AddCookie(dev1Cookie)
	respForbidden, err := http.DefaultClient.Do(reqForbidden)
	if err != nil {
		t.Fatal(err)
	}
	forbBytes, _ := io.ReadAll(respForbidden.Body)
	respForbidden.Body.Close()
	if respForbidden.StatusCode != http.StatusNotFound {
		t.Fatalf("restricted preview status = %d, want 404", respForbidden.StatusCode)
	}
	if strings.Contains(string(forbBytes), "Скрытое содержимое") {
		t.Fatalf("restricted preview leaked body")
	}

	// 4. GET /inbox/preview для доступного action_page -> 200 с формой решения и data-triage-action
	reqOK, _ := http.NewRequest(http.MethodGet, ts.URL+"/inbox/preview?item_type=action_page&id="+l1Page.ID+"&return_to="+url.QueryEscape("/inbox?scope=mine"), nil)
	reqOK.AddCookie(dev1Cookie)
	respOK, err := http.DefaultClient.Do(reqOK)
	if err != nil {
		t.Fatal(err)
	}
	okBytes, _ := io.ReadAll(respOK.Body)
	respOK.Body.Close()
	if respOK.StatusCode != http.StatusOK {
		t.Fatalf("action_page preview status = %d, want 200", respOK.StatusCode)
	}
	okHTML := string(okBytes)
	for _, want := range []string{
		`data-preview-content`,
		`Текст L1 для сплит-превью`,
		`/pages/` + l1Page.ID + `/respond`,
		`data-triage-action="approve"`,
		`data-triage-action="revise"`,
	} {
		if !strings.Contains(okHTML, want) {
			t.Errorf("action_page preview missing %q", want)
		}
	}

	// 5. GET /inbox/preview для thread -> 200 с сообщениями и формой быстрого ответа
	reqThread, _ := http.NewRequest(http.MethodGet, ts.URL+"/inbox/preview?item_type=thread&id="+task.ID, nil)
	reqThread.AddCookie(dev1Cookie)
	respThread, err := http.DefaultClient.Do(reqThread)
	if err != nil {
		t.Fatal(err)
	}
	threadBytes, _ := io.ReadAll(respThread.Body)
	respThread.Body.Close()
	if respThread.StatusCode != http.StatusOK {
		t.Fatalf("thread preview status = %d, want 200", respThread.StatusCode)
	}
	if !strings.Contains(string(threadBytes), "Вопрос в треде для превью") {
		t.Errorf("thread preview missing message body")
	}

	// 6. GET /inbox/preview для review -> 200
	reqReview, _ := http.NewRequest(http.MethodGet, ts.URL+"/inbox/preview?item_type=review&id="+task.ID, nil)
	reqReview.AddCookie(dev1Cookie)
	respReview, err := http.DefaultClient.Do(reqReview)
	if err != nil {
		t.Fatal(err)
	}
	reviewBytes, _ := io.ReadAll(respReview.Body)
	respReview.Body.Close()
	if respReview.StatusCode != http.StatusOK {
		t.Fatalf("review preview status = %d, want 200", respReview.StatusCode)
	}
	if !strings.Contains(string(reviewBytes), "Описание задачи для превью") {
		t.Errorf("review preview missing task description")
	}

	// 7. Некорректный id / item_type -> 400
	reqBad, _ := http.NewRequest(http.MethodGet, ts.URL+"/inbox/preview?item_type=action_page&id=not-a-uuid", nil)
	reqBad.AddCookie(dev1Cookie)
	respBad, err := http.DefaultClient.Do(reqBad)
	if err != nil {
		t.Fatal(err)
	}
	respBad.Body.Close()
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid id preview status = %d, want 400", respBad.StatusCode)
	}
}

func TestInboxKeyboardTriageJSContract(t *testing.T) {
	raw, err := os.ReadFile("templates/ui_enhance.js")
	if err != nil {
		t.Fatalf("read ui_enhance.js: %v", err)
	}
	js := string(raw)
	for _, want := range []string{
		`#inbox-list-wrap [data-inbox-item]`,
		`KeyP`,
		`KeyA`,
		`KeyR`,
		`toggleInboxPreview`,
		`focusInboxTriageAction`,
		`toggleInboxHelp`,
		`syncInboxTriageAfterSwap`,
		`isEditable(ev.target)`,
		`AbortController`,
		`/inbox/preview?item_type=`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("ui_enhance.js missing keyboard triage contract token %q", want)
		}
	}
}
