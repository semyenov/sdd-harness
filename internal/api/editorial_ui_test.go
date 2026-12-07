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
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func editorialLoginCookie(t *testing.T, ts *httptest.Server, token string) []*http.Cookie {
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
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("login failed status=%d body=%s", resp.StatusCode, string(raw))
	}
	return resp.Cookies()
}

func createEditorialSpec(t *testing.T, ctx context.Context, repo *store.MemoryStore, slug, title, body string) {
	t.Helper()
	mat, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/" + slug + "/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       title,
		BodyText:    body,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.UpsertSpec(ctx, slug, title, mat.ID, mat.BlobSHA256); err != nil {
		t.Fatal(err)
	}
}

func editorialGetHTML(t *testing.T, ts *httptest.Server, path string, cookies []*http.Cookie) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(raw)
}

func TestEditorialUINavCountersACLAndCSP(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Editorial UI Task", TicketKey: "SDD-90", CreatedBy: "dev-1", AssigneeActorID: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	// 1 открытая командная страница для dev-1.
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "admin-1",
		RecipientActorID: "dev-1",
		Audience:         store.AudienceTeam,
		Title:            "Командный вопрос для dev-1",
		BodyMarkdown:     "Подробности вопроса",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Да"}},
	}); err != nil {
		t.Fatal(err)
	}
	// 1 открытая restricted-страница для admin-1 (скрыта от dev-2).
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Секретный вопрос только для admin-1",
		BodyMarkdown:     "Скрытое содержимое",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Ок"}},
	}); err != nil {
		t.Fatal(err)
	}
	// 1 pending proposal.
	if _, err := repo.CreateProposal(ctx, "", "dev-1", contracts.ProposalDecision, "Editorial Design Decision", "Pure CSS design system."); err != nil {
		t.Fatal(err)
	}
	// Спецификация для чтения /s/{slug}.
	createEditorialSpec(t, ctx, repo, "editorial-spec", "Editorial Spec", "## Intro\nText")

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	dev2Cookies := editorialLoginCookie(t, ts, "dev2-tok")

	for _, tc := range []struct {
		name         string
		cookies      []*http.Cookie
		wantInboxCnt string
	}{
		{name: "admin sees restricted inbox count", cookies: adminCookies, wantInboxCnt: `data-count="1">Входящие</a>`},
		{name: "dev2 does not count hidden restricted page", cookies: dev2Cookies, wantInboxCnt: `>Входящие</a>`},
	} {
		for _, path := range []string{"/inbox", "/s/editorial-spec"} {
			code, hdr, html := editorialGetHTML(t, ts, path, tc.cookies)
			if code != http.StatusOK {
				t.Fatalf("%s %s: status=%d", tc.name, path, code)
			}
			if hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
				t.Fatalf("%s %s: bad security headers csp=%q cc=%q", tc.name, path, hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
			}
			for _, must := range []string{
				`class="tg-topnav"`,
				`>Входящие</a>`,
				`>Задачи</a>`,
				`>Предложения</a>`,
				`>Спецификации</a>`,
				`data-count="1">Предложения</a>`,
				tc.wantInboxCnt,
			} {
				if !strings.Contains(html, must) {
					t.Fatalf("%s %s: expected %q in HTML", tc.name, path, must)
				}
			}
			if tc.name == "dev2 does not count hidden restricted page" && strings.Contains(html, `data-count="1">Входящие</a>`) {
				t.Fatalf("dev-2 leaked hidden restricted page in inbox nav counter on %s", path)
			}
			for _, forbidden := range []string{"https://", "http://", "<img", "data:image/"} {
				if strings.Contains(strings.ToLower(html), forbidden) {
					t.Fatalf("%s %s: found forbidden external/image asset %q", tc.name, path, forbidden)
				}
			}
		}
	}

	// Проверяем сам встроенный styles.css на отсутствие внешних URL и data:image.
	lowerCSS := strings.ToLower(telegraphBaseCSS)
	for _, forbidden := range []string{"https://", "http://", "data:image/", "@import"} {
		if strings.Contains(lowerCSS, forbidden) {
			t.Fatalf("styles.css must not contain %q", forbidden)
		}
	}
}

func TestEditorialUIReadingSplitLayoutAndLoginIsolation(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Split Task", TicketKey: "SDD-91", CreatedBy: "admin-1"})
	if err != nil {
		t.Fatal(err)
	}
	page, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		Title:        "Split Action Page",
		BodyMarkdown: "## Context\nDetails\n\n### Decision\nPick one.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Option A"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	createEditorialSpec(t, ctx, repo, "split-spec", "Split Spec", "## One\nText\n\n## Two\nMore")

	// Неавторизованный запрос на /s/split-spec: только login-form с themeBootScript и label, без счетчиков, SSE и записи токенов в storage.
	code, hdr, loginHTML := editorialGetHTML(t, ts, "/s/split-spec", nil)
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP {
		t.Fatalf("unexpected unauth response code=%d csp=%q", code, hdr.Get("Content-Security-Policy"))
	}
	for _, want := range []string{`id="login-form"`, `sdd_theme`, `for="token-input"`} {
		if !strings.Contains(loginHTML, want) {
			t.Fatalf("expected %q on unauth /s/split-spec", want)
		}
	}
	for _, forbidden := range []string{"data-stream-epoch", "data-count=", "localStorage.setItem", "sessionStorage", `class="tg-split"`, "Split Spec", `style="`} {
		if strings.Contains(loginHTML, forbidden) {
			t.Fatalf("unauth login page must not contain %q", forbidden)
		}
	}

	// Авторизованные страницы чтения рендерят 2-колоночный .tg-split + .tg-aside + переключатель темы.
	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	for _, path := range []string{"/s/split-spec", "/p/" + page.ID, "/t/" + task.ID} {
		code, _, html := editorialGetHTML(t, ts, path, adminCookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s failed: %d", path, code)
		}
		for _, want := range []string{`class="tg-split"`, `class="tg-aside"`, `tg-dot`, `data-set-theme="dark"`} {
			if !strings.Contains(html, want) {
				t.Fatalf("GET %s missing %q", path, want)
			}
		}
		for _, forbidden := range []string{"<img", "data:image/"} {
			if strings.Contains(strings.ToLower(html), forbidden) {
				t.Fatalf("GET %s contains forbidden %q", path, forbidden)
			}
		}
	}
}

