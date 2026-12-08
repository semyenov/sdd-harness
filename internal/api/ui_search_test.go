package api

import (
	"bytes"
	"context"
	"encoding/json"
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

type spySearchRepo struct {
	*store.MemoryStore
	dataReads atomic.Int64
}

func (s *spySearchRepo) ListActionPages(ctx context.Context, filter store.ActionPageFilter) ([]store.ActionPage, error) {
	s.dataReads.Add(1)
	return s.MemoryStore.ListActionPages(ctx, filter)
}

func (s *spySearchRepo) ListTasks(ctx context.Context, filter store.TaskFilter) ([]contracts.Task, error) {
	s.dataReads.Add(1)
	return s.MemoryStore.ListTasks(ctx, filter)
}

func (s *spySearchRepo) ListSpecs(ctx context.Context) ([]store.SpecRecord, error) {
	s.dataReads.Add(1)
	return s.MemoryStore.ListSpecs(ctx)
}

func (s *spySearchRepo) ListProposals(ctx context.Context, status contracts.ProposalStatus) ([]store.ProposalRecord, error) {
	s.dataReads.Add(1)
	return s.MemoryStore.ListProposals(ctx, status)
}

func loginSessionCookieForToken(t *testing.T, baseURL, token string) *http.Cookie {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, baseURL+"/api/v1/auth/session", bytes.NewBufferString(`{"token":"`+token+`"}`))
	if err != nil {
		t.Fatalf("new login request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do login request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d", resp.StatusCode)
	}
	for _, c := range resp.Cookies() {
		if c.Name == SessionCookieName {
			return c
		}
	}
	t.Fatalf("missing %s cookie in login response", SessionCookieName)
	return nil
}

