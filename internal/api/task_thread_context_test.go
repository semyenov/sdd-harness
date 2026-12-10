package api

import (
	"context"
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

func TestTaskThreadContextCoverLetterPagesDeduplicationAndHumanSSENotify(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Александр", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Мария", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Тимлид", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Наблюдатель", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Контекстная карточка задачи",
		Description:     "Полное **описание** задачи <script>alert(1)</script>.",
		TicketKey:       "SDD-6",
		Status:          contracts.TaskStatusInProgress,
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Создаем и отвечаем на командную ActionPage (проверяем человеческий Label опции, раскрытие контента и отсутствие дубля в переписке).
	teamPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "CHECKPOINT 2: Итоговый отчет",
		Subtitle:     "Подробный отчет перед слиянием",
		BodyMarkdown: "## Что сделано\n\n- Добавлен Cover Letter\n- Убран технический шум <script>bad()</script>",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Принять и слить в main"}},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	updatedTeamPage, replyMsg, err := repo.RecordActionPageResponseTx(ctx, teamPage.ID, teamPage.ContentSHA256, store.ActionPageResponse{
		ActorID:     "admin-1",
		ActorName:   "Тимлид",
		SelectedIDs: []string{"A"},
		Comment:     "Выглядит отлично",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Ответ на ActionPage фиксируется в action_pages без эхо-дубля в task_messages.
	if replyMsg != nil || updatedTeamPage.Status != store.ActionPageStatusAnswered {
		t.Fatalf("expected answered action page without task_messages echo, got page=%+v reply=%+v", updatedTeamPage, replyMsg)
	}

	// Создаем restricted-страницу для admin-1 (dev-2 не должен ее видеть).
	restrictedPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Приватный документ только для лида",
		BodyMarkdown:     "Секретное содержание restricted",
		Mode:             store.ActionPageModeConfirm,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "Принято"}},
		AllowComment:     true,
	})
	if err != nil {
		t.Fatal(err)
	}

	getHTML := func(path string, cookie *http.Cookie) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(raw)
	}

	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	dev2Cookie, _ := loginCookieSession(t, ts.URL, "dev2-tok")

	// 1. admin-1 видит Cover Letter, компактные карточки обеих страниц без инлайн-раскрытия, человеческий итог ответа и НЕ видит голую дублирующую авто-реплику в переписке!
	codeAdmin, htmlAdmin := getHTML("/tasks/"+task.ID, adminCookie)
	for _, want := range []string{
		"SDD-6",
		"В работе",
		"Полное <strong>описание</strong> задачи",
		"CHECKPOINT 2: Итоговый отчет",
		"Ответил Тимлид: Принять и слить в main",
		"Ожидает ответа",
		`Открыть &rarr;`,
		restrictedPage.Title,
		`name="recipient_actor_id"`,
		`name="kind"`,
		"Александр (dev-1@human)",
	} {
		if codeAdmin != http.StatusOK || !strings.Contains(htmlAdmin, want) {
			t.Fatalf("expected %q in admin /tasks/{task_id} (code=%d):\n%s", want, codeAdmin, htmlAdmin)
		}
	}
	if strings.Contains(htmlAdmin, "Показать содержание документа") || strings.Contains(htmlAdmin, "Добавлен Cover Letter") {
		t.Fatalf("expected compact checkpoint card without inline body expansion in /tasks/{task_id}")
	}
	if strings.Contains(htmlAdmin, "<script>alert(1)</script>") || strings.Contains(htmlAdmin, "<script>bad()</script>") || strings.Contains(htmlAdmin, "выбран(ы) A") || strings.Contains(htmlAdmin, `class="ctx-msg depth-`) {
		t.Fatalf("expected sanitized HTML and deduplicated auto-reply stub in /tasks/{task_id}:\n%s", htmlAdmin)
	}

	// 2. dev-2 видит командную страницу, но НЕ видит restricted-страницу!
	codeDev2, htmlDev2 := getHTML("/tasks/"+task.ID, dev2Cookie)
	if codeDev2 != http.StatusOK || !strings.Contains(htmlDev2, "CHECKPOINT 2: Итоговый отчет") || strings.Contains(htmlDev2, restrictedPage.Title) || strings.Contains(htmlDev2, "Секретное содержание restricted") {
		t.Fatalf("dev-2 /tasks/{task_id} ACL mismatch (code=%d):\n%s", codeDev2, htmlDev2)
	}

	// 3. Человек admin-1 отправляет адресный question через веб-форму -> публикуется metadata-only SSE task_message.posted без сырого текста!
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	eventsBefore, _ := repo.ListEventsSince(ctx, 0, 100)

	qForm := url.Values{
		"_csrf":              {adminCSRF},
		"recipient_actor_id": {"dev-1"},
		"kind":               {"question"},
		"body_markdown":      {"СекретныйТекстВопросаНеДляSSE: уточни детали релиза"},
	}
	reqQ, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task.ID+"/reply", strings.NewReader(qForm.Encode()))
	reqQ.AddCookie(adminCookie)
	reqQ.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respQ, err := noRedirect.Do(reqQ)
	if err != nil {
		t.Fatal(err)
	}
	respQ.Body.Close()
	if respQ.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on human question POST /tasks/{id}/reply, got %d", respQ.StatusCode)
	}

	eventsAfterQ, _ := repo.ListEventsSince(ctx, 0, 100)
	if len(eventsAfterQ) != len(eventsBefore)+1 {
		t.Fatalf("expected 1 new SSE event for human question, before=%d after=%d", len(eventsBefore), len(eventsAfterQ))
	}
	lastEv := eventsAfterQ[len(eventsAfterQ)-1]
	if lastEv.Kind != contracts.EventTaskMessagePosted || lastEv.Payload["recipient_actor_id"] != "dev-1" || lastEv.Payload["kind"] != "question" || lastEv.Payload["author_kind"] != "human" || lastEv.Payload["thread_path"] != "/tasks/"+task.ID {
		t.Fatalf("unexpected SSE event payload: %+v", lastEv)
	}
	if strings.Contains(lastEv.Summary, "СекретныйТекстВопросаНеДляSSE") {
		t.Fatalf("raw message text leaked into SSE summary: %q", lastEv.Summary)
	}
	for k, v := range lastEv.Payload {
		if s, ok := v.(string); ok && strings.Contains(s, "СекретныйТекстВопросаНеДляSSE") {
			t.Fatalf("raw message text leaked into SSE payload[%s]: %q", k, s)
		}
	}
	// Workflow задачи не должен меняться от сообщений веб-формы.
	if wfAfter, wErr := repo.ReadWorkflow(ctx, task.ID); wErr != nil || wfAfter.Revision != 0 {
		t.Fatalf("expected workflow untouched after web form post, got rev=%d err=%v", wfAfter.Revision, wErr)
	}

	// 4. Отправка kind=reply НЕ создает нового SSE-события; kind=handoff создает SSE; недопустимый kind=decision_note -> 422.
	rForm := url.Values{
		"_csrf":              {adminCSRF},
		"recipient_actor_id": {"dev-1"},
		"kind":               {"reply"},
		"body_markdown":      {"Обычная тихая заметка"},
	}
	reqR, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task.ID+"/reply", strings.NewReader(rForm.Encode()))
	reqR.AddCookie(adminCookie)
	reqR.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respR, err := noRedirect.Do(reqR)
	if err != nil {
		t.Fatal(err)
	}
	respR.Body.Close()
	if respR.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on human reply POST /tasks/{id}/reply, got %d", respR.StatusCode)
	}
	eventsAfterR, _ := repo.ListEventsSince(ctx, 0, 100)
	if len(eventsAfterR) != len(eventsAfterQ)+1 {
		t.Fatalf("human kind=reply must emit metadata-only SSE event, before=%d after=%d", len(eventsAfterQ), len(eventsAfterR))
	}

	// kind=handoff -> 303 + SSE; недопустимый kind=decision_note -> 422.
	hForm := url.Values{"_csrf": {adminCSRF}, "recipient_actor_id": {"dev-1"}, "kind": {"handoff"}, "body_markdown": {"Передаю задачу"}}
	reqH, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task.ID+"/reply", strings.NewReader(hForm.Encode()))
	reqH.AddCookie(adminCookie)
	reqH.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respH, err := noRedirect.Do(reqH)
	if err != nil {
		t.Fatal(err)
	}
	respH.Body.Close()
	if respH.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on handoff, got %d", respH.StatusCode)
	}
	eventsAfterH, _ := repo.ListEventsSince(ctx, 0, 100)
	if len(eventsAfterH) != len(eventsAfterR)+1 {
		t.Fatalf("kind=handoff must emit SSE event, before=%d after=%d", len(eventsAfterR), len(eventsAfterH))
	}

	badKindForm := url.Values{"_csrf": {adminCSRF}, "kind": {"decision_note"}, "body_markdown": {"Подделка решения"}}
	reqBadK, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task.ID+"/reply", strings.NewReader(badKindForm.Encode()))
	reqBadK.AddCookie(adminCookie)
	reqBadK.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respBadK, err := noRedirect.Do(reqBadK)
	if err != nil {
		t.Fatal(err)
	}
	respBadK.Body.Close()
	if respBadK.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid kind=decision_note, got %d", respBadK.StatusCode)
	}

	// Bearer-only и viewer -> 403 Forbidden на POST /tasks/{id}/reply.
	reqBearer, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task.ID+"/reply", strings.NewReader("body_markdown=hi"))
	reqBearer.Header.Set("Authorization", "Bearer dev1-tok")
	reqBearer.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respBearer, err := noRedirect.Do(reqBearer)
	if err != nil {
		t.Fatal(err)
	}
	respBearer.Body.Close()
	if respBearer.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for bearer-only POST /tasks/{id}/reply, got %d", respBearer.StatusCode)
	}
	viewerCookie, viewerCSRF := loginCookieSession(t, ts.URL, "viewer-tok")
	reqViewer, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task.ID+"/reply", strings.NewReader(url.Values{"_csrf": {viewerCSRF}, "body_markdown": {"hi"}}.Encode()))
	reqViewer.AddCookie(viewerCookie)
	reqViewer.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respViewer, err := noRedirect.Do(reqViewer)
	if err != nil {
		t.Fatal(err)
	}
	respViewer.Body.Close()
	if respViewer.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer POST /tasks/{id}/reply, got %d", respViewer.StatusCode)
	}

	// 5. J2: Restricted parent + human kind=question -> наследует audience=restricted, сохраняет visible_actors, НЕ утекает в SSE к dev-2!
	restrParent, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    "dev-1",
		AuthorKind:       store.TaskMessageAuthorAgent,
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Kind:             store.TaskMessageKindQuestion,
		BodyMarkdown:     "Приватный вопрос агента",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	restrFollowForm := url.Values{
		"_csrf":              {adminCSRF},
		"parent_id":          {restrParent.ID},
		"recipient_actor_id": {""},
		"kind":               {"question"},
		"body_markdown":      {"Уточнение по приватному вопросу"},
	}
	reqRF, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task.ID+"/reply", strings.NewReader(restrFollowForm.Encode()))
	reqRF.AddCookie(adminCookie)
	reqRF.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respRF, err := noRedirect.Do(reqRF)
	if err != nil {
		t.Fatal(err)
	}
	respRF.Body.Close()
	if respRF.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on restricted parent question, got %d", respRF.StatusCode)
	}
	reqSSEDev2, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/events?once=true", nil)
	reqSSEDev2.Header.Set("Authorization", "Bearer dev2-tok")
	reqSSEDev2.Header.Set("Recovery-Version", RecoveryV1Version)
	respSSEDev2, err := http.DefaultClient.Do(reqSSEDev2)
	if err != nil {
		t.Fatal(err)
	}
	sseDev2Bytes, _ := io.ReadAll(respSSEDev2.Body)
	respSSEDev2.Body.Close()
	if strings.Contains(string(sseDev2Bytes), restrParent.ID) {
		t.Fatalf("J2: restricted follow-up SSE leaked to dev-2:\n%s", string(sseDev2Bytes))
	}

	// 6. J4: Дочерний ответ на сообщение в переписке отображается с глубиной depth-1.
	allTaskMsgs, _ := repo.ListTaskMessages(ctx, store.TaskMessageFilter{TaskID: task.ID, Limit: 50})
	if len(allTaskMsgs) == 0 {
		t.Fatalf("expected existing task messages before child reply")
	}
	parentForChild := allTaskMsgs[0].ID
	childOfAutoForm := url.Values{
		"_csrf":              {adminCSRF},
		"parent_id":          {parentForChild},
		"recipient_actor_id": {""},
		"kind":               {"reply"},
		"body_markdown":      {"Дополнительное уточнение к решению по чекпоинту"},
	}
	reqCA, _ := http.NewRequest(http.MethodPost, ts.URL+"/tasks/"+task.ID+"/reply", strings.NewReader(childOfAutoForm.Encode()))
	reqCA.AddCookie(adminCookie)
	reqCA.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respCA, err := noRedirect.Do(reqCA)
	if err != nil {
		t.Fatal(err)
	}
	respCA.Body.Close()
	if respCA.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on child of auto-reply, got %d", respCA.StatusCode)
	}

	// 7. На странице /tasks/{task_id} отображаются русские бейджи (Участник, Агент, Вопрос, Поручение, Ответ), ветка с дочерним ответом и аудит без сырого текста.
	_, htmlAfter := getHTML("/tasks/"+task.ID, adminCookie)
	for _, want := range []string{"Тимлид", "Участник", "Агент", "Вопрос", "Поручение", "Ответ", "уточни детали релиза", "Обычная тихая заметка", "Дополнительное уточнение к решению по чекпоинту", "pl-10"} {
		if !strings.Contains(htmlAfter, want) {
			t.Fatalf("expected localized %q in /tasks/{task_id} after posting:\n%s", want, htmlAfter)
		}
	}
	auditItems, _ := repo.ListAuditEvents(ctx, store.AuditFilter{Limit: 50})
	for _, ev := range auditItems {
		if strings.Contains(ev.Reason, "СекретныйТекстВопросаНеДляSSE") {
			t.Fatalf("raw message text leaked into audit_events: %+v", ev)
		}
	}
}