func TestEditorialMarkdownHighlightingXSSAndTOC(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	md := strings.Join([]string{
		"# Overview",
		"",
		"Raw attempt: <script>alert(1)</script>",
		"",
		"## Architecture",
		"",
		"```go",
		"package main",
		"func main() { println(\"<script>alert(1)</script>\") }",
		"```",
		"",
		"### Auth Flow",
		"",
		"```unknownlang",
		"<script>alert(1)</script>",
		"```",
		"",
		"| Key | Value |",
		"| --- | --- |",
		"| mode | strict |",
	}, "\n")

	createEditorialSpec(t, ctx, repo, "api-guide", "API Guide", md)

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	code, _, html := editorialGetHTML(t, ts, "/s/api-guide", adminCookies)
	if code != http.StatusOK {
		t.Fatalf("GET /s/api-guide failed: %d", code)
	}

	for _, want := range []string{
		`<h1>Overview</h1>`,
		`<pre class="chroma"><code>`,
		`<span class="kd">func</span>`,
		`data-copy-code`,
		`<div class="tg-table-wrap"><table>`,
		`class="tg-toc"`,
		`href="#sec-architecture">Architecture</a>`,
		`href="#sec-auth-flow">Auth Flow</a>`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("expected %q in rendered spec HTML", want)
		}
	}

	if strings.Contains(html, "<script>alert(1)</script>") {
		t.Fatalf("unescaped <script>alert(1)</script> leaked into HTML")
	}
	// Оглавление .tg-toc НЕ должно включать h1 Overview.
	tocStart := strings.Index(html, `class="tg-toc"`)
	if tocStart < 0 {
		t.Fatalf("missing .tg-toc")
	}
	tocChunk := html[tocStart:]
	if end := strings.Index(tocChunk, `</nav>`); end > 0 {
		tocChunk = tocChunk[:end]
	}
	if strings.Contains(tocChunk, "Overview") {
		t.Fatalf("TOC must only contain h2/h3 headings, found Overview in %s", tocChunk)
	}
}