func TestUISearchAuthBeforeDBAndCookieSessionACL(t *testing.T) {
	mem := store.NewMemoryStore()
	spyRepo := &spySearchRepo{MemoryStore: mem}
	ctx := context.Background()

	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Admin One",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("tok-admin-1"),
		Active:    true,
	})
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-2",
		Name:      "Dev Two",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-dev-2"),
		Active:    true,
	})

	// Задача T1
	task1, err := mem.CreateTask(ctx, store.CreateTaskInput{
		TicketKey:   "SDD-101",
		Title:       "Поиск в палитре",
		Description: "Глобальный поиск из Cmd+K",
		CreatedBy:   "admin-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// Открытая командная страница P_team
	pTeam, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		Kind:         store.ActionPageKindQuestion,
		GateLevel:    store.GateLevelL1,
		TaskID:       task1.ID,
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		Title:        "Палитра: подтвердить макет",
		BodyMarkdown: "Проверьте макет палитры.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage P_team: %v", err)
	}

	// Открытая restricted-страница P_restr (адресована только admin-1)
	pRestr, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		Kind:             store.ActionPageKindQuestion,
		GateLevel:        store.GateLevelL2,
		TaskID:           task1.ID,
		CreatedBy:        "admin-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Секретный токен палитры",
		BodyMarkdown:     "Секретное содержимое.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage P_restr: %v", err)
	}

	// Утвержденная спецификация S1 с активным материалом
	activeMat, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "spec-cmdk-search",
		Title:       "CmdK Search Spec",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/cmdk-search.md",
		BodyText:    "# CmdK\nГлобальный поиск в палитре команд.",
		AbstractL0:  "Поиск в палитре команд",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial active: %v", err)
	}
	s1, _, err := mem.UpsertSpec(ctx, "cmdk-search", "CmdK Search", activeMat.ID, activeMat.BlobSHA256)
	if err != nil {
		t.Fatalf("UpsertSpec S1: %v", err)
	}
	if _, err := mem.ApproveSpec(ctx, s1.Slug, s1.CurrentSHA256, s1.Revision, "admin-1"); err != nil {
		t.Fatalf("ApproveSpec S1: %v", err)
	}

	// Спецификация S_revoked со ссылкой на отозванный материал со словом "палитра"
	revokedMat, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "spec-revoked",
		Title:       "Revoked Material",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/revoked-spec.md",
		BodyText:    "# Revoked\nЗдесь упоминается палитра команд.",
		AbstractL0:  "Отозванная палитра",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial revoked: %v", err)
	}
	if _, _, err := mem.UpsertSpec(ctx, "revoked-spec", "Архивный документ", revokedMat.ID, revokedMat.BlobSHA256); err != nil {
		t.Fatalf("UpsertSpec S_revoked: %v", err)
	}
	if err := mem.RevokeMaterial(ctx, revokedMat.ID); err != nil {
		t.Fatalf("RevokeMaterial: %v", err)
	}

	// Предложение PR1
	pr1, err := mem.CreateProposal(ctx, s1.ID, "admin-1", contracts.ProposalDecision, "Решение по палитре", "Утвердить дизайн палитры", task1.ID)
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, humaAPI := NewRouter(Dependencies{
		Repo:    spyRepo,
		Scanner: scanner,
		Version: "test",
	})
	if humaAPI.OpenAPI().Paths["/api/v1/ui/search"] == nil {
		t.Fatalf("expected /api/v1/ui/search to be registered in OpenAPI 3.1")
	}

	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)

	// 1. Неавторизованный запрос -> 401 Unauthorized строго до чтения БД.
	spyRepo.dataReads.Store(0)
	unauthResp, err := http.Get(ts.URL + "/api/v1/ui/search?q=%D0%BF%D0%B0%D0%BB%D0%B8%D1%82%D1%80")
	if err != nil {
		t.Fatalf("unauth GET: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated request, got %d", unauthResp.StatusCode)
	}
	if got := unauthResp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("expected Cache-Control: no-store on 401, got %q", got)
	}
	if reads := spyRepo.dataReads.Load(); reads != 0 {
		t.Fatalf("expected 0 data reads on unauthenticated request, got %d", reads)
	}

	// 2. Авторизация по cookie sdd_session для admin-1 и dev-2.
	adminCookie := loginSessionCookieForToken(t, ts.URL, "tok-admin-1")
	devCookie := loginSessionCookieForToken(t, ts.URL, "tok-dev-2")

	fetchSearch := func(c *http.Cookie) UISearchBody {
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/ui/search?q=%D0%BF%D0%B0%D0%BB%D0%B8%D1%82%D1%80", nil)
		if err != nil {
			t.Fatalf("new search req: %v", err)
		}
		req.AddCookie(c)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do search req: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Fatalf("expected Cache-Control: no-store, got %q", got)
		}
		var body UISearchBody
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode search body: %v", err)
		}
		return body
	}

	findGroup := func(groups []UISearchGroup, key string) *UISearchGroup {
		for i := range groups {
			if groups[i].Key == key {
				return &groups[i]
			}
		}
		return nil
	}
	hasID := func(items []UISearchItem, id string) bool {
		for _, it := range items {
			if it.ID == id {
				return true
			}
		}
		return false
	}

	// Проверка ответа admin-1: видит P_team и P_restr, T1, S1, PR1; НЕ видит S_revoked.
	adminBody := fetchSearch(adminCookie)
	if len(adminBody.Groups) != 4 {
		t.Fatalf("admin expected 4 groups, got %d: %+v", len(adminBody.Groups), adminBody.Groups)
	}
	if adminBody.Groups[0].Key != "pages" || adminBody.Groups[1].Key != "tasks" || adminBody.Groups[2].Key != "specs" || adminBody.Groups[3].Key != "proposals" {
		t.Fatalf("unexpected group order: %+v", adminBody.Groups)
	}
	adminPages := findGroup(adminBody.Groups, "pages")
	if !hasID(adminPages.Items, pTeam.ID) || !hasID(adminPages.Items, pRestr.ID) {
		t.Fatalf("admin should see both P_team and P_restr, got %+v", adminPages.Items)
	}
	adminSpecs := findGroup(adminBody.Groups, "specs")
	if !hasID(adminSpecs.Items, "cmdk-search") || hasID(adminSpecs.Items, "revoked-spec") {
		t.Fatalf("admin should see cmdk-search and NOT revoked-spec, got %+v", adminSpecs.Items)
	}

	// Проверка ответа dev-2: видит P_team, T1, S1, PR1; НЕ видит P_restr и НЕ видит S_revoked.
	devBody := fetchSearch(devCookie)
	devPages := findGroup(devBody.Groups, "pages")
	if devPages == nil || !hasID(devPages.Items, pTeam.ID) {
		t.Fatalf("dev-2 should see P_team, got %+v", devPages)
	}
	if hasID(devPages.Items, pRestr.ID) {
		t.Fatalf("dev-2 must NOT see restricted page P_restr, got %+v", devPages.Items)
	}
	devTasks := findGroup(devBody.Groups, "tasks")
	if devTasks == nil || !hasID(devTasks.Items, task1.ID) {
		t.Fatalf("dev-2 should see T1, got %+v", devTasks)
	}
	devSpecs := findGroup(devBody.Groups, "specs")
	if devSpecs == nil || !hasID(devSpecs.Items, "cmdk-search") || hasID(devSpecs.Items, "revoked-spec") {
		t.Fatalf("dev-2 should see cmdk-search and NOT revoked-spec, got %+v", devSpecs)
	}
	devProposals := findGroup(devBody.Groups, "proposals")
	if devProposals == nil || !hasID(devProposals.Items, pr1.ID) {
		t.Fatalf("dev-2 should see PR1, got %+v", devProposals)
	}
}

