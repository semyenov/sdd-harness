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

	// Неавторизованный запрос на /s/split-spec: только login-form без счетчиков, SSE и localStorage.
	code, hdr, loginHTML := editorialGetHTML(t, ts, "/s/split-spec", nil)
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP {
		t.Fatalf("unexpected unauth response code=%d csp=%q", code, hdr.Get("Content-Security-Policy"))
	}
	if !strings.Contains(loginHTML, `id="login-form"`) {
		t.Fatalf("expected login-form on unauth /s/split-spec")
	}
	for _, forbidden := range []string{"data-stream-epoch", "data-count=", "localStorage", `class="tg-split"`, "Split Spec"} {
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