func TestEditorialUIProgressiveEnhancementSSEAndNoJSForms(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	page, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Progressive Page",
		BodyMarkdown: "Проверяем SSE-курсор и стандартную форму.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Выбрать A"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	devCookies := editorialLoginCookie(t, ts, "dev1-tok")
	for _, path := range []string{"/inbox", "/p/" + page.ID} {
		code, _, html := editorialGetHTML(t, ts, path, devCookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s failed: %d", path, code)
		}
		for _, want := range []string{
			`data-stream-epoch="`,
			`data-stream-cursor="`,
			`<dialog id="tg-cmdk"`,
			`id="tg-sse-toast"`,
			`"Recovery-Version": "recovery.v1"`,
		} {
			if !strings.Contains(html, want) {
				t.Fatalf("GET %s missing %q", path, want)
			}
		}
		if strings.Contains(html, "dev1-tok") {
			t.Fatalf("GET %s leaked bearer token into HTML", path)
		}
	}

	// Проверяем no-JS стандартные формы на /inbox и открытой /p/{id}.
	_, _, inboxHTML := editorialGetHTML(t, ts, "/inbox", devCookies)
	if !strings.Contains(inboxHTML, `<form class="tg-search-bar" method="GET" action="/inbox"`) {
		t.Fatalf("expected standard no-JS GET search form on /inbox")
	}
	_, _, pageHTML := editorialGetHTML(t, ts, "/p/"+page.ID, devCookies)
	if !strings.Contains(pageHTML, `<form method="POST" action="/p/`+page.ID+`/respond"`) {
		t.Fatalf("expected standard no-JS POST respond form on /p/{id}")
	}

	// После ответа на /p/{id} в HTML не должно остаться ни одного <form> (даже в шапке и палитре команд).
	if _, _, err := repo.RecordActionPageResponseTx(ctx, page.ID, page.ContentSHA256, store.ActionPageResponse{
		ActorID:     "dev-1",
		ActorName:   "Dev 1",
		SelectedIDs: []string{"A"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	_, _, answeredHTML := editorialGetHTML(t, ts, "/p/"+page.ID, devCookies)
	if strings.Contains(answeredHTML, "<form") {
		t.Fatalf("answered /p/{id} must not contain any <form> element")
	}
}

func TestEditorialEdgeCasesTOCHighlightingProposalsReviewAndViewerACL(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Коллизии ID заголовков, entity &amp;, кириллица > 24 символов и 64KB fallback Chroma.
	hugeGo := "```go\n" + strings.Repeat("var x = 1\n", 7000) + "```\n"
	edgeMD := strings.Join([]string{
		"## Auth",
		"First.",
		"## Auth",
		"Second.",
		"## Auth 2",
		"Third.",
		"## A &amp; B",
		"Entities.",
		"## Кириллический заголовок длиннее двадцати четырех символов с отличием А",
		"Cyr1.",
		"## Кириллический заголовок длиннее двадцати четырех символов с отличием Б",
		"Cyr2.",
		hugeGo,
	}, "\n\n")
	htmlOut, toc, err := renderEditorialMarkdown(edgeMD)
	if err != nil {
		t.Fatalf("renderEditorialMarkdown failed: %v", err)
	}
	if len(toc) != 6 {
		t.Fatalf("expected 6 TOC entries, got %d: %+v", len(toc), toc)
	}
	seen := map[string]bool{}
	for _, item := range toc {
		if seen[item.ID] {
			t.Fatalf("duplicate TOC ID emitted: %q in %+v", item.ID, toc)
		}
		seen[item.ID] = true
	}
	if toc[3].Text != "A & B" {
		t.Fatalf("expected unescaped TOC text 'A & B', got %q", toc[3].Text)
	}
	// Огромный блок >64KB не должен токенизироваться Chroma (<span class="kd"> отсутствует).
	if strings.Contains(string(htmlOut), `<span class="kd">var</span>`) {
		t.Fatalf("expected >64KB code block to skip Chroma highlighting")
	}

	// 2. Задача с Markdown-описанием (TOC в /t/{id}) + /r/{id} и /review/{id} с .tg-split/.tg-aside.
	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:       "Thread TOC Task",
		TicketKey:   "SDD-99",
		Description: "## Scope\nDetails\n\n### Risks\nWatch out.",
		CreatedBy:   "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Restricted for admin",
		BodyMarkdown:     "Secret",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "OK"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateProposal(ctx, "", "dev-1", contracts.ProposalDecision, "Viewable Proposal", "## Plan\n\nFull proposal text with <script>alert(1)</script>."); err != nil {
		t.Fatal(err)
	}

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	viewerCookies := editorialLoginCookie(t, ts, "viewer-tok")

	// /t/{id} рендерит .tg-toc из описания задачи.
	code, _, threadHTML := editorialGetHTML(t, ts, "/t/"+task.ID, adminCookies)
	if code != http.StatusOK || !strings.Contains(threadHTML, `class="tg-toc"`) || !strings.Contains(threadHTML, `href="#sec-scope">Scope</a>`) {
		t.Fatalf("expected .tg-toc on /t/{id}, status=%d", code)
	}

	// /r/{id} и /review/{id} рендерят .tg-split/.tg-aside (и tg-dot-danger при неверном snapshot).
	for _, rPath := range []string{"/r/" + task.ID, "/review/" + task.ID} {
		rCode, _, rHTML := editorialGetHTML(t, ts, rPath, adminCookies)
		if rCode != http.StatusBadRequest || !strings.Contains(rHTML, `class="tg-split"`) || !strings.Contains(rHTML, `class="tg-aside"`) || !strings.Contains(rHTML, `tg-dot-danger`) {
			t.Fatalf("unexpected %s response code=%d", rPath, rCode)
		}
	}

	// /proposals позволяет раскрыть полный текст предложения и экранирует <script>.
	pCode, _, propHTML := editorialGetHTML(t, ts, "/proposals", adminCookies)
	if pCode != http.StatusOK || !strings.Contains(propHTML, `class="tg-doc-details"`) || !strings.Contains(propHTML, "Full proposal text") || strings.Contains(propHTML, "<script>alert(1)</script>") {
		t.Fatalf("unexpected /proposals expandable view code=%d", pCode)
	}

	// viewer не видит restricted страницу admin-1 в счетчике /inbox.
	vCode, _, vInboxHTML := editorialGetHTML(t, ts, "/inbox", viewerCookies)
	if vCode != http.StatusOK || strings.Contains(vInboxHTML, `data-count="1">Входящие</a>`) {
		t.Fatalf("viewer leaked restricted inbox count code=%d", vCode)
	}
}

func TestEditorialEventsPageAuthACLCategoryAndSearch(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Командное событие spec.updated.
	if _, err := repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventSpecUpdated,
		EntityID: "spec-1",
		SpecID:   "action-pages",
		Revision: 3,
		Summary:  "Обновлена спецификация action-pages",
	}); err != nil {
		t.Fatal(err)
	}
	// 2. Приватное restricted-событие action_page.responded для admin-1 (скрыто от dev-2).
	restrPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Приватный чекпоинт",
		BodyMarkdown:     "Только для admin-1",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Ок"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.RecordActionPageResponseTx(ctx, restrPage.ID, restrPage.ContentSHA256, store.ActionPageResponse{
		ActorID:     "admin-1",
		ActorName:   "Lead",
		SelectedIDs: []string{"A"},
	}, &contracts.Event{
		Kind:     contracts.EventActionPageResponded,
		EntityID: restrPage.ID,
		Summary:  "Приватный ответ admin-1",
		Payload: map[string]any{
			"audience":           store.AudienceRestricted,
			"created_by":         "dev-1",
			"recipient_actor_id": "admin-1",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Неавторизованный запрос на /events -> только login-form без событий.
	codeUnauth, hdrUnauth, htmlUnauth := editorialGetHTML(t, ts, "/events", nil)
	if codeUnauth != http.StatusOK || hdrUnauth.Get("Content-Security-Policy") != actionPageCSP || hdrUnauth.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected unauth /events status=%d csp=%q cc=%q", codeUnauth, hdrUnauth.Get("Content-Security-Policy"), hdrUnauth.Get("Cache-Control"))
	}
	if !strings.Contains(htmlUnauth, `id="login-form"`) || strings.Contains(htmlUnauth, "action-pages") || strings.Contains(htmlUnauth, restrPage.ID) {
		t.Fatalf("unauth /events leaked data or missed login-form")
	}

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	dev2Cookies := editorialLoginCookie(t, ts, "dev2-tok")

	// admin-1 видит оба события, прямые ссылки и пункт навигации События.
	codeAdmin, hdrAdmin, htmlAdmin := editorialGetHTML(t, ts, "/events", adminCookies)
	if codeAdmin != http.StatusOK || hdrAdmin.Get("Content-Security-Policy") != actionPageCSP || hdrAdmin.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected admin /events status=%d", codeAdmin)
	}
	for _, want := range []string{
		`href="/events"`,
		`>События</a>`,
		"Обновлена спецификация action-pages",
		"/s/action-pages",
		"Приватный ответ admin-1",
		"/p/" + restrPage.ID,
	} {
		if !strings.Contains(htmlAdmin, want) {
			t.Fatalf("admin /events missing %q", want)
		}
	}

	// dev-2 видит только spec.updated и НЕ видит приватное событие admin-1.
	codeDev2, _, htmlDev2 := editorialGetHTML(t, ts, "/events", dev2Cookies)
	if codeDev2 != http.StatusOK {
		t.Fatalf("dev2 /events status=%d", codeDev2)
	}
	if !strings.Contains(htmlDev2, "Обновлена спецификация action-pages") {
		t.Fatalf("dev2 /events missing public spec.updated event")
	}
	if strings.Contains(htmlDev2, restrPage.ID) || strings.Contains(htmlDev2, "Приватный ответ admin-1") {
		t.Fatalf("dev2 /events leaked restricted event of admin-1")
	}

	// Фильтр category=specs и поиск q=action-pages работают и отсекают mail-события.
	codeCat, _, htmlCat := editorialGetHTML(t, ts, "/events?category=specs&q=action-pages", adminCookies)
	if codeCat != http.StatusOK || !strings.Contains(htmlCat, "Обновлена спецификация action-pages") || strings.Contains(htmlCat, "Приватный ответ admin-1") {
		t.Fatalf("category/search filter on /events failed status=%d", codeCat)
	}

	// Проверяем локально встроенный HTMX (allowEval=false, selfRequestsOnly=true, live search) и информативность карточек /specs.
	createEditorialSpec(t, ctx, repo, "cards-spec", "Cards Spec", "# Cards Spec\n\n## Requirements\n\n### Requirement: Rich Cards\nCards show excerpts.\n\n#### Scenario: Excerpt visible\n- GIVEN spec\n- WHEN open\n- THEN visible\n")
	sCode, _, sHTML := editorialGetHTML(t, ts, "/specs", adminCookies)
	for _, want := range []string{
		`hx-boost="true"`,
		`htmx.config.allowEval=false`,
		`Требований: <strong>1</strong>`,
		`Сценариев: <strong>1</strong>`,
		`Rich Cards`,
	} {
		if sCode != http.StatusOK || !strings.Contains(sHTML, want) {
			t.Fatalf("/specs missing %q (status=%d)", want, sCode)
		}
	}
	if !strings.Contains(htmlAdmin, `hx-get="/events"`) {
		t.Fatalf("/events missing live HTMX search attributes")
	}
}