func TestUISearchNextInboxItemPriorityAndACL(t *testing.T) {
	ts, repo := setupWebAPITestServer(t, nil)
	ctx := context.Background()

	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Admin One",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("tok-admin-prio"),
		Active:    true,
	})
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-2",
		Name:      "Dev Two",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-dev-prio"),
		Active:    true,
	})

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		TicketKey: "SDD-202",
		Title:     "Priority Inbox Test",
		CreatedBy: "admin-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// Сначала создаем restricted L3 для admin-1
	pL3Restr, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		Kind:             store.ActionPageKindQuestion,
		GateLevel:        store.GateLevelL3,
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Критическая L3 эскалация",
		BodyMarkdown:     "Требуется решение администратора.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "approve", Label: "Утвердить"}},
		CreatedAt:        time.Now().UTC().Add(-2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateActionPage P_l3_restr: %v", err)
	}

	// Позже создаем командную L1 страницу
	pL1, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		Kind:         store.ActionPageKindQuestion,
		GateLevel:    store.GateLevelL1,
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Командное L1 уточнение",
		BodyMarkdown: "Обычный вопрос команде.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
		CreatedAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateActionPage P_l1: %v", err)
	}

	adminCookie := loginSessionCookieForToken(t, ts.URL, "tok-admin-prio")
	devCookie := loginSessionCookieForToken(t, ts.URL, "tok-dev-prio")

	fetchEmpty := func(c *http.Cookie) UISearchBody {
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/ui/search", nil)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		req.AddCookie(c)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do req: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Fatalf("expected Cache-Control: no-store, got %q", got)
		}
		var body UISearchBody
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		return body
	}

	adminBody := fetchEmpty(adminCookie)
	if len(adminBody.Groups) != 0 {
		t.Fatalf("expected empty groups for empty q (admin), got %+v", adminBody.Groups)
	}
	if adminBody.NextInboxItem == nil || adminBody.NextInboxItem.Href != "/p/"+pL3Restr.ID {
		t.Fatalf("admin expected next_inbox_item /p/%s, got %+v", pL3Restr.ID, adminBody.NextInboxItem)
	}

	devBody := fetchEmpty(devCookie)
	if len(devBody.Groups) != 0 {
		t.Fatalf("expected empty groups for empty q (dev), got %+v", devBody.Groups)
	}
	if devBody.NextInboxItem == nil || devBody.NextInboxItem.Href != "/p/"+pL1.ID {
		t.Fatalf("dev-2 expected next_inbox_item /p/%s without restricted leakage, got %+v", pL1.ID, devBody.NextInboxItem)
	}
}

