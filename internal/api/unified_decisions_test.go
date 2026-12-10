package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type toggleFailOV struct {
	failNext atomic.Bool
	puts     atomic.Int32
}

func (f *toggleFailOV) Health(context.Context) error { return nil }
func (f *toggleFailOV) PutResource(_ context.Context, _, _, _ string, _ map[string]any) error {
	if f.failNext.Load() {
		return errors.New("openviking temporary outage")
	}
	f.puts.Add(1)
	return nil
}

func TestUnifiedDecisionPagesProposalAndSpecApprovalWithFailClosedOV(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	ov := &toggleFailOV{}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, OV: ov, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Создаем pending proposal и открываем Decision Page (идемпотентная дедупликация по kind+target_id).
	pr, err := repo.CreateProposal(ctx, "", "dev-1", contracts.ProposalDecision, "Use PG17", "Team uses PostgreSQL 17 everywhere.")
	if err != nil {
		t.Fatal(err)
	}
	openDecision := func(path, token string) (int, store.ActionPage) {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Page store.ActionPage `json:"page"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out.Page
	}

	c1, page1 := openDecision("/api/v1/proposals/"+pr.ID+"/decision-page", "dev1-tok")
	c2, page2 := openDecision("/api/v1/proposals/"+pr.ID+"/decision-page", "admin-tok")
	if c1 != http.StatusOK || c2 != http.StatusOK || page1.ID == "" || page1.ID != page2.ID || page1.Kind != store.ActionPageKindProposalApprove {
		t.Fatalf("expected deduplicated proposal_approve decision page, got c1=%d c2=%d p1=%+v p2=%+v", c1, c2, page1, page2)
	}

	// 2. Member НЕ может утвердить proposal через /pages/{id}/respond (403).
	devCookie, devCSRF := loginCookieSession(t, ts.URL, "dev1-tok")
	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	respond := func(page store.ActionPage, cookie *http.Cookie, csrf, optID string) int {
		form := url.Values{"_csrf": {csrf}, "page_sha256": {page.ContentSHA256}, "option_id": {optID}}
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+page.ID+"/respond", strings.NewReader(form.Encode()))
		req.AddCookie(cookie)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := respond(page1, devCookie, devCSRF, "approve"); code != http.StatusForbidden {
		t.Fatalf("expected 403 for member approving proposal_approve page, got %d", code)
	}

	// 3. При ошибке OpenViking возвращается 502, а страница остается open для безопасного повтора!
	ov.failNext.Store(true)
	if code := respond(page1, adminCookie, adminCSRF, "approve"); code != http.StatusBadGateway {
		t.Fatalf("expected 502 when OpenViking fails, got %d", code)
	}
	stillOpen, err := repo.GetActionPage(ctx, page1.ID)
	if err != nil || stillOpen.Status != store.ActionPageStatusOpen {
		t.Fatalf("expected page to remain open after OV failure, got %+v err=%v", stillOpen, err)
	}

	// 4. Повтор после восстановления OpenViking переводит и proposal в approved, и страницу в answered.
	ov.failNext.Store(false)
	if code := respond(page1, adminCookie, adminCSRF, "approve"); code != http.StatusOK {
		t.Fatalf("expected 200 on retry approve, got %d", code)
	}
	gotPr, _ := repo.GetProposal(ctx, pr.ID)
	gotPage, _ := repo.GetActionPage(ctx, page1.ID)
	if gotPr.Status != contracts.ProposalApproved || gotPage.Status != store.ActionPageStatusAnswered || ov.puts.Load() == 0 {
		t.Fatalf("expected approved proposal and answered page, pr=%+v page=%+v puts=%d", gotPr, gotPage, ov.puts.Load())
	}

	// 5. Draft spec -> Decision Page spec_approve -> admin approve -> spec approved, плюс /proposals SSR со строгим CSP.
	mat, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/demo/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Capability: demo",
		BodyText:    "# Capability: demo\n\n## Requirements\n\nBody text.",
	})
	if err != nil {
		t.Fatal(err)
	}
	sp, _, err := repo.UpsertSpec(ctx, "demo", "Capability: demo", mat.ID, mat.BlobSHA256)
	if err != nil {
		t.Fatal(err)
	}
	cs, specPage := openDecision("/api/v1/specs/demo/decision-page", "admin-tok")
	if cs != http.StatusOK || specPage.Kind != store.ActionPageKindSpecApprove || specPage.TargetRevision != sp.Revision {
		t.Fatalf("expected spec_approve page, code=%d page=%+v", cs, specPage)
	}
	if code := respond(specPage, adminCookie, adminCSRF, "approve"); code != http.StatusOK {
		t.Fatalf("expected 200 on spec approve, got %d", code)
	}
	gotSpec, _ := repo.GetSpecBySlug(ctx, "demo")
	if gotSpec.Status != contracts.SpecApproved {
		t.Fatalf("expected spec approved, got %+v", gotSpec)
	}

	// 6. GET /proposals рендерится из embed.FS со строгим CSP.
	reqProp, _ := http.NewRequest(http.MethodGet, ts.URL+"/proposals", nil)
	reqProp.AddCookie(adminCookie)
	respProp, err := http.DefaultClient.Do(reqProp)
	if err != nil {
		t.Fatal(err)
	}
	rawProp, _ := io.ReadAll(respProp.Body)
	respProp.Body.Close()
	if respProp.StatusCode != http.StatusOK || respProp.Header.Get("Content-Security-Policy") != actionPageCSP || !strings.Contains(string(rawProp), "Use PG17") {
		t.Fatalf("unexpected /proposals response: code=%d csp=%q", respProp.StatusCode, respProp.Header.Get("Content-Security-Policy"))
	}
}

func TestInboxSQLACLBeforeLimitSearchQAndSpecH1Dedup(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Создаем старую страницу для dev-1, а затем 210 НОВЫХ restricted-страниц чужих акторов (admin-1 -> dev-2).
	// Благодаря SQL/store ACL ДО LIMIT страница dev-1 НЕ вытесняется!
	oldTime := time.Now().UTC().Add(-2 * time.Hour)
	targetPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:        "admin-1",
		RecipientActorID: "dev-1",
		Audience:         store.AudienceRestricted,
		Title:            "Старый важный вопрос для dev-1",
		BodyMarkdown:     "Текст вопроса",
		Mode:             store.ActionPageModeConfirm,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
		CreatedAt:        oldTime,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 210 {
		_, _, err := repo.CreateActionPage(ctx, store.ActionPage{
			CreatedBy:        "admin-1",
			RecipientActorID: "dev-2",
			Audience:         store.AudienceRestricted,
			Title:            fmt.Sprintf("Чужой секретный запрос %d", i),
			BodyMarkdown:     "Скрытый текст",
			Mode:             store.ActionPageModeConfirm,
			Options:          []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
			CreatedAt:        time.Now().UTC().Add(time.Duration(i) * time.Second),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	reqPages, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/pages?limit=10", nil)
	reqPages.Header.Set("Authorization", "Bearer dev1-tok")
	respPages, err := http.DefaultClient.Do(reqPages)
	if err != nil {
		t.Fatal(err)
	}
	rawPages, _ := io.ReadAll(respPages.Body)
	respPages.Body.Close()
	if respPages.StatusCode != http.StatusOK || !strings.Contains(string(rawPages), targetPage.ID) {
		t.Fatalf("SQL ACL failed: 210 чужих restricted страниц вытеснили страницу dev-1: code=%d body=%s", respPages.StatusCode, string(rawPages))
	}

	// 2. Поиск q в /inbox: совпадение по старой реплике, регистронезависимо, с учетом ACL, вкладки и задачи.
	taskA, _ := repo.CreateTask(ctx, store.CreateTaskInput{TicketKey: "SDD-50", Title: "Searchable Task", CreatedBy: "dev-1"})
	taskB, _ := repo.CreateTask(ctx, store.CreateTaskInput{TicketKey: "SDD-51", Title: "Other Task", CreatedBy: "dev-2"})

	oldMsg, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           taskA.ID,
		AuthorActorID:    "admin-1",
		AuthorKind:       store.TaskMessageAuthorHuman,
		RecipientActorID: "dev-1",
		Audience:         store.AudienceTeam,
		Kind:             store.TaskMessageKindQuestion,
		BodyMarkdown:     "Нужно проверить УникальныйТокенПоиска в модуле кэша",
		CreatedAt:        oldTime,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Более свежее сообщение без искомого слова.
	_, _, _ = repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           taskA.ID,
		AuthorActorID:    "admin-1",
		AuthorKind:       store.TaskMessageAuthorHuman,
		RecipientActorID: "dev-1",
		Audience:         store.AudienceTeam,
		Kind:             store.TaskMessageKindReply,
		BodyMarkdown:     "Поздний обычный комментарий",
		CreatedAt:        time.Now().UTC(),
	}, nil)
	// Закрытое чужое сообщение с тем же словом (не должно раскрываться dev-1).
	_, _, _ = repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           taskB.ID,
		AuthorActorID:    "admin-1",
		AuthorKind:       store.TaskMessageAuthorHuman,
		RecipientActorID: "dev-2",
		Audience:         store.AudienceRestricted,
		Kind:             store.TaskMessageKindQuestion,
		BodyMarkdown:     "ЧужойСекретДляПоиска только для dev-2",
	}, nil)

	dev1Cookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")
	getHTML := func(path string) string {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(dev1Cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status %d", path, resp.StatusCode)
		}
		return string(raw)
	}

	// Регистронезависимый поиск по старой реплике ведет прямо на якорь #msg-<oldMsg.ID> и сохраняет q в ссылках вкладок.
	htmlMatch := getHTML("/inbox?scope=mine&task_id=" + taskA.ID + "&q=" + url.QueryEscape("уникальныйтокенпоиска"))
	for _, want := range []string{
		"/tasks/" + taskA.ID + "#msg-" + oldMsg.ID,
		"УникальныйТокенПоиска",
		"Сбросить",
		"scope=waiting",
		"task_id=" + taskA.ID,
	} {
		if !strings.Contains(htmlMatch, want) {
			t.Fatalf("expected %q in search /inbox HTML:\n%s", want, htmlMatch)
		}
	}

	// Поиск по чужой restricted-реплике дает пустой результат "Ничего не найдено" и НЕ раскрывает совпадение.
	htmlEmpty := getHTML("/inbox?scope=all&q=" + url.QueryEscape("ЧужойСекретДляПоиска"))
	if !strings.Contains(htmlEmpty, "Ничего не найдено") || !strings.Contains(htmlEmpty, "Сбросить") || strings.Contains(htmlEmpty, taskB.ID) {
		t.Fatalf("expected empty ACL-safe search result, got:\n%s", htmlEmpty)
	}

	// 3. /specs/{slug}: совпадающий начальный H1 показывается один раз, отличающийся сохраняется, источник не мутируется.
	matSame, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/same-h1/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Capability: action-pages",
		BodyText:    "# Capability: action-pages\n\n## Requirements\n\nContent here.",
	})
	_, _, _ = repo.UpsertSpec(ctx, "same-h1", "Capability: action-pages", matSame.ID, matSame.BlobSHA256)
	htmlSame := getHTML("/specs/same-h1")
	bodyStart := strings.Index(htmlSame, `<div class="ctx-body rounded-xl`)
	if bodyStart < 0 {
		t.Fatalf("expected .ctx-body rounded-xl in /specs/same-h1:\n%s", htmlSame)
	}
	bodySection := htmlSame[bodyStart:]
	if endIdx := strings.Index(bodySection, `</div>`); endIdx >= 0 {
		bodySection = bodySection[:endIdx]
	}
	if strings.Contains(bodySection, "Capability: action-pages") {
		t.Fatalf("expected duplicate leading H1 stripped in /specs/same-h1 body:\n%s", bodySection)
	}
	if !strings.Contains(bodySection, "Requirements") || !strings.Contains(bodySection, "Content here.") {
		t.Fatalf("expected body content preserved in /specs/same-h1")
	}
	storedSame, _ := repo.GetSpecBySlug(ctx, "same-h1")
	if !strings.HasPrefix(storedSame.BodyText, "# Capability: action-pages") {
		t.Fatalf("expected stored spec.BodyText untouched, got %q", storedSame.BodyText)
	}

	matDiff, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/diff-h1/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Spec Title",
		BodyText:    "# Different Heading\n\nBody.",
	})
	_, _, _ = repo.UpsertSpec(ctx, "diff-h1", "Spec Title", matDiff.ID, matDiff.BlobSHA256)
	htmlDiff := getHTML("/specs/diff-h1")
	if !strings.Contains(htmlDiff, "<h1>Different Heading</h1>") {
		t.Fatalf("expected differing H1 preserved in /specs/diff-h1:\n%s", htmlDiff)
	}
}