type pgLikeEmptySpecBodyRepo struct {
	*store.MemoryStore
}

func (r *pgLikeEmptySpecBodyRepo) ListSpecs(ctx context.Context) ([]store.SpecRecord, error) {
	specs, err := r.MemoryStore.ListSpecs(ctx)
	if err != nil {
		return nil, err
	}
	for i := range specs {
		specs[i].BodyText = ""
	}
	return specs, nil
}

func TestEditorialClickToCopySHAAndSpecsMaterialFallback(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	repo := &pgLikeEmptySpecBodyRepo{MemoryStore: mem}

	_ = mem.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	activeBody := strings.Join([]string{
		"# Capability: copy-demo",
		"",
		"## Requirements",
		"",
		"### Requirement: First Cap",
		"First body.",
		"",
		"#### Scenario: S1",
		"- GIVEN a",
		"#### Scenario: S2",
		"- GIVEN b",
		"",
		"### Requirement: Second Cap",
		"```go",
		"func ok() {}",
		"```",
		"",
		"#### Scenario: S3",
		"- GIVEN c",
	}, "\n")
	matActive, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/copy-demo/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Capability: copy-demo",
		BodyText:    activeBody,
	})
	if err != nil {
		t.Fatal(err)
	}
	specActive, _, err := mem.UpsertSpec(ctx, "copy-demo", "Capability: copy-demo", matActive.ID, matActive.BlobSHA256)
	if err != nil {
		t.Fatal(err)
	}

	matRevoked, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/revoked-demo/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Capability: revoked-demo",
		BodyText:    "### Requirement: REVOKED_SECRET_PREVIEW\nSecret.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := mem.UpsertSpec(ctx, "revoked-demo", "Capability: revoked-demo", matRevoked.ID, matRevoked.BlobSHA256); err != nil {
		t.Fatal(err)
	}
	if err := mem.RevokeMaterial(ctx, matRevoked.ID); err != nil {
		t.Fatal(err)
	}

	page, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		Title:        "Copy SHA Action Page",
		BodyMarkdown: "Body text",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "OK"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")

	// 1. /specs подгружает отрывок и счетчики из активного материала при пустом SpecRecord.BodyText, скрывая revoked.
	codeSpecs, _, htmlSpecs := editorialGetHTML(t, ts, "/specs", adminCookies)
	if codeSpecs != http.StatusOK {
		t.Fatalf("GET /specs status=%d", codeSpecs)
	}
	for _, want := range []string{
		`class="tg-copyable" data-copy-text="` + specActive.CurrentSHA256 + `"`,
		`Требований: <strong>2</strong>`,
		`Сценариев: <strong>3</strong>`,
		`First Cap`,
	} {
		if !strings.Contains(htmlSpecs, want) {
			t.Fatalf("GET /specs missing %q", want)
		}
	}
	if strings.Contains(htmlSpecs, "REVOKED_SECRET_PREVIEW") {
		t.Fatalf("GET /specs leaked revoked material body into preview")
	}

	// 2. /s/copy-demo и /p/{id}: без отдельных кнопок Копировать SHA, но с .tg-copyable и сохраненным data-copy-code.
	codeSpec, _, htmlSpec := editorialGetHTML(t, ts, "/s/copy-demo", adminCookies)
	if codeSpec != http.StatusOK {
		t.Fatalf("GET /s/copy-demo status=%d", codeSpec)
	}
	for _, want := range []string{
		`class="tg-copyable" data-copy-text="` + specActive.CurrentSHA256 + `"`,
		`data-copy-code`,
		`border: 1px dashed`,
	} {
		if !strings.Contains(htmlSpec, want) {
			t.Fatalf("GET /s/copy-demo missing %q", want)
		}
	}
	if strings.Contains(htmlSpec, "Копировать SHA") {
		t.Fatalf("GET /s/copy-demo should not contain standalone Копировать SHA button")
	}

	codePage, _, htmlPage := editorialGetHTML(t, ts, "/p/"+page.ID, adminCookies)
	if codePage != http.StatusOK {
		t.Fatalf("GET /p/%s status=%d", page.ID, codePage)
	}
	if !strings.Contains(htmlPage, `class="tg-copyable" data-copy-text="`+page.ContentSHA256+`"`) {
		t.Fatalf("GET /p/%s missing clickable .tg-copyable full SHA", page.ID)
	}
	if strings.Contains(htmlPage, "Копировать SHA") || strings.Contains(htmlPage, ">Копировать</button>") {
		t.Fatalf("GET /p/%s should not contain standalone Копировать button next to SHA", page.ID)
	}
}

