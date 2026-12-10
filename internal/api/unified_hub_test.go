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

func TestUnifiedSSRHubRootArchiveTasksSpecsAndAuthGate(t *testing.T) {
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

	// Создаем две задачи: одна с сообщениями и страницами, вторая без сообщений (должна все равно быть на /tasks).
	task1, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Главная задача", TicketKey: "SDD-5", CreatedBy: "dev-1", AssigneeActorID: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	taskQuiet, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Тихая задача без сообщений", TicketKey: "SDD-6", CreatedBy: "admin-1"})
	if err != nil {
		t.Fatal(err)
	}

	// Создаем открытую и отвеченную командные страницы + отвеченную restricted-страницу (не видна dev-2).
	openPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task1.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceTeam,
		Title:            "Открытый вопрос",
		BodyMarkdown:     "Текст открытого вопроса",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Вариант A"}},
		AllowComment:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	answeredTeam, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task1.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Итоговый отчет команды",
		BodyMarkdown: "Подробный отчет",
		Mode:         store.ActionPageModeConfirm,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Принято"}},
		AllowComment: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.RecordActionPageResponseTx(ctx, answeredTeam.ID, answeredTeam.ContentSHA256, store.ActionPageResponse{
		ActorID:     "admin-1",
		ActorName:   "Lead",
		SelectedIDs: []string{"ok"},
		Comment:     "Внутренний комментарий не для списка",
	}, nil); err != nil {
		t.Fatal(err)
	}
	answeredRestricted, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task1.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Секретный отчет restricted",
		BodyMarkdown:     "Приватные детали",
		Mode:             store.ActionPageModeConfirm,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "Секретно принято"}},
		AllowComment:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.RecordActionPageResponseTx(ctx, answeredRestricted.ID, answeredRestricted.ContentSHA256, store.ActionPageResponse{
		ActorID:     "admin-1",
		ActorName:   "Lead",
		SelectedIDs: []string{"ok"},
	}, nil); err != nil {
		t.Fatal(err)
	}

	// Добавляем pending workflow на task1 (для проверки ссылки /review/{id}?snapshot=... на /tasks)
	// и restricted-сообщение в task1 (для проверки ACL-счетчика Сообщений: на /tasks).
	if _, err := repo.WriteWorkflow(ctx, task1.ID, "dev-1", store.WorkflowCommand{
		Key:      "v1",
		Expected: 0,
		Action:   "draft",
		Version:  "v1",
		Spec:     &store.WorkflowVersion{Requirements: map[string]string{"R1": "Требование R1"}},
	}, false); err != nil {
		t.Fatal(err)
	}
	wfV1, err := repo.ReadWorkflow(ctx, task1.ID)
	if err != nil || wfV1.Draft == "" {
		t.Fatalf("ReadWorkflow v1: %+v err=%v", wfV1, err)
	}
	if _, err := repo.WriteWorkflow(ctx, task1.ID, "admin-1", store.WorkflowCommand{
		Key:      "req-approve",
		Expected: 1,
		Action:   "request",
		Decision: &store.WorkflowDecision{Action: "approve", Version: wfV1.Draft, Reviewer: "admin-1", Key: "req-approve"},
	}, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           task1.ID,
		AuthorActorID:    "dev-1",
		AuthorKind:       store.TaskMessageAuthorAgent,
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Kind:             store.TaskMessageKindQuestion,
		BodyMarkdown:     "Приватный вопрос только для admin-1",
	}, nil); err != nil {
		t.Fatal(err)
	}

	// Регистрируем спецификацию OpenSpec через материал с <script> в теле для проверки экранирования.
	mat, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/action-pages/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/sdd-harness/specs/action-pages",
		Title:       "Action Pages & Unified Hub",
		BodyText:    "## Требования\n\nБезопасный текст <script>alert(1)</script>.",
	})
	if err != nil {
		t.Fatal(err)
	}
	specRec, _, err := repo.UpsertSpec(ctx, "action-pages", "Action Pages & Unified Hub", mat.ID, mat.BlobSHA256)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ApproveSpec(ctx, specRec.Slug, specRec.CurrentSHA256, specRec.Revision, "admin-1"); err != nil {
		t.Fatal(err)
	}

	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// 1. GET / -> 302 Found на /inbox с Cache-Control: no-store.
	respRoot, err := noRedirect.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	respRoot.Body.Close()
	if respRoot.StatusCode != http.StatusFound || respRoot.Header.Get("Location") != "/inbox" || respRoot.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("expected 302 -> /inbox with no-store on GET /, got %d loc=%q cc=%q", respRoot.StatusCode, respRoot.Header.Get("Location"), respRoot.Header.Get("Cache-Control"))
	}

	// 2. Неавторизованные GET /tasks, /specs, /specs/action-pages и /specs/no-such-spec рендерят loginPageTmpl без утечки данных и existence oracle.
	for _, path := range []string{"/tasks", "/specs", "/specs/action-pages", "/specs/no-such-spec"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		body := string(raw)
		if resp.StatusCode != http.StatusOK || !strings.Contains(body, `id="login-form"`) || strings.Contains(body, "Главная задача") || strings.Contains(body, "Action Pages &amp; Unified Hub") {
			t.Fatalf("unauthenticated %s must show login form without data leak, status=%d body=%s", path, resp.StatusCode, body)
		}
		if resp.Header.Get("Content-Security-Policy") != actionPageCSP || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("missing security headers on %s: csp=%q cc=%q", path, resp.Header.Get("Content-Security-Policy"), resp.Header.Get("Cache-Control"))
		}
	}

	getWithCookie := func(path string, cookie *http.Cookie) (int, http.Header, string) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, resp.Header, string(raw)
	}

	adminCookie, _ := loginCookieSession(t, ts.URL, "admin-tok")
	dev2Cookie, _ := loginCookieSession(t, ts.URL, "dev2-tok")

	// 3. /inbox?scope=mine и scope=waiting показывают только открытые страницы; /inbox?scope=all (HTML и JSON) показывает и отвеченные (с ACL).
	codeMine, _, htmlMine := getWithCookie("/inbox?scope=mine", adminCookie)
	if codeMine != http.StatusOK || !strings.Contains(htmlMine, openPage.ID) || strings.Contains(htmlMine, answeredTeam.ID) {
		t.Fatalf("scope=mine should show open page and hide answered page, code=%d", codeMine)
	}
	dev1Cookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")
	codeWait, _, htmlWait := getWithCookie("/inbox?scope=waiting", dev1Cookie)
	if codeWait != http.StatusOK || !strings.Contains(htmlWait, openPage.ID) || strings.Contains(htmlWait, answeredTeam.ID) {
		t.Fatalf("scope=waiting should show open page and hide answered page, code=%d", codeWait)
	}

	codeAllAdmin, hdrAllAdmin, htmlAllAdmin := getWithCookie("/inbox?scope=all", adminCookie)
	for _, want := range []string{openPage.ID, answeredTeam.ID, answeredRestricted.ID, "Отвечен", "Ответил Lead: Принято", `href="/tasks"`, `href="/specs"`} {
		if codeAllAdmin != http.StatusOK || !strings.Contains(htmlAllAdmin, want) {
			t.Fatalf("expected %q in admin /inbox?scope=all (code=%d):\n%s", want, codeAllAdmin, htmlAllAdmin)
		}
	}
	if hdrAllAdmin.Get("Content-Security-Policy") != actionPageCSP || hdrAllAdmin.Get("Cache-Control") != "no-store" {
		t.Fatalf("missing security headers on /inbox?scope=all")
	}
	if strings.Contains(htmlAllAdmin, "Внутренний комментарий не для списка") {
		t.Fatalf("raw response comment must not appear in inbox list")
	}

	// JSON GET /api/v1/inbox?scope=all: response_summary + ACL для dev-2.
	reqAPIAdmin, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/inbox?scope=all", nil)
	reqAPIAdmin.Header.Set("Authorization", "Bearer admin-tok")
	respAPIAdmin, err := http.DefaultClient.Do(reqAPIAdmin)
	if err != nil {
		t.Fatal(err)
	}
	rawAPIAdmin, _ := io.ReadAll(respAPIAdmin.Body)
	respAPIAdmin.Body.Close()
	if respAPIAdmin.StatusCode != http.StatusOK || !strings.Contains(string(rawAPIAdmin), `"response_summary":"Ответил Lead: Принято"`) || !strings.Contains(string(rawAPIAdmin), answeredRestricted.ID) {
		t.Fatalf("expected answered pages and response_summary in admin JSON /api/v1/inbox?scope=all: %d %s", respAPIAdmin.StatusCode, string(rawAPIAdmin))
	}

	reqAPIDev2, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/inbox?scope=all", nil)
	reqAPIDev2.Header.Set("Authorization", "Bearer dev2-tok")
	respAPIDev2, err := http.DefaultClient.Do(reqAPIDev2)
	if err != nil {
		t.Fatal(err)
	}
	rawAPIDev2, _ := io.ReadAll(respAPIDev2.Body)
	respAPIDev2.Body.Close()
	if respAPIDev2.StatusCode != http.StatusOK || !strings.Contains(string(rawAPIDev2), answeredTeam.ID) || strings.Contains(string(rawAPIDev2), answeredRestricted.ID) {
		t.Fatalf("dev-2 JSON /api/v1/inbox?scope=all ACL mismatch: %d %s", respAPIDev2.StatusCode, string(rawAPIDev2))
	}

	// dev-2 в /inbox?scope=all видит командную отвеченную страницу, но НЕ видит restricted-страницу!
	codeAllDev2, _, htmlAllDev2 := getWithCookie("/inbox?scope=all", dev2Cookie)
	if codeAllDev2 != http.StatusOK || !strings.Contains(htmlAllDev2, answeredTeam.ID) || strings.Contains(htmlAllDev2, answeredRestricted.ID) || strings.Contains(htmlAllDev2, "Секретный отчет restricted") {
		t.Fatalf("dev-2 /inbox?scope=all ACL mismatch, code=%d body=%s", codeAllDev2, htmlAllDev2)
	}

	// Фильтр по задаче /inbox?scope=all&task_id=... показывает бейдж фильтра и кнопку сброса.
	codeFilt, _, htmlFilt := getWithCookie("/inbox?scope=all&task_id="+task1.ID, dev2Cookie)
	if codeFilt != http.StatusOK || !strings.Contains(htmlFilt, "Фильтр по задаче: SDD-5") || !strings.Contains(htmlFilt, "Сбросить фильтр") {
		t.Fatalf("expected task filter indicator and reset link on /inbox?scope=all&task_id=..., code=%d", codeFilt)
	}

	// 4. GET /tasks показывает все задачи (включая тихую SDD-6 без сообщений), ссылку на /reviews/{id}?snapshot=... и ACL-безопасные счетчики (Страниц + Сообщений без эхо-дублей).
	wfPending, _ := repo.ReadWorkflow(ctx, task1.ID)
	preview, _ := decisionBody(task1.ID, wfPending)
	wantReviewPath := "/reviews/" + task1.ID + "?snapshot=" + store.HashBytes([]byte(preview))

	codeTasksDev2, hdrTasks, htmlTasksDev2 := getWithCookie("/tasks", dev2Cookie)
	for _, want := range []string{"SDD-5", "SDD-6", "Тихая задача без сообщений", "/tasks/" + task1.ID, "/tasks/" + taskQuiet.ID, "/inbox?scope=all&amp;task_id=" + task1.ID, wantReviewPath, "Страниц: 2", "Сообщений: 0"} {
		if codeTasksDev2 != http.StatusOK || !strings.Contains(htmlTasksDev2, want) {
			t.Fatalf("expected %q in dev-2 /tasks (code=%d):\n%s", want, codeTasksDev2, htmlTasksDev2)
		}
	}
	if hdrTasks.Get("Content-Security-Policy") != actionPageCSP || hdrTasks.Get("Cache-Control") != "no-store" {
		t.Fatalf("missing security headers on /tasks")
	}
	// У admin-1 по SDD-5 видны все 3 страницы и 1 сообщение (restricted question, без эхо-дублей ActionPage).
	_, _, htmlTasksAdmin := getWithCookie("/tasks", adminCookie)
	if !strings.Contains(htmlTasksAdmin, "Страниц: 3") || !strings.Contains(htmlTasksAdmin, "Сообщений: 1") {
		t.Fatalf("expected admin-1 to see 3 pages and 1 message on SDD-5 in /tasks:\n%s", htmlTasksAdmin)
	}

	// 5. Единая верхняя навигация .ctx-topnav присутствует на всех SSR-страницах (/inbox, /tasks, /proposals, /specs, /specs/{slug}, /tasks/{id}, /pages/{id}, /reviews/{id}, /review/{id}).
	for _, path := range []string{"/inbox", "/tasks", "/proposals", "/specs", "/specs/action-pages", "/tasks/" + task1.ID, "/pages/" + openPage.ID, wantReviewPath, "/review/" + task1.ID + "?snapshot=" + store.HashBytes([]byte(preview))} {
		codeNav, _, bodyNav := getWithCookie(path, adminCookie)
		for _, navLink := range []string{`class="ctx-sidebar `, `href="/inbox"`, `href="/tasks"`, `href="/proposals"`, `href="/specs"`} {
			if codeNav != http.StatusOK || !strings.Contains(bodyNav, navLink) {
				t.Fatalf("expected topnav %q on %s (code=%d)", navLink, path, codeNav)
			}
		}
	}

	// 6. GET /specs и GET /specs/action-pages безопасно рендерят спецификации и экранируют <script>.
	codeSpecs, hdrSpecs, htmlSpecs := getWithCookie("/specs", dev2Cookie)
	if codeSpecs != http.StatusOK || !strings.Contains(htmlSpecs, "/specs/action-pages") || !strings.Contains(htmlSpecs, "Action Pages &amp; Unified Hub") || !strings.Contains(htmlSpecs, "rev 2") {
		t.Fatalf("unexpected /specs output (code=%d):\n%s", codeSpecs, htmlSpecs)
	}
	if hdrSpecs.Get("Content-Security-Policy") != actionPageCSP || hdrSpecs.Get("Cache-Control") != "no-store" {
		t.Fatalf("missing security headers on /specs")
	}
	codeSpecDetail, hdrSpecDetail, htmlSpecDetail := getWithCookie("/specs/action-pages", dev2Cookie)
	if codeSpecDetail != http.StatusOK || !strings.Contains(htmlSpecDetail, "Безопасный текст") || strings.Contains(htmlSpecDetail, "<script>alert(1)</script>") || !strings.Contains(htmlSpecDetail, `href="/specs"`) {
		t.Fatalf("unexpected /specs/action-pages output (code=%d):\n%s", codeSpecDetail, htmlSpecDetail)
	}
	if hdrSpecDetail.Get("Content-Security-Policy") != actionPageCSP || hdrSpecDetail.Get("Cache-Control") != "no-store" {
		t.Fatalf("missing security headers on /specs/action-pages")
	}
	// Несуществующая спецификация -> 404; некорректные и URL-encoded slug -> 400.
	if code404, _, _ := getWithCookie("/specs/no-such-spec", dev2Cookie); code404 != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown spec slug, got %d", code404)
	}
	for _, badPath := range []string{"/specs/" + url.PathEscape("bad..slug"), "/specs/bad%2Fslug", "/specs/bad%2e%2eslug"} {
		if code400, _, _ := getWithCookie(badPath, dev2Cookie); code400 != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid spec slug %s, got %d", badPath, code400)
		}
	}

	// 7. Отозванный материал спецификации (RevokeMaterial) не отдается через /specs/{slug} (404).
	if err := repo.RevokeMaterial(ctx, mat.ID); err != nil {
		t.Fatal(err)
	}
	if codeRevoked, _, _ := getWithCookie("/specs/action-pages", dev2Cookie); codeRevoked != http.StatusNotFound {
		t.Fatalf("expected 404 on /specs/action-pages after source material revoked, got %d", codeRevoked)
	}
}