func TestCmdkAssetsAndPaletteEnhancements(t *testing.T) {
	ts, _ := setupWebAPITestServer(t, nil)

	// 1. Проверка встроенного ui_enhance.js
	jsResp, err := http.Get(ts.URL + uiAssets.uiEnhance.path)
	if err != nil {
		t.Fatalf("GET ui_enhance.js: %v", err)
	}
	defer func() { _ = jsResp.Body.Close() }()
	if jsResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for ui_enhance.js, got %d", jsResp.StatusCode)
	}
	var jsBuf bytes.Buffer
	_, _ = jsBuf.ReadFrom(jsResp.Body)
	jsSrc := jsBuf.String()

	for _, want := range []string{
		`href: "/team"`,
		`m: "/team"`,
		`action: "next-inbox"`,
		`applyTheme("system")`,
		`applyTheme("light")`,
		`applyTheme("dark")`,
		`/api/v1/ui/search`,
		`AbortController`,
		`credentials: "same-origin"`,
		`tg-cmdk-group`,
		`tg-cmdk-status`,
		`a.tg-cmdk-item, button.tg-cmdk-item`,
		`isSafeCmdkHref`,
	} {
		if !strings.Contains(jsSrc, want) {
			t.Fatalf("ui_enhance.js missing expected token %q", want)
		}
	}

	// Проверяем, что в секции палитры Cmd+K не используется innerHTML / insertAdjacentHTML.
	cmdkStart := strings.Index(jsSrc, `// Command Palette (<dialog id="tg-cmdk">)`)
	cmdkEnd := strings.Index(jsSrc, `// Keyboard Navigation`)
	if cmdkStart < 0 || cmdkEnd <= cmdkStart {
		t.Fatalf("could not locate Command Palette section in ui_enhance.js")
	}
	cmdkSection := jsSrc[cmdkStart:cmdkEnd]
	if strings.Contains(cmdkSection, "innerHTML") || strings.Contains(cmdkSection, "insertAdjacentHTML") {
		t.Fatalf("Command Palette code must NOT use innerHTML or insertAdjacentHTML")
	}

	// 2. Проверка встроенного styles.css
	cssResp, err := http.Get(ts.URL + uiAssets.styles.path)
	if err != nil {
		t.Fatalf("GET styles.css: %v", err)
	}
	defer func() { _ = cssResp.Body.Close() }()
	if cssResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for styles.css, got %d", cssResp.StatusCode)
	}
	var cssBuf bytes.Buffer
	_, _ = cssBuf.ReadFrom(cssResp.Body)
	cssSrc := cssBuf.String()

	for _, want := range []string{
		`.tg-cmdk-group`,
		`button.tg-cmdk-item`,
		`.tg-cmdk-status`,
	} {
		if !strings.Contains(cssSrc, want) {
			t.Fatalf("styles.css missing expected selector %q", want)
		}
	}

	// 3. Проверка разметки подвала палитры hubUIFooterHTML и SSR-страницы /inbox
	footer := hubUIFooterHTML()
	wantFoot := `<span class="tg-kbd">g</span> <span class="tg-kbd">i</span>/<span class="tg-kbd">t</span>/<span class="tg-kbd">a</span>/<span class="tg-kbd">p</span>/<span class="tg-kbd">s</span>/<span class="tg-kbd">e</span>/<span class="tg-kbd">m</span> разделы`
	if !strings.Contains(footer, wantFoot) {
		t.Fatalf("hubUIFooterHTML missing %q", wantFoot)
	}
	devCookie := loginSessionCookieForToken(t, ts.URL, "tok-dev")
	inboxReq, err := http.NewRequest(http.MethodGet, ts.URL+"/inbox", nil)
	if err != nil {
		t.Fatalf("new /inbox req: %v", err)
	}
	inboxReq.AddCookie(devCookie)
	inboxResp, err := http.DefaultClient.Do(inboxReq)
	if err != nil {
		t.Fatalf("GET /inbox: %v", err)
	}
	defer func() { _ = inboxResp.Body.Close() }()
	if inboxResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /inbox, got %d", inboxResp.StatusCode)
	}
	var inboxBuf bytes.Buffer
	_, _ = inboxBuf.ReadFrom(inboxResp.Body)
	if !strings.Contains(inboxBuf.String(), wantFoot) {
		t.Fatalf("/inbox HTML missing updated .tg-cmdk-foot hint %q", wantFoot)
	}
}