func TestEditorialCopyCanonicalLinkButtons(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	_ = mem.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = mem.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Reader", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: mem, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	mat, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/copy-link-spec/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Capability: copy-link-spec",
		BodyText:    "# Capability: copy-link-spec\n\n### Requirement: Demo\nBody.",
	})
	if err != nil {
		t.Fatal(err)
	}
	specRec, _, err := mem.UpsertSpec(ctx, "copy-link-spec", "Capability: copy-link-spec", mat.ID, mat.BlobSHA256)
	if err != nil {
		t.Fatal(err)
	}

	page, _, err := mem.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		Title:        "Copy Link Action Page",
		BodyMarkdown: "Body text",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "OK"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	viewerCookies := editorialLoginCookie(t, ts, "viewer-tok")

	// 1. /p/{id}: кнопка копирования канонической ссылки в .tg-aside-actions + сохранение .tg-copyable SHA + data-copy-url в JS.
	codePage, _, htmlPage := editorialGetHTML(t, ts, "/p/"+page.ID, adminCookies)
	if codePage != http.StatusOK {
		t.Fatalf("GET /p/%s status=%d", page.ID, codePage)
	}
	for _, want := range []string{
		`class="tg-aside-link" data-copy-url="/p/` + page.ID + `"`,
		`<span data-copy-label>Скопировать ссылку</span>`,
		`class="tg-copyable" data-copy-text="` + page.ContentSHA256 + `"`,
		`[data-copy-url]`,
		`[data-copy-label]`,
		`button.tg-aside-link`,
		`.tg-aside-link.is-copied`,
	} {
		if !strings.Contains(htmlPage, want) {
			t.Fatalf("GET /p/%s missing %q", page.ID, want)
		}
	}

	// 2. /s/{slug}: кнопка копирования ссылки доступна и для admin (с формой утверждения), и для viewer (без права утверждения).
	codeSpecAdmin, _, htmlSpecAdmin := editorialGetHTML(t, ts, "/s/copy-link-spec", adminCookies)
	if codeSpecAdmin != http.StatusOK {
		t.Fatalf("GET /s/copy-link-spec (admin) status=%d", codeSpecAdmin)
	}
	for _, want := range []string{
		`class="tg-aside-actions"`,
		`class="tg-aside-link" data-copy-url="/s/copy-link-spec"`,
		`<span data-copy-label>Скопировать ссылку</span>`,
		`class="tg-copyable" data-copy-text="copy-link-spec"`,
		`class="tg-copyable" data-copy-text="` + specRec.CurrentSHA256 + `"`,
		`Утвердить спецификацию (/p)`,
	} {
		if !strings.Contains(htmlSpecAdmin, want) {
			t.Fatalf("GET /s/copy-link-spec (admin) missing %q", want)
		}
	}

	codeSpecViewer, _, htmlSpecViewer := editorialGetHTML(t, ts, "/s/copy-link-spec", viewerCookies)
	if codeSpecViewer != http.StatusOK {
		t.Fatalf("GET /s/copy-link-spec (viewer) status=%d", codeSpecViewer)
	}
	for _, want := range []string{
		`class="tg-aside-actions"`,
		`class="tg-aside-link" data-copy-url="/s/copy-link-spec"`,
		`<span data-copy-label>Скопировать ссылку</span>`,
		`class="tg-copyable" data-copy-text="copy-link-spec"`,
		`class="tg-copyable" data-copy-text="` + specRec.CurrentSHA256 + `"`,
	} {
		if !strings.Contains(htmlSpecViewer, want) {
			t.Fatalf("GET /s/copy-link-spec (viewer) missing %q", want)
		}
	}
	if strings.Contains(htmlSpecViewer, "Утвердить спецификацию (/p)") {
		t.Fatalf("GET /s/copy-link-spec (viewer) should not show approval form")
	}

	// 3. Неавторизованный запрос на /s/{slug} не раскрывает страницу и кнопку копирования ссылки.
	codeUnauth, _, htmlUnauth := editorialGetHTML(t, ts, "/s/copy-link-spec", nil)
	if codeUnauth != http.StatusOK {
		t.Fatalf("GET /s/copy-link-spec (unauth) status=%d", codeUnauth)
	}
	if strings.Contains(htmlUnauth, `data-copy-url="/s/copy-link-spec"`) {
		t.Fatalf("GET /s/copy-link-spec (unauth) leaked copy-link button before login")
	}

	// 4. Slug со спецсимволами и UTF-8 экранируется через url.PathEscape в data-copy-url.
	specialSlug := "spec#v2?тест"
	matSpecial, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/special/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Capability: special",
		BodyText:    "# Capability: special\n\n### Requirement: Special\nBody.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := mem.UpsertSpec(ctx, specialSlug, "Capability: special", matSpecial.ID, matSpecial.BlobSHA256); err != nil {
		t.Fatal(err)
	}
	escapedPath := "/s/" + url.PathEscape(specialSlug)
	codeSpecial, _, htmlSpecial := editorialGetHTML(t, ts, escapedPath, viewerCookies)
	if codeSpecial != http.StatusOK {
		t.Fatalf("GET %s status=%d", escapedPath, codeSpecial)
	}
	if !strings.Contains(htmlSpecial, `data-copy-url="`+escapedPath+`"`) {
		t.Fatalf("GET %s missing path-escaped data-copy-url=%q", escapedPath, escapedPath)
	}
}

