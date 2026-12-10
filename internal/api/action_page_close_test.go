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

func TestActionPageCloseLifecycleACLScannerAndSSR(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Закрытие страниц", TicketKey: "SDD-7", CreatedBy: "dev-1"})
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

	// Создаем: P1 (open team, dev-1 -> admin-1), P2 (answered team), P_restr (open restricted, dev-1 -> admin-1), P_team2 (open team, dev-1).
	p1, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceTeam,
		RequirementRef:   "R1",
		VersionRef:       "v1",
		Title:            "CHECKPOINT 1 для закрытия",
		BodyMarkdown:     "План работы",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Утвердить"}},
		AllowComment:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	p2, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Уже отвеченная страница",
		BodyMarkdown: "Отчет",
		Mode:         store.ActionPageModeConfirm,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.RecordActionPageResponseTx(ctx, p2.ID, p2.ContentSHA256, store.ActionPageResponse{
		ActorID:     "admin-1",
		ActorName:   "Lead",
		SelectedIDs: []string{"ok"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	pRestr, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Приватный запрос",
		BodyMarkdown:     "Секрет",
		Mode:             store.ActionPageModeConfirm,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
		AllowComment:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	pTeam2, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Командная страница для проверки прав",
		BodyMarkdown: "Текст",
		Mode:         store.ActionPageModeConfirm,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Контроль прав и отсутствие existence oracle.
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/pages/"+pRestr.ID+"/close", "dev2-tok", map[string]string{"reason": "probe"}); code != http.StatusNotFound {
		t.Fatalf("expected 404 for dev-2 closing restricted page, got %d", code)
	}
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/pages/"+pTeam2.ID+"/close", "dev2-tok", map[string]string{"reason": "nope"}); code != http.StatusForbidden {
		t.Fatalf("expected 403 for unrelated dev-2 closing dev-1 team page, got %d", code)
	}
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/pages/"+pTeam2.ID+"/close", "viewer-tok", map[string]string{"reason": "nope"}); code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer closing page, got %d", code)
	}

	// 2. Fail-closed скан PII, секретов и лимит длины в reason.
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/pages/"+p1.ID+"/close", "dev1-tok", map[string]string{"reason": "Написал user@example.com в чате"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on PII in close reason, got %d", code)
	}
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/pages/"+p1.ID+"/close", "dev1-tok", map[string]string{"reason": "Токен Bearer abcdefghijklmnopqrstuvwxyz1234"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on secret in close reason, got %d", code)
	}
	if code, _ := doAuthJSON(http.MethodPost, "/api/v1/pages/"+p1.ID+"/close", "dev1-tok", map[string]string{"reason": strings.Repeat("а", 301)}); code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on >300 rune close reason, got %d", code)
	}

	// 3. Создатель dev-1 закрывает P1; повторный вызов идемпотентен и сохраняет исходную причину; закрытие отвеченной P2 -> 409 Conflict.
	codeClose1, rawClose1 := doAuthJSON(http.MethodPost, "/api/v1/pages/"+p1.ID+"/close", "dev1-tok", map[string]string{"reason": "Подтверждено в чате"})
	if codeClose1 != http.StatusOK || !strings.Contains(string(rawClose1), `"status":"closed"`) || !strings.Contains(string(rawClose1), `"closed_by":"dev-1"`) || !strings.Contains(string(rawClose1), `"close_reason":"Подтверждено в чате"`) {
		t.Fatalf("unexpected close response: %d %s", codeClose1, string(rawClose1))
	}
	codeClose2, rawClose2 := doAuthJSON(http.MethodPost, "/api/v1/pages/"+p1.ID+"/close", "dev1-tok", map[string]string{"reason": "Повтор"})
	if codeClose2 != http.StatusOK || !strings.Contains(string(rawClose2), `"close_reason":"Подтверждено в чате"`) || strings.Contains(string(rawClose2), `"Повтор"`) {
		t.Fatalf("expected idempotent 200 preserving original close_reason, got %d %s", codeClose2, string(rawClose2))
	}
	if codeCloseAnswered, _ := doAuthJSON(http.MethodPost, "/api/v1/pages/"+p2.ID+"/close", "dev1-tok", map[string]string{"reason": "Нельзя"}); codeCloseAnswered != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when closing already answered page, got %d", codeCloseAnswered)
	}

	// 4. Admin может закрыть чужую страницу P_team2.
	if codeAdminClose, _ := doAuthJSON(http.MethodPost, "/api/v1/pages/"+pTeam2.ID+"/close", "admin-tok", map[string]string{"reason": "Закрыто лидом"}); codeAdminClose != http.StatusOK {
		t.Fatalf("expected admin to close dev-1 page, got %d", codeAdminClose)
	}

	// 5. После закрытия P1 освобождается слот дедупликации (можно создать новую открытую страницу с тем же ключом).
	p1New, isNew, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceTeam,
		RequirementRef:   "R1",
		VersionRef:       "v1",
		Title:            "Новый CHECKPOINT 1 после закрытия",
		BodyMarkdown:     "Обновленный план",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Утвердить"}},
		AllowComment:     true,
	})
	if err != nil || !isNew || p1New.ID == p1.ID {
		t.Fatalf("expected closed page to free open dedup slot, got id=%s isNew=%v err=%v", p1New.ID, isNew, err)
	}

	// 6. POST /pages/{P1}/respond на закрытой странице -> 409 Conflict.
	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	respForm := url.Values{"_csrf": {adminCSRF}, "page_sha256": {p1.ContentSHA256}, "option_id": {"A"}}
	reqResp, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+p1.ID+"/respond", strings.NewReader(respForm.Encode()))
	reqResp.AddCookie(adminCookie)
	reqResp.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqResp.Header.Set("Accept", "application/json")
	respResp, err := http.DefaultClient.Do(reqResp)
	if err != nil {
		t.Fatal(err)
	}
	respResp.Body.Close()
	if respResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on responding to closed page, got %d", respResp.StatusCode)
	}

	// 7. Проверяем Go SSR: /pages/{P1} без формы с баннером закрытия, /inbox?scope=mine без P1, /inbox?scope=all и /tasks/{task_id} с бейджем Закрыт.
	getHTML := func(path string) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(adminCookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(raw)
	}
	codePage, htmlPage := getHTML("/pages/" + p1.ID)
	if codePage != http.StatusOK || !strings.Contains(htmlPage, "Запрос закрыт и больше не требует ответа") || !strings.Contains(htmlPage, "Подтверждено в чате") || strings.Contains(htmlPage, "/respond") {
		t.Fatalf("unexpected closed /pages/{id} HTML (code=%d):\n%s", codePage, htmlPage)
	}
	_, htmlMine := getHTML("/inbox?scope=mine")
	if strings.Contains(htmlMine, p1.ID) {
		t.Fatalf("closed page %s must disappear from /inbox?scope=mine", p1.ID)
	}
	dev1Cookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")
	reqWait, _ := http.NewRequest(http.MethodGet, ts.URL+"/inbox?scope=waiting", nil)
	reqWait.AddCookie(dev1Cookie)
	respWait, err := http.DefaultClient.Do(reqWait)
	if err != nil {
		t.Fatal(err)
	}
	rawWait, _ := io.ReadAll(respWait.Body)
	respWait.Body.Close()
	if strings.Contains(string(rawWait), p1.ID) {
		t.Fatalf("closed page %s must disappear from /inbox?scope=waiting", p1.ID)
	}
	_, htmlAll := getHTML("/inbox?scope=all")
	if !strings.Contains(htmlAll, p1.ID) || !strings.Contains(htmlAll, "Закрыт") || !strings.Contains(htmlAll, "Подтверждено в чате") {
		t.Fatalf("closed page %s must appear with Закрыт badge in /inbox?scope=all", p1.ID)
	}
	_, htmlThread := getHTML("/tasks/" + task.ID)
	if !strings.Contains(htmlThread, p1.Title) || !strings.Contains(htmlThread, "Закрыт") || !strings.Contains(htmlThread, "Подтверждено в чате") {
		t.Fatalf("closed page must appear with Закрыт status in /tasks/{task_id}")
	}

	// F2: задача с одной-единственной закрытой страницей показывает ее СВЕРНУТОЙ по умолчанию (без open на <details>).
	soloTask, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Одна закрытая страница", TicketKey: "SDD-7B", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	pSolo, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       soloTask.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Единственный закрытый документ",
		BodyMarkdown: "Старый текст",
		Mode:         store.ActionPageModeConfirm,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.CloseActionPage(ctx, pSolo.ID, "dev-1", "Неактуально"); err != nil {
		t.Fatal(err)
	}
	_, htmlSolo := getHTML("/tasks/" + soloTask.ID)
	if !strings.Contains(htmlSolo, pSolo.Title) || strings.Contains(htmlSolo, `<details class="ctx-page-details" open>`) {
		t.Fatalf("single closed page on /tasks/{task_id} must be collapsed by default:\n%s", htmlSolo)
	}

	// 8. Аудит содержит ровно 1 событие action_page.closed для P1 (без дубля на повторном закрытии) и без сырого текста причины.
	audits, _ := repo.ListAuditEvents(ctx, store.AuditFilter{Limit: 50})
	closedAuditCount := 0
	for _, ev := range audits {
		if ev.HookEvent == "action_page.closed" && ev.FilePath == "/pages/"+p1.ID {
			closedAuditCount++
			if strings.Contains(ev.Reason, "Подтверждено в чате") {
				t.Fatalf("close reason leaked into audit_events: %+v", ev)
			}
		}
	}
	if closedAuditCount != 1 {
		t.Fatalf("expected exactly 1 action_page.closed audit event for %s, got %d", p1.ID, closedAuditCount)
	}
}