func TestUISearchEdgeCasesLimitsAndViewer(t *testing.T) {
	ts, repo := setupWebAPITestServer(t, nil)
	ctx := context.Background()

	if err := repo.UpsertActor(ctx, store.Actor{
		ID:        "viewer-cmdk-1",
		Name:      "Read Only Viewer",
		Role:      contracts.RoleViewer,
		TokenHash: store.HashToken("tok-viewer-cmdk"),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor viewer: %v", err)
	}

	for i := 0; i < 12; i++ {
		_, err := repo.CreateTask(ctx, store.CreateTaskInput{
			TicketKey: "LIM-" + string(rune('A'+i)),
			Title:     "EdgeCase & Special? Query+Test",
			CreatedBy: "admin",
		})
		if err != nil {
			t.Fatalf("CreateTask %d: %v", i, err)
		}
	}

	viewerCookie := loginSessionCookieForToken(t, ts.URL, "tok-viewer-cmdk")

	callSearch := func(rawQuery string) UISearchBody {
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/ui/search"+rawQuery, nil)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		req.AddCookie(viewerCookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do req: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 OK for %s, got %d", rawQuery, resp.StatusCode)
		}
		var body UISearchBody
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return body
	}

	// 1. Пустой inbox и whitespace-only q
	emptyBody := callSearch("?q=%20%20%20")
	if emptyBody.NextInboxItem != nil {
		t.Fatalf("expected nil next_inbox_item on empty inbox, got %+v", emptyBody.NextInboxItem)
	}
	if len(emptyBody.Groups) != 0 {
		t.Fatalf("expected empty groups for whitespace q, got %+v", emptyBody.Groups)
	}

	// 2. Clamping limit (limit=1 -> 1, limit=50 -> 10, limit=-5 -> 5) и спецсимволы URL
	lim1 := callSearch("?q=" + url.QueryEscape("EdgeCase & Special? Query+Test") + "&limit=1")
	if len(lim1.Groups) != 1 || len(lim1.Groups[0].Items) != 1 {
		t.Fatalf("expected 1 item for limit=1, got %+v", lim1.Groups)
	}
	lim50 := callSearch("?q=" + url.QueryEscape("EdgeCase & Special? Query+Test") + "&limit=50")
	if len(lim50.Groups) != 1 || len(lim50.Groups[0].Items) != 10 {
		t.Fatalf("expected 10 items (max clamp) for limit=50, got %+v", lim50.Groups)
	}
	limNeg := callSearch("?q=" + url.QueryEscape("EdgeCase & Special? Query+Test") + "&limit=-5")
	if len(limNeg.Groups) != 1 || len(limNeg.Groups[0].Items) != 5 {
		t.Fatalf("expected 5 items (default clamp) for limit=-5, got %+v", limNeg.Groups)
	}

	// 3. Обрезка длинного q до 120 рун (кириллица)
	longQ := strings.Repeat("я", 150)
	longBody := callSearch("?q=" + url.QueryEscape(longQ))
	if len([]rune(longBody.Query)) != 120 {
		t.Fatalf("expected query clamped to 120 runes, got %d", len([]rune(longBody.Query)))
	}
}