func TestEditorialTasksFiltersSearchAndLocalization(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	tInProgress, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Alpha InProgress Task", TicketKey: "SDD-101", CreatedBy: "dev-1", AssigneeActorID: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	stIP := contracts.TaskStatusInProgress
	if _, err := repo.UpdateTask(ctx, tInProgress.ID, store.UpdateTaskInput{ExpectedRevision: tInProgress.Revision, Status: &stIP}); err != nil {
		t.Fatal(err)
	}

	tInReview, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Beta InReview Task", TicketKey: "SDD-102", CreatedBy: "dev-1", AssigneeActorID: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	stIR := contracts.TaskStatusInReview
	if _, err := repo.UpdateTask(ctx, tInReview.ID, store.UpdateTaskInput{ExpectedRevision: tInReview.Revision, Status: &stIR}); err != nil {
		t.Fatal(err)
	}

	tDone, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Gamma Done Task", TicketKey: "SDD-103", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	stDone := contracts.TaskStatusDone
	if _, err := repo.UpdateTask(ctx, tDone.ID, store.UpdateTaskInput{ExpectedRevision: tDone.Revision, Status: &stDone}); err != nil {
		t.Fatal(err)
	}

	tArchived, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Delta Archived Task", TicketKey: "SDD-104", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	stArch := contracts.TaskStatusArchived
	if _, err := repo.UpdateTask(ctx, tArchived.ID, store.UpdateTaskInput{ExpectedRevision: tArchived.Revision, Status: &stArch}); err != nil {
		t.Fatal(err)
	}

	cookies := editorialLoginCookie(t, ts, "dev1-tok")

	// 1. Все задачи: локализованные статусы, GET-форма поиска и HTMX-атрибуты.
	code, hdr, htmlAll := editorialGetHTML(t, ts, "/tasks", cookies)
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /tasks unexpected status=%d csp=%q cc=%q", code, hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
	}
	for _, want := range []string{
		`id="tasks-region"`,
		`id="tasks-tabs"`,
		`id="tasks-clear-search"`,
		`id="tasks-list-wrap"`,
		`hx-boost="true"`,
		`hx-get="/tasks"`,
		`hx-select-oob="#tasks-tabs,#tasks-clear-search"`,
		`<form class="tg-search-bar" method="GET" action="/tasks"`,
		`button.tg-btn, a.tg-btn`,
		`.tg-btn.tg-btn-sm`,
		"В работе",
		"На ревью",
		"Завершена",
		"В архиве",
		"Alpha InProgress Task",
		"Beta InReview Task",
		"Gamma Done Task",
		"Delta Archived Task",
	} {
		if !strings.Contains(htmlAll, want) {
			t.Fatalf("GET /tasks missing %q", want)
		}
	}

	// 2. Фильтр status=in_review.
	code, _, htmlRev := editorialGetHTML(t, ts, "/tasks?status=in_review", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks?status=in_review status=%d", code)
	}
	if !strings.Contains(htmlRev, "Beta InReview Task") {
		t.Fatalf("GET /tasks?status=in_review missing Beta InReview Task")
	}
	for _, hidden := range []string{"Alpha InProgress Task", "Gamma Done Task", "Delta Archived Task"} {
		if strings.Contains(htmlRev, hidden) {
			t.Fatalf("GET /tasks?status=in_review should not contain %q", hidden)
		}
	}

	// 3. Фильтр status=done + регистронезависимый поиск q=delta сохраняет параметры во вкладках и форме.
	code, _, htmlDoneQ := editorialGetHTML(t, ts, "/tasks?status=done&q=delta", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks?status=done&q=delta status=%d", code)
	}
	for _, want := range []string{
		"Delta Archived Task",
		"В архиве",
		`<input type="hidden" name="status" value="done">`,
		`href="/tasks?q=delta&amp;status=in_review"`,
		`href="/tasks?status=done"`,
	} {
		if !strings.Contains(htmlDoneQ, want) {
			t.Fatalf("GET /tasks?status=done&q=delta missing %q", want)
		}
	}
	if strings.Contains(htmlDoneQ, "Gamma Done Task") || strings.Contains(htmlDoneQ, "Alpha InProgress Task") {
		t.Fatalf("GET /tasks?status=done&q=delta leaked non-matching tasks")
	}

	// 4. Пустой результат поиска: "Ничего не найдено" со ссылкой сброса.
	code, _, htmlEmpty := editorialGetHTML(t, ts, "/tasks?status=done&q=no_such_task_xyz", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks empty search status=%d", code)
	}
	if !strings.Contains(htmlEmpty, "Ничего не найдено") || !strings.Contains(htmlEmpty, `href="/tasks?status=done"`) {
		t.Fatalf("GET /tasks empty search missing empty state or reset link")
	}
}

func TestEditorialProposalsFiltersSearchLocalizationAndNavCounter(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. pending (decision)
	if _, err := repo.CreateProposal(ctx, "", "dev-1", contracts.ProposalDecision, "Pending Decision Prop", "Pending body text."); err != nil {
		t.Fatal(err)
	}
	// 2. approved (note)
	prApp, err := repo.CreateProposal(ctx, "", "dev-1", contracts.ProposalNote, "Approved Note Prop", "Unique approved search phrase.")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.BeginPublication(ctx, prApp.ID, prApp.BlobSHA256, "admin-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ApproveProposal(ctx, prApp.ID, prApp.BlobSHA256, "admin-1", "mat-approved"); err != nil {
		t.Fatal(err)
	}
	// 3. rejected (spec_delta)
	prRej, err := repo.CreateProposal(ctx, "", "dev-1", contracts.ProposalSpecDelta, "Rejected SpecDelta Prop", "Rejected delta body.")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RejectProposal(ctx, prRej.ID, prRej.BlobSHA256, "admin-1", "Out of scope"); err != nil {
		t.Fatal(err)
	}

	cookies := editorialLoginCookie(t, ts, "admin-tok")

	// 1. Общий список /proposals.
	code, hdr, htmlAll := editorialGetHTML(t, ts, "/proposals", cookies)
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /proposals unexpected status=%d", code)
	}
	for _, want := range []string{
		`id="proposals-region"`,
		`id="proposals-tabs"`,
		`id="proposals-clear-search"`,
		`id="proposals-list-wrap"`,
		`<form class="tg-search-bar" method="GET" action="/proposals"`,
		`hx-get="/proposals"`,
		`hx-select-oob="#proposals-tabs,#proposals-clear-search"`,
		`data-count="1">Предложения</a>`,
		"Ожидает",
		"Утверждено",
		"Отклонено",
		"Решение",
		"Заметка",
		"Дельта спецификации",
		`class="tg-status-inline danger"`,
		`class="tg-dot tg-dot-danger"`,
	} {
		if !strings.Contains(htmlAll, want) {
			t.Fatalf("GET /proposals missing %q", want)
		}
	}

	// 2. Фильтр status=rejected: только отклоненное предложение, но счетчик шапки по-прежнему 1.
	code, _, htmlRej := editorialGetHTML(t, ts, "/proposals?status=rejected", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /proposals?status=rejected status=%d", code)
	}
	for _, want := range []string{
		"Rejected SpecDelta Prop",
		"Отклонено",
		"Дельта спецификации",
		`class="tg-status-inline danger"`,
		`class="tg-dot tg-dot-danger"`,
		`data-count="1">Предложения</a>`,
	} {
		if !strings.Contains(htmlRej, want) {
			t.Fatalf("GET /proposals?status=rejected missing %q", want)
		}
	}
	if strings.Contains(htmlRej, "Pending Decision Prop") || strings.Contains(htmlRej, "Approved Note Prop") {
		t.Fatalf("GET /proposals?status=rejected leaked non-rejected proposals")
	}

	// 3. Фильтр status=approved + поиск q=UNIQUE: находит только утвержденное, счетчик шапки по-прежнему 1.
	code, _, htmlAppQ := editorialGetHTML(t, ts, "/proposals?status=approved&q=UNIQUE", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /proposals?status=approved&q=UNIQUE status=%d", code)
	}
	if !strings.Contains(htmlAppQ, "Approved Note Prop") || !strings.Contains(htmlAppQ, `data-count="1">Предложения</a>`) {
		t.Fatalf("GET /proposals?status=approved&q=UNIQUE failed")
	}
	if strings.Contains(htmlAppQ, "Pending Decision Prop") || strings.Contains(htmlAppQ, "Rejected SpecDelta Prop") {
		t.Fatalf("GET /proposals?status=approved&q=UNIQUE leaked other proposals")
	}

	// 4. Пустой поиск.
	code, _, htmlEmpty := editorialGetHTML(t, ts, "/proposals?status=approved&q=nonexistent_prop", cookies)
	if code != http.StatusOK || !strings.Contains(htmlEmpty, "Ничего не найдено") {
		t.Fatalf("GET /proposals empty search missing empty state")
	}
}