func TestWave3SecurityAndEdgeCases(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})

	ov := &toggleFailOV{}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, OV: ov, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. POST /api/v1/pages запрещает ручное создание governance decision pages (kind=proposal_approve|spec_approve или target_id).
	for _, payload := range []string{
		`{"kind":"proposal_approve","target_id":"p1","title":"Spoof","body_markdown":"Body","mode":"single","options":[{"id":"approve","label":"OK"}]}`,
		`{"kind":"question","target_id":"p1","title":"Spoof2","body_markdown":"Body","mode":"single","options":[{"id":"ok","label":"OK"}]}`,
	} {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pages", strings.NewReader(payload))
		req.Header.Set("Authorization", "Bearer dev1-tok")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 blocking governance spoof payload %s, got %d", payload, resp.StatusCode)
		}
	}

	// 2. HTML POST /proposals/{id}/open-decision отклоняет CSRF в query string, принимает в теле формы,
	// а не-админ видит read-only страницу согласования (CanRespond=false).
	pr, err := repo.CreateProposal(ctx, "", "dev-1", contracts.ProposalNote, "Cyrillic Reject Test", "Body")
	if err != nil {
		t.Fatal(err)
	}
	devCookie, devCSRF := loginCookieSession(t, ts.URL, "dev1-tok")
	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	noRedirectClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// CSRF только в query string -> 403.
	reqBadCSRF, _ := http.NewRequest(http.MethodPost, ts.URL+"/proposals/"+pr.ID+"/open-decision?csrf_token="+url.QueryEscape(devCSRF), nil)
	reqBadCSRF.AddCookie(devCookie)
	respBadCSRF, err := noRedirectClient.Do(reqBadCSRF)
	if err != nil {
		t.Fatal(err)
	}
	respBadCSRF.Body.Close()
	if respBadCSRF.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for query-string CSRF token, got %d", respBadCSRF.StatusCode)
	}

	// CSRF в POST form body -> 303 redirect на /pages/{id}.
	formOpen := url.Values{"csrf_token": {devCSRF}}
	reqGoodOpen, _ := http.NewRequest(http.MethodPost, ts.URL+"/proposals/"+pr.ID+"/open-decision", strings.NewReader(formOpen.Encode()))
	reqGoodOpen.AddCookie(devCookie)
	reqGoodOpen.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	respGoodOpen, err := noRedirectClient.Do(reqGoodOpen)
	if err != nil {
		t.Fatal(err)
	}
	loc := respGoodOpen.Header.Get("Location")
	respGoodOpen.Body.Close()
	if respGoodOpen.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/pages/") {
		t.Fatalf("expected 303 redirect to /pages/{id}, got %d loc=%q", respGoodOpen.StatusCode, loc)
	}
	pageID := strings.TrimPrefix(loc, "/pages/")

	// Member открывает HTML страницу -> видит read-only предупреждение, а не активную форму.
	reqHTML, _ := http.NewRequest(http.MethodGet, ts.URL+loc, nil)
	reqHTML.AddCookie(devCookie)
	respHTML, err := http.DefaultClient.Do(reqHTML)
	if err != nil {
		t.Fatal(err)
	}
	rawPageHTML, _ := io.ReadAll(respHTML.Body)
	respHTML.Body.Close()
	if !strings.Contains(string(rawPageHTML), "Для согласования требуется роль администратора.") {
		t.Fatalf("expected admin-only read-only banner for member on governance page")
	}

	// В /api/v1/inbox: governance page в "mine" видна admin, а для non-admin создателя -- в "waiting" (не в "mine").
	fetchInbox := func(tok, q string) []InboxItem {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/inbox?"+q, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Items []InboxItem `json:"items"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out.Items
	}
	adminMine := fetchInbox("admin-tok", "scope=mine")
	foundForAdmin := false
	for _, it := range adminMine {
		if it.ID == pageID {
			foundForAdmin = true
		}
	}
	if !foundForAdmin {
		t.Fatalf("expected governance decision page %s in admin mine inbox", pageID)
	}
	devWaiting := fetchInbox("dev1-tok", "scope=waiting")
	foundInDevWaiting := false
	for _, it := range devWaiting {
		if it.ID == pageID {
			foundInDevWaiting = true
		}
	}
	if !foundInDevWaiting {
		t.Fatalf("expected governance decision page %s in creator dev-1 waiting inbox", pageID)
	}

	// 3. Admin отклоняет proposal через /pages/{id}/respond с длинным кириллическим комментарием (>160 рун, без порчи UTF-8).
	pageObj, _ := repo.GetActionPage(ctx, pageID)
	longCyrillic := strings.Repeat("Кириллица ", 25)
	rejectForm := url.Values{
		"_csrf":       {adminCSRF},
		"page_sha256": {pageObj.ContentSHA256},
		"option_id":   {"reject"},
		"comment":     {longCyrillic},
	}
	reqRej, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+pageID+"/respond", strings.NewReader(rejectForm.Encode()))
	reqRej.AddCookie(adminCookie)
	reqRej.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqRej.Header.Set("Accept", "application/json")
	respRej, err := http.DefaultClient.Do(reqRej)
	if err != nil {
		t.Fatal(err)
	}
	respRej.Body.Close()
	if respRej.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on proposal reject via decision page, got %d", respRej.StatusCode)
	}
	gotPr, _ := repo.GetProposal(ctx, pr.ID)
	if gotPr.Status != contracts.ProposalRejected || !strings.HasSuffix(gotPr.Reason, "...") {
		t.Fatalf("expected rejected proposal with UTF-8 truncated reason, got %+v", gotPr)
	}

	// 4. Stale spec revision: открытие новой Decision Page после обновления spec автоматически закрывает старую (без deadlock),
	// а выбор request_changes оставляет спецификацию в draft.
	mat1, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/evolving/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Evolving Spec",
		BodyText:    "# Evolving Spec\n\nRev 1.",
	})
	_, _, _ = repo.UpsertSpec(ctx, "evolving", "Evolving Spec", mat1.ID, mat1.BlobSHA256)
	openSpec := func() store.ActionPage {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/specs/evolving/decision-page", nil)
		req.Header.Set("Authorization", "Bearer admin-tok")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Page store.ActionPage `json:"page"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("open spec decision page status %d", resp.StatusCode)
		}
		return out.Page
	}
	spPage1 := openSpec()
	// Обновляем спецификацию до rev 2.
	mat2, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/evolving/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Evolving Spec",
		BodyText:    "# Evolving Spec\n\nRev 2 updated.",
	})
	_, _, _ = repo.UpsertSpec(ctx, "evolving", "Evolving Spec", mat2.ID, mat2.BlobSHA256)

	// Проверка UX устаревшей открытой страницы spec_approve до ее автозакрытия:
	// 1) GET /pages/{id} показывает StaleVersion-баннер и прямую ссылку на /specs/evolving.
	staleGetReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/pages/"+spPage1.ID, nil)
	staleGetReq.AddCookie(adminCookie)
	staleGetResp, err := http.DefaultClient.Do(staleGetReq)
	if err != nil {
		t.Fatal(err)
	}
	staleGetBody, _ := io.ReadAll(staleGetResp.Body)
	staleGetResp.Body.Close()
	if staleGetResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on stale spec_approve GET, got %d", staleGetResp.StatusCode)
	}
	if !strings.Contains(string(staleGetBody), "rev 1") || !strings.Contains(string(staleGetBody), "rev 2") || !strings.Contains(string(staleGetBody), "/specs/evolving") {
		t.Fatalf("expected stale spec_approve GET to show rev 1/rev 2 notice and /specs/evolving link")
	}

	// 2) HTML POST /pages/{id}/respond возвращает русскоязычное сообщение и ссылку /specs/evolving без сырого "spec revision or sha256 mismatch".
	staleForm := url.Values{
		"_csrf":       {adminCSRF},
		"page_sha256": {spPage1.ContentSHA256},
		"option_id":   {"approve"},
	}
	staleHTMLReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+spPage1.ID+"/respond", strings.NewReader(staleForm.Encode()))
	staleHTMLReq.AddCookie(adminCookie)
	staleHTMLReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	staleHTMLResp, err := http.DefaultClient.Do(staleHTMLReq)
	if err != nil {
		t.Fatal(err)
	}
	staleHTMLBody, _ := io.ReadAll(staleHTMLResp.Body)
	staleHTMLResp.Body.Close()
	if staleHTMLResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on stale spec_approve HTML POST, got %d", staleHTMLResp.StatusCode)
	}
	if strings.Contains(string(staleHTMLBody), "spec revision or sha256 mismatch") {
		t.Fatalf("expected localized Russian error in HTML response, got raw English error")
	}
	if !strings.Contains(string(staleHTMLBody), "Спецификация обновилась") || !strings.Contains(string(staleHTMLBody), "/specs/evolving") {
		t.Fatalf("expected Russian stale-spec error and /specs/evolving link in HTML response")
	}

	// 3) JSON POST /pages/{id}/respond сохраняет 409 Conflict и "spec revision or sha256 mismatch".
	staleJSONReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+spPage1.ID+"/respond", strings.NewReader(staleForm.Encode()))
	staleJSONReq.AddCookie(adminCookie)
	staleJSONReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	staleJSONReq.Header.Set("Accept", "application/json")
	staleJSONResp, err := http.DefaultClient.Do(staleJSONReq)
	if err != nil {
		t.Fatal(err)
	}
	staleJSONBody, _ := io.ReadAll(staleJSONResp.Body)
	staleJSONResp.Body.Close()
	if staleJSONResp.StatusCode != http.StatusConflict || !strings.Contains(string(staleJSONBody), "spec revision or sha256 mismatch") {
		t.Fatalf("expected JSON 409 with spec revision or sha256 mismatch, got %d: %s", staleJSONResp.StatusCode, string(staleJSONBody))
	}

	spPage2 := openSpec()
	if spPage2.ID == spPage1.ID || spPage2.TargetRevision != 2 {
		t.Fatalf("expected new decision page for rev 2, p1=%s p2=%+v", spPage1.ID, spPage2)
	}
	closedOld, _ := repo.GetActionPage(ctx, spPage1.ID)
	if closedOld.Status != store.ActionPageStatusClosed {
		t.Fatalf("expected stale spec decision page %s auto-closed, got %s", spPage1.ID, closedOld.Status)
	}
	// request_changes закрывает страницу как answered, но оставляет spec в draft.
	rcForm := url.Values{
		"_csrf":       {adminCSRF},
		"page_sha256": {spPage2.ContentSHA256},
		"option_id":   {"request_changes"},
		"comment":     {"Уточнить сценарий"},
	}
	reqRC, _ := http.NewRequest(http.MethodPost, ts.URL+"/pages/"+spPage2.ID+"/respond", strings.NewReader(rcForm.Encode()))
	reqRC.AddCookie(adminCookie)
	reqRC.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqRC.Header.Set("Accept", "application/json")
	respRC, err := http.DefaultClient.Do(reqRC)
	if err != nil {
		t.Fatal(err)
	}
	respRC.Body.Close()
	if respRC.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on request_changes, got %d", respRC.StatusCode)
	}
	gotEvSpec, _ := repo.GetSpecBySlug(ctx, "evolving")
	if gotEvSpec.Status != contracts.SpecDraft {
		t.Fatalf("expected spec to remain draft after request_changes, got %s", gotEvSpec.Status)
	}

	// 5. /inbox UI: заголовок "Входящие", aria-label, невалидный task_id, исходящее "Личное обращение",
	// и поиск q по ключу задачи сохраняет якорный вопрос для вкладки mine.
	taskKeyMatch, _ := repo.CreateTask(ctx, store.CreateTaskInput{TicketKey: "SDD-777", Title: "KeyOnly Task", CreatedBy: "dev-1"})
	qMsg, _, _ := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           taskKeyMatch.ID,
		AuthorActorID:    "dev-1",
		AuthorKind:       store.TaskMessageAuthorHuman,
		RecipientActorID: "dev-2",
		Audience:         store.AudienceTeam,
		Kind:             store.TaskMessageKindQuestion,
		BodyMarkdown:     "Первоначальный вопрос без ключа",
		CreatedAt:        time.Now().UTC().Add(-10 * time.Minute),
	}, nil)
	_, _, _ = repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        taskKeyMatch.ID,
		AuthorActorID: "admin-1",
		AuthorKind:    store.TaskMessageAuthorHuman,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindReply,
		BodyMarkdown:  "Посторонняя поздняя заметка",
		CreatedAt:     time.Now().UTC(),
	}, nil)

	getDevHTML := func(path string) string {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(devCookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return string(raw)
	}
	htmlWaiting := getDevHTML("/inbox?scope=waiting&q=SDD-777")
	for _, want := range []string{
		">Входящие</span>",
		`<h1>Входящие</h1>`,
		`aria-label="Поиск по почте"`,
		"Личное обращение",
		"/tasks/" + taskKeyMatch.ID + "#msg-" + qMsg.ID,
	} {
		if !strings.Contains(htmlWaiting, want) {
			t.Fatalf("expected %q in waiting inbox HTML:\n%s", want, htmlWaiting)
		}
	}
	htmlBadTask := getDevHTML("/inbox?scope=all&task_id=not-a-uuid")
	if !strings.Contains(htmlBadTask, "Некорректный фильтр по задаче") || !strings.Contains(htmlBadTask, "Сбросить фильтр задачи") {
		t.Fatalf("expected invalid task_id banner with reset link, got:\n%s", htmlBadTask)
	}
}

func TestStripDuplicateLeadingH1EdgeCases(t *testing.T) {
	cases := []struct {
		name  string
		title string
		body  string
		want  string
	}{
		{
			name:  "matching ATX with BOM",
			title: "Capability: action-pages",
			body:  "\uFEFF# Capability: action-pages\n\n## Requirements\nBody",
			want:  "## Requirements\nBody",
		},
		{
			name:  "matching ATX with inline code",
			title: "Capability: action-pages",
			body:  "# Capability: `action-pages`\n\nBody",
			want:  "Body",
		},
		{
			name:  "matching Setext H1",
			title: "Capability: action-pages",
			body:  "Capability: action-pages\n========================\n\n## Requirements",
			want:  "## Requirements",
		},
		{
			name:  "matching C# literal trailing hash",
			title: "C#",
			body:  "# C#\n\nBody",
			want:  "Body",
		},
		{
			name:  "4-space indented code block preserved",
			title: "Spec Title",
			body:  "    # Spec Title\n\nBody",
			want:  "    # Spec Title\n\nBody",
		},
		{
			name:  "missing space after hash is paragraph and preserved",
			title: "Spec Title",
			body:  "#Spec Title\n\nBody",
			want:  "#Spec Title\n\nBody",
		},
		{
			name:  "no H1 preserved",
			title: "Spec Title",
			body:  "## Requirements\n\nBody",
			want:  "## Requirements\n\nBody",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := stripDuplicateLeadingH1(tc.body, tc.title)
			if got != tc.want {
				t.Fatalf("stripDuplicateLeadingH1(%q, %q) = %q, want %q", tc.body, tc.title, got, tc.want)
			}
		})
	}
}