func TestEditorialSpecsFiltersSearchLocalizationAndRevokedSafety(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Approved spec (with deep body text beyond 190 chars)
	longAuthBody := "# Auth Core\n\n### Requirement: Sessions\nCookie sessions. " + strings.Repeat("Padding text for excerpt truncation check. ", 6) + "DEEP_SPEC_BODY_TERM_404."
	matApp, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/auth-core/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Auth Core",
		BodyText:    longAuthBody,
	})
	if err != nil {
		t.Fatal(err)
	}
	spApp, _, err := repo.UpsertSpec(ctx, "auth-core", "Auth Core", matApp.ID, matApp.BlobSHA256)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ApproveSpec(ctx, spApp.Slug, spApp.CurrentSHA256, spApp.Revision, "admin-1"); err != nil {
		t.Fatal(err)
	}

	// 2. Draft spec bound to a revoked material containing a secret word
	matRev, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/draft-revoked/spec.md",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Draft Revoked Spec",
		BodyText:    "# Draft Revoked Spec\n\n### Requirement: Hidden\nREVOKED_SECRET_NEEDLE_999.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.UpsertSpec(ctx, "draft-revoked", "Draft Revoked Spec", matRev.ID, matRev.BlobSHA256); err != nil {
		t.Fatal(err)
	}
	if err := repo.RevokeMaterial(ctx, matRev.ID); err != nil {
		t.Fatal(err)
	}

	// 3. Configure maintainer in MAINTAINERS
	if _, err := repo.UpsertCapabilityMaintainer(ctx, "auth-core", "admin-1"); err != nil {
		t.Fatal(err)
	}

	// Verify superseded label helper directly as well.
	if got := specStatusLabel(contracts.SpecSuperseded); got != "Заменена" {
		t.Fatalf("specStatusLabel(superseded) = %q, want Заменена", got)
	}

	cookies := editorialLoginCookie(t, ts, "admin-tok")

	// 1. Общий список /specs: локализованные статусы + MAINTAINERS + админская форма.
	code, hdr, htmlAll := editorialGetHTML(t, ts, "/specs", cookies)
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /specs unexpected status=%d", code)
	}
	for _, want := range []string{
		`id="specs-region"`,
		`id="specs-tabs"`,
		`id="specs-clear-search"`,
		`id="specs-list-wrap"`,
		`<form class="tg-search-bar" method="GET" action="/specs"`,
		`hx-get="/specs"`,
		`hx-select-oob="#specs-tabs,#specs-clear-search"`,
		"Утверждена",
		"Черновик",
		"Мейнтейнеры возможностей (MAINTAINERS)",
		`action="/specs/maintainers"`,
	} {
		if !strings.Contains(htmlAll, want) {
			t.Fatalf("GET /specs missing %q", want)
		}
	}
	if strings.Contains(htmlAll, "REVOKED_SECRET_NEEDLE_999") {
		t.Fatalf("GET /specs leaked revoked material text")
	}

	// 2. Фильтр status=draft: только черновик, MAINTAINERS сохранен.
	code, _, htmlDraft := editorialGetHTML(t, ts, "/specs?status=draft", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /specs?status=draft status=%d", code)
	}
	if !strings.Contains(htmlDraft, "Draft Revoked Spec") || !strings.Contains(htmlDraft, "Мейнтейнеры возможностей (MAINTAINERS)") {
		t.Fatalf("GET /specs?status=draft missing draft spec or MAINTAINERS")
	}
	if strings.Contains(htmlDraft, `href="/s/auth-core"`) {
		t.Fatalf("GET /specs?status=draft leaked approved spec")
	}

	// 3. Поиск по термину за пределами первых 190 символов тела активной спецификации находит ее.
	code, _, htmlDeepSearch := editorialGetHTML(t, ts, "/specs?q=deep_spec_body_term_404", cookies)
	if code != http.StatusOK || !strings.Contains(htmlDeepSearch, `href="/s/auth-core"`) {
		t.Fatalf("GET /specs?q=deep_spec_body_term_404 failed to match deep body text (status=%d)", code)
	}
	if strings.Contains(htmlDeepSearch, `href="/s/draft-revoked"`) {
		t.Fatalf("GET /specs?q=deep_spec_body_term_404 leaked non-matching spec")
	}

	// 4. Поиск по слову из отозванного материала не возвращает скрытую спецификацию и не раскрывает текст.
	code, _, htmlRevSearch := editorialGetHTML(t, ts, "/specs?q=REVOKED_SECRET_NEEDLE_999", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /specs?q=REVOKED_SECRET_NEEDLE_999 status=%d", code)
	}
	if strings.Contains(htmlRevSearch, "Draft Revoked Spec") || strings.Contains(htmlRevSearch, `href="/s/draft-revoked"`) {
		t.Fatalf("GET /specs?q=REVOKED_SECRET_NEEDLE_999 matched revoked material content!")
	}
	if !strings.Contains(htmlRevSearch, "Ничего не найдено") || !strings.Contains(htmlRevSearch, "Мейнтейнеры возможностей (MAINTAINERS)") {
		t.Fatalf("GET /specs?q=REVOKED_SECRET_NEEDLE_999 missing empty state or MAINTAINERS")
	}
}

func TestEditorialInboxL3IndicatorsAndCmdKLayoutSupport(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// P_open: открытая L3
	pOpen, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		GateLevel:    store.GateLevelL3,
		Title:        "L3 Open Escalation",
		BodyMarkdown: "Needs immediate attention.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// P_ans: отвеченная L3
	pAns, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		GateLevel:    store.GateLevelL3,
		Title:        "L3 Answered Escalation",
		BodyMarkdown: "Already answered.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.RecordActionPageResponseTx(ctx, pAns.ID, pAns.ContentSHA256, store.ActionPageResponse{
		ActorID:     "admin-1",
		ActorName:   "Lead",
		SelectedIDs: []string{"A"},
	}, nil); err != nil {
		t.Fatal(err)
	}

	// P_closed: закрытая L3
	pClosed, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		GateLevel:    store.GateLevelL3,
		Title:        "L3 Closed Escalation",
		BodyMarkdown: "Closed escalation.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.CloseActionPage(ctx, pClosed.ID, "admin-1", "Superseded"); err != nil {
		t.Fatal(err)
	}

	cookies := editorialLoginCookie(t, ts, "admin-tok")
	code, _, htmlAll := editorialGetHTML(t, ts, "/inbox?scope=all", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /inbox?scope=all status=%d", code)
	}

	// Проверяем CSS и JS в странице.
	for _, want := range []string{
		`.tg-status-inline.danger { color: var(--danger); }`,
		`ev.code === "KeyK"`,
		`.tg-mail-item a[href^='/p/']`,
	} {
		if !strings.Contains(htmlAll, want) {
			t.Fatalf("GET /inbox?scope=all missing %q", want)
		}
	}

	extractCard := func(pageID string) string {
		marker := `href="/p/` + pageID + `"`
		idx := strings.Index(htmlAll, marker)
		if idx < 0 {
			t.Fatalf("card for page %s not found in /inbox?scope=all", pageID)
		}
		start := strings.LastIndex(htmlAll[:idx], `<li class="tg-mail-item`)
		endRel := strings.Index(htmlAll[idx:], `</li>`)
		if start < 0 || endRel < 0 {
			t.Fatalf("could not isolate <li> card for page %s", pageID)
		}
		return htmlAll[start : idx+endRel+len(`</li>`)]
	}

	openCard := extractCard(pOpen.ID)
	for _, want := range []string{`gate-l3`, `tg-status-inline danger`, `tg-dot-danger`} {
		if !strings.Contains(openCard, want) {
			t.Fatalf("open L3 card missing %q:\n%s", want, openCard)
		}
	}

	ansCard := extractCard(pAns.ID)
	for _, want := range []string{`tg-status-inline ok`, `tg-dot-ok`} {
		if !strings.Contains(ansCard, want) {
			t.Fatalf("answered L3 card missing %q:\n%s", want, ansCard)
		}
	}
	for _, forbidden := range []string{`gate-l3`, `tg-dot-danger`} {
		if strings.Contains(ansCard, forbidden) {
			t.Fatalf("answered L3 card must not contain %q:\n%s", forbidden, ansCard)
		}
	}

	closedCard := extractCard(pClosed.ID)
	for _, forbidden := range []string{`gate-l3`, `tg-dot-danger`, `tg-status-inline danger`} {
		if strings.Contains(closedCard, forbidden) {
			t.Fatalf("closed L3 card must not contain %q:\n%s", forbidden, closedCard)
		}
	}
}

func TestEditorialLoginThemeBootLabelAndNoInlineStyles(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := harness.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Lease Strip Task", TicketKey: "SDD-201", CreatedBy: "dev-1", AssigneeActorID: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	waitPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Waiting Human Page",
		BodyMarkdown: "Waiting for decision.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Continue"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	createEditorialSpec(t, ctx, repo, "no-inline-spec", "No Inline Spec", "## Section\nBody.")
	if _, err := repo.CreateProposal(ctx, "", "dev-1", contracts.ProposalDecision, "No Inline Proposal", "Body text."); err != nil {
		t.Fatal(err)
	}

	// Register active agent lease in waiting_human state via API.
	hbBody := `{"worktree_key":"feat-strip","branch":"feat/strip","task_id":"` + task.ID + `","phase":"implement","state":"waiting_human","waiting_page_id":"` + waitPage.ID + `"}`
	hbReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/leases/heartbeat", strings.NewReader(hbBody))
	hbReq.Header.Set("Authorization", "Bearer dev1-tok")
	hbReq.Header.Set("Content-Type", "application/json")
	hbReq.Header.Set(HeaderExecutorKind, "agent")
	hbReq.Header.Set(HeaderAgentKind, "agy")
	hbReq.Header.Set(HeaderAgentSession, "sess-strip-1")
	hbResp, err := http.DefaultClient.Do(hbReq)
	if err != nil {
		t.Fatal(err)
	}
	hbResp.Body.Close()
	if hbResp.StatusCode != http.StatusOK {
		t.Fatalf("heartbeat failed: %d", hbResp.StatusCode)
	}

	// 1. Unauthenticated GET /tasks and GET /s/no-inline-spec: theme boot, label, isolation, no inline styles.
	for _, path := range []string{"/tasks", "/s/no-inline-spec"} {
		code, hdr, loginHTML := editorialGetHTML(t, ts, path, nil)
		if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
			t.Fatalf("unauth %s bad headers code=%d csp=%q cc=%q", path, code, hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
		}
		for _, want := range []string{`sdd_theme`, `<label class="tg-field-label" for="token-input">`, `id="login-form"`} {
			if !strings.Contains(loginHTML, want) {
				t.Fatalf("unauth %s missing %q", path, want)
			}
		}
		for _, forbidden := range []string{"localStorage.setItem", "sessionStorage", "data-stream-epoch", "data-count=", "Lease Strip Task", "No Inline Spec", `style="`} {
			if strings.Contains(loginHTML, forbidden) {
				t.Fatalf("unauth %s must not contain %q", path, forbidden)
			}
		}
	}

	// 2. Authenticated /inbox and /tasks render shared activeAgentsStrip with proper return_to, /p/{id}, CSRF release form, and no inline styles.
	devCookies := editorialLoginCookie(t, ts, "dev1-tok")
	for _, tc := range []struct {
		path     string
		returnTo string
	}{
		{path: "/inbox", returnTo: "/inbox"},
		{path: "/tasks", returnTo: "/tasks"},
	} {
		code, _, html := editorialGetHTML(t, ts, tc.path, devCookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d", tc.path, code)
		}
		for _, want := range []string{
			`class="tg-agents-strip"`,
			`href="/p/` + waitPage.ID + `"`,
			`action="/leases/release"`,
			`<input type="hidden" name="return_to" value="` + tc.returnTo + `">`,
		} {
			if !strings.Contains(html, want) {
				t.Fatalf("GET %s missing %q", tc.path, want)
			}
		}
		if strings.Contains(html, `style="`) {
			t.Fatalf("GET %s must not contain inline style= attributes", tc.path)
		}
	}

	// 3. Authenticated /proposals and /specs also contain zero inline style= attributes.
	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	for _, path := range []string{"/proposals", "/specs"} {
		code, _, html := editorialGetHTML(t, ts, path, adminCookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, code)
		}
		if strings.Contains(html, `style="`) {
			t.Fatalf("GET %s must not contain inline style= attributes", path)
		}
	}
}




