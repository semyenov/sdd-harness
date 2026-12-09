package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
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

	scanner, err := security.NewScanner()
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
	scanner, err := security.NewScanner()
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

	scanner, err := security.NewScanner()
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

	scanner, err := security.NewScanner()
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
			`<script src="` + uiAssets.uiEnhance.path + `"></script>`,
		} {
			if !strings.Contains(html, want) {
				t.Fatalf("GET %s missing %q", path, want)
			}
		}
		if strings.Contains(html, "dev1-tok") {
			t.Fatalf("GET %s leaked bearer token into HTML", path)
		}
	}
	jsCode, _, jsBody := editorialGetHTML(t, ts, uiAssets.uiEnhance.path, nil)
	if jsCode != http.StatusOK || !strings.Contains(jsBody, `"Recovery-Version": "recovery.v1"`) {
		t.Fatalf("GET %s missing Recovery-Version header logic (code=%d)", uiAssets.uiEnhance.path, jsCode)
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

	scanner, err := security.NewScanner()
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

	scanner, err := security.NewScanner()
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

	scanner, err := security.NewScanner()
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
		`<link rel="stylesheet" href="` + uiAssets.styles.path + `">`,
	} {
		if !strings.Contains(htmlSpec, want) {
			t.Fatalf("GET /s/copy-demo missing %q", want)
		}
	}
	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK || !strings.Contains(cssBody, `border: 1px dashed`) {
		t.Fatalf("GET %s missing dashed copyable CSS rule (code=%d)", uiAssets.styles.path, cssCode)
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

	scanner, err := security.NewScanner()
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
		`<link rel="stylesheet" href="` + uiAssets.styles.path + `">`,
		`<script src="` + uiAssets.uiEnhance.path + `"></script>`,
	} {
		if !strings.Contains(htmlPage, want) {
			t.Fatalf("GET /p/%s missing %q", page.ID, want)
		}
	}
	jsCode, _, jsBody := editorialGetHTML(t, ts, uiAssets.uiEnhance.path, nil)
	if jsCode != http.StatusOK || !strings.Contains(jsBody, `[data-copy-url]`) || !strings.Contains(jsBody, `[data-copy-label]`) {
		t.Fatalf("GET %s missing copy-url JS handlers (code=%d)", uiAssets.uiEnhance.path, jsCode)
	}
	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK || !strings.Contains(cssBody, `button.tg-aside-link`) || !strings.Contains(cssBody, `.tg-aside-link.is-copied`) {
		t.Fatalf("GET %s missing copy-link CSS rules (code=%d)", uiAssets.styles.path, cssCode)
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
		`Открыть согласование`,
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
	if strings.Contains(htmlSpecViewer, "Открыть согласование") {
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

func extractHTMLChunk(t *testing.T, html, startMarker, endMarker string) string {
	t.Helper()
	start := strings.Index(html, startMarker)
	if start < 0 {
		t.Fatalf("marker %q not found in HTML", startMarker)
	}
	rest := html[start:]
	end := strings.Index(rest, endMarker)
	if end < 0 {
		t.Fatalf("end marker %q not found after %q", endMarker, startMarker)
	}
	return rest[:end+len(endMarker)]
}

func TestEditorialDetailPagesKickerAndAsideDedup(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev Agent",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev1-tok"),
		Active:    true,
	})
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Lead Reviewer",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("admin-tok"),
		Active:    true,
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Kicker Dedup Task",
		TicketKey:       "SDD-201",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "draft-1",
		Expected: 0,
		Action:   "draft",
		Spec: &store.WorkflowVersion{
			Requirements: map[string]string{"R1": "Первое требование"},
		},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ := repo.ReadWorkflow(ctx, task.ID)
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "req-1",
		Expected: wf.Revision,
		Action:   "request",
		Decision: &store.WorkflowDecision{
			Key:      "req-1",
			Reviewer: "admin-1",
			Action:   "approve",
			Version:  wf.Draft,
		},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ = repo.ReadWorkflow(ctx, task.ID)
	body, err := decisionBody(task.ID, wf)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := store.HashBytes([]byte(body))

	page, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		CreatedByKind:    "agent",
		CreatedByAgent:   "agy",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL2,
		RequirementRef:   "R1",
		VersionRef:       "v2",
		Title:            "L2 Gate Question",
		BodyMarkdown:     "Need review.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	createEditorialSpec(t, ctx, repo, "kicker-spec", "Kicker Spec", "## Section\nBody.")

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")

	// 1. /p/{id}: компактный .tg-kicker и полные метаданные в .tg-aside.
	code, hdr, htmlPage := editorialGetHTML(t, ts, "/p/"+page.ID, adminCookies)
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /p/%s bad response code=%d csp=%q cc=%q", page.ID, code, hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
	}
	pageKicker := extractHTMLChunk(t, htmlPage, `<div class="tg-kicker">`, `</div>`)
	for _, want := range []string{`&larr; Почта`, `Ожидает решения`, `L2`} {
		if !strings.Contains(pageKicker, want) {
			t.Fatalf("/p kicker missing %q: %s", want, pageKicker)
		}
	}
	for _, forbid := range []string{"SDD-201", "R1", "Автор:", "Кому:", "Тред задачи", "Формальное согласование (/r)"} {
		if strings.Contains(pageKicker, forbid) {
			t.Fatalf("/p kicker must not duplicate %q: %s", forbid, pageKicker)
		}
	}
	pageAside := extractHTMLChunk(t, htmlPage, `<aside class="tg-aside"`, `</aside>`)
	for _, want := range []string{"SDD-201", "R1", "<dt>Автор</dt>", "Dev Agent", "Агент · agy", "<dt>Кому</dt>", "Lead Reviewer", "<dt>Создано</dt>", "<dt>Доступ</dt>", "Тред задачи", "Согласование"} {
		if !strings.Contains(pageAside, want) {
			t.Fatalf("/p aside missing %q", want)
		}
	}

	// 2. /t/{id}: компактный .tg-kicker и Версия + Доступ в .tg-aside.
	code, hdr, htmlThread := editorialGetHTML(t, ts, "/t/"+task.ID, adminCookies)
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /t/%s bad response code=%d", task.ID, code)
	}
	threadKicker := extractHTMLChunk(t, htmlThread, `<div class="tg-kicker">`, `</div>`)
	for _, want := range []string{`&larr; Все задачи`, `SDD-201`} {
		if !strings.Contains(threadKicker, want) {
			t.Fatalf("/t kicker missing %q: %s", want, threadKicker)
		}
	}
	for _, forbid := range []string{"Версия:", "Видно команде"} {
		if strings.Contains(threadKicker, forbid) {
			t.Fatalf("/t kicker must not duplicate %q: %s", forbid, threadKicker)
		}
	}
	threadAside := extractHTMLChunk(t, htmlThread, `<aside class="tg-aside"`, `</aside>`)
	for _, want := range []string{"<dt>Версия</dt>", "<dt>Доступ</dt>", "Видно команде"} {
		if !strings.Contains(threadAside, want) {
			t.Fatalf("/t aside missing %q", want)
		}
	}

	// 3. /r/{id}: компактный .tg-kicker без Ревизия и Принимающий; оба поля в .tg-aside.
	code, hdr, htmlReview := editorialGetHTML(t, ts, "/r/"+task.ID+"?snapshot="+snapshot, adminCookies)
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /r/%s bad response code=%d", task.ID, code)
	}
	reviewKicker := extractHTMLChunk(t, htmlReview, `<div class="tg-kicker">`, `</div>`)
	for _, want := range []string{`&larr; Почта`, `Согласование`} {
		if !strings.Contains(reviewKicker, want) {
			t.Fatalf("/r kicker missing %q: %s", want, reviewKicker)
		}
	}
	for _, forbid := range []string{"Ревизия", "Принимающий:"} {
		if strings.Contains(reviewKicker, forbid) {
			t.Fatalf("/r kicker must not duplicate %q: %s", forbid, reviewKicker)
		}
	}
	reviewAside := extractHTMLChunk(t, htmlReview, `<aside class="tg-aside"`, `</aside>`)
	for _, want := range []string{"<dt>Ревизия</dt>", "<dt>Принимающий</dt>", "Lead Reviewer"} {
		if !strings.Contains(reviewAside, want) {
			t.Fatalf("/r aside missing %q", want)
		}
	}

	// 4. /s/{slug}: компактный .tg-kicker без rev; Ревизия сохранена в .tg-aside.
	code, hdr, htmlSpec := editorialGetHTML(t, ts, "/s/kicker-spec", adminCookies)
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /s/kicker-spec bad response code=%d", code)
	}
	specKicker := extractHTMLChunk(t, htmlSpec, `<div class="tg-kicker">`, `</div>`)
	for _, want := range []string{`&larr; Все спецификации`} {
		if !strings.Contains(specKicker, want) {
			t.Fatalf("/s kicker missing %q: %s", want, specKicker)
		}
	}
	if strings.Contains(specKicker, "rev ") {
		t.Fatalf("/s kicker must not duplicate rev: %s", specKicker)
	}
	specAside := extractHTMLChunk(t, htmlSpec, `<aside class="tg-aside"`, `</aside>`)
	if !strings.Contains(specAside, "<dt>Ревизия</dt><dd>rev ") {
		t.Fatalf("/s aside missing revision row")
	}
}

func TestEditorialMobileTOCAndScrollspy(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	createEditorialSpec(t, ctx, repo, "mobile-toc-spec", "Mobile TOC Spec", "# Overview\n\n## Architecture\nBody.\n\n### Auth Flow\nDetails.")
	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:       "Mobile TOC Task",
		TicketKey:   "SDD-202",
		Description: "## Scope\nDetails.\n\n### Risks\nNotes.",
		CreatedBy:   "admin-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	page, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		Title:        "Mobile TOC Action Page",
		BodyMarkdown: "## Context\nText.\n\n### Decision\nPick one.",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Option A"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	for _, tc := range []struct {
		path    string
		wantH2  string
		wantH3  string
		noTitle string
	}{
		{path: "/s/mobile-toc-spec", wantH2: "Architecture", wantH3: "Auth Flow", noTitle: "Overview"},
		{path: "/p/" + page.ID, wantH2: "Context", wantH3: "Decision"},
		{path: "/t/" + task.ID, wantH2: "Scope", wantH3: "Risks"},
	} {
		code, _, html := editorialGetHTML(t, ts, tc.path, adminCookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d", tc.path, code)
		}
		mobileTOC := extractHTMLChunk(t, html, `<details class="tg-toc-mobile">`, `</details>`)
		if strings.Contains(mobileTOC, `<details class="tg-toc-mobile" open`) {
			t.Fatalf("GET %s mobile TOC must be collapsed by default", tc.path)
		}
		for _, want := range []string{`Оглавление (2)`, `class="tg-toc-mobile-list"`, tc.wantH2, tc.wantH3} {
			if !strings.Contains(mobileTOC, want) {
				t.Fatalf("GET %s mobile TOC missing %q", tc.path, want)
			}
		}
		desktopTOC := extractHTMLChunk(t, html, `<nav class="tg-aside-card tg-toc-desktop" aria-label="Оглавление">`, `</nav>`)
		for _, want := range []string{`class="tg-toc"`, tc.wantH2, tc.wantH3} {
			if !strings.Contains(desktopTOC, want) {
				t.Fatalf("GET %s desktop TOC missing %q", tc.path, want)
			}
		}
		if tc.noTitle != "" {
			if strings.Contains(mobileTOC, tc.noTitle) || strings.Contains(desktopTOC, tc.noTitle) {
				t.Fatalf("GET %s TOC must exclude h1 %q", tc.path, tc.noTitle)
			}
		}
	}

	for _, wantJS := range []string{"initTocScrollspy", "IntersectionObserver", "is-active", "aria-current", "location", "htmx:afterSwap", "htmx:historyRestore", "details.tg-toc-mobile"} {
		if !strings.Contains(uiEnhanceJS, wantJS) {
			t.Fatalf("ui_enhance.js missing scrollspy logic %q", wantJS)
		}
	}
	for _, wantCSS := range []string{".tg-toc-mobile", ".tg-toc-desktop", "@media (max-width: 1039px)", ".tg-toc a.is-active"} {
		if !strings.Contains(telegraphBaseCSS, wantCSS) {
			t.Fatalf("styles.css missing TOC style %q", wantCSS)
		}
	}
}

func extractAttrValue(t *testing.T, html, attrPrefix string) string {
	t.Helper()
	idx := strings.Index(html, attrPrefix)
	if idx < 0 {
		t.Fatalf("attribute %q not found in HTML", attrPrefix)
	}
	rest := html[idx+len(attrPrefix):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		t.Fatalf("unterminated attribute %q in HTML", attrPrefix)
	}
	return rest[:end]
}

func TestUIVersionedStaticAssetsCachingETag304And404(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Unauthenticated request renders login.html with versioned stylesheet, strict CSP, no-store, no inline CSS, and no data-logout.
	codeLogin, hdrLogin, htmlLogin := editorialGetHTML(t, ts, "/inbox", nil)
	if codeLogin != http.StatusOK {
		t.Fatalf("unauth GET /inbox status=%d, want 200", codeLogin)
	}
	if hdrLogin.Get("Content-Security-Policy") != actionPageCSP || hdrLogin.Get("Cache-Control") != "no-store" {
		t.Fatalf("login.html headers mismatch: csp=%q cc=%q", hdrLogin.Get("Content-Security-Policy"), hdrLogin.Get("Cache-Control"))
	}
	if !strings.Contains(htmlLogin, `id="login-form"`) {
		t.Fatalf("unauth GET /inbox did not render login form")
	}
	wantCSSLink := `<link rel="stylesheet" href="` + uiAssets.styles.path + `">`
	if !strings.Contains(htmlLogin, wantCSSLink) {
		t.Fatalf("login.html missing versioned stylesheet link %q", wantCSSLink)
	}
	if strings.Contains(htmlLogin, ".tg-topbar-wrap {") || strings.Contains(htmlLogin, "data-logout") {
		t.Fatalf("login.html must not inline styles.css or render data-logout")
	}

	// 2. Public GET/HEAD for all 3 versioned assets without sdd_session cookie + ETag / 304.
	cases := []struct {
		asset       staticAsset
		wantCT      string
		wantSnippet string
	}{
		{uiAssets.styles, "text/css; charset=utf-8", ".tg-topbar-wrap"},
		{uiAssets.htmx, "application/javascript; charset=utf-8", "htmx"},
		{uiAssets.uiEnhance, "application/javascript; charset=utf-8", `"Recovery-Version": "recovery.v1"`},
	}
	for _, tc := range cases {
		code, hdr, body := editorialGetHTML(t, ts, tc.asset.path, nil)
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d, want 200", tc.asset.path, code)
		}
		if hdr.Get("Content-Type") != tc.wantCT {
			t.Fatalf("GET %s Content-Type=%q, want %q", tc.asset.path, hdr.Get("Content-Type"), tc.wantCT)
		}
		if hdr.Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Fatalf("GET %s Cache-Control=%q", tc.asset.path, hdr.Get("Cache-Control"))
		}
		if hdr.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("GET %s X-Content-Type-Options=%q", tc.asset.path, hdr.Get("X-Content-Type-Options"))
		}
		etag := hdr.Get("ETag")
		if etag == "" || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
			t.Fatalf("GET %s expected strong quoted ETag, got %q", tc.asset.path, etag)
		}
		if !strings.Contains(body, tc.wantSnippet) {
			t.Fatalf("GET %s body missing %q", tc.asset.path, tc.wantSnippet)
		}

		// HEAD returns 200 with empty body and matching headers.
		headReq, err := http.NewRequest(http.MethodHead, ts.URL+tc.asset.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		headResp, err := http.DefaultClient.Do(headReq)
		if err != nil {
			t.Fatal(err)
		}
		headBody, _ := io.ReadAll(headResp.Body)
		_ = headResp.Body.Close()
		if headResp.StatusCode != http.StatusOK || len(headBody) != 0 || headResp.Header.Get("ETag") != etag {
			t.Fatalf("HEAD %s status=%d bodyLen=%d etag=%q", tc.asset.path, headResp.StatusCode, len(headBody), headResp.Header.Get("ETag"))
		}

		// If-None-Match (strong and weak) -> 304 Not Modified.
		for _, inm := range []string{etag, "W/" + etag} {
			req304, err := http.NewRequest(http.MethodGet, ts.URL+tc.asset.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req304.Header.Set("If-None-Match", inm)
			resp304, err := http.DefaultClient.Do(req304)
			if err != nil {
				t.Fatal(err)
			}
			body304, _ := io.ReadAll(resp304.Body)
			_ = resp304.Body.Close()
			if resp304.StatusCode != http.StatusNotModified || len(body304) != 0 {
				t.Fatalf("GET %s If-None-Match=%q status=%d bodyLen=%d, want 304 empty", tc.asset.path, inm, resp304.StatusCode, len(body304))
			}
			if resp304.Header.Get("ETag") != etag || resp304.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
				t.Fatalf("304 response missing ETag or Cache-Control headers")
			}
		}

		// Multiple If-None-Match header lines (RFC 9110) where second header matches ETag -> 304 Not Modified.
		reqMultiINM, err := http.NewRequest(http.MethodGet, ts.URL+tc.asset.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		reqMultiINM.Header.Add("If-None-Match", `"other-etag"`)
		reqMultiINM.Header.Add("If-None-Match", etag)
		respMultiINM, err := http.DefaultClient.Do(reqMultiINM)
		if err != nil {
			t.Fatal(err)
		}
		bodyMultiINM, _ := io.ReadAll(respMultiINM.Body)
		_ = respMultiINM.Body.Close()
		if respMultiINM.StatusCode != http.StatusNotModified || len(bodyMultiINM) != 0 {
			t.Fatalf("GET %s with multi If-None-Match headers status=%d bodyLen=%d, want 304 empty", tc.asset.path, respMultiINM.StatusCode, len(bodyMultiINM))
		}
	}

	// 3. Unknown, mismatched hash, or traversal paths return 404.
	for _, badPath := range []string{
		"/assets/styles.invalid.css",
		"/assets/unknown.js",
		"/assets/styles.css",
		"/assets/../styles.css",
	} {
		code, _, _ := editorialGetHTML(t, ts, badPath, nil)
		if code != http.StatusNotFound {
			t.Fatalf("GET %s status=%d, want 404", badPath, code)
		}
	}
}

func TestEditorialReviewPageKeyCopyAndRequirementDiff(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev", Role: contracts.RoleMember, TokenHash: store.HashToken("dev-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Diff Review Task", TicketKey: "SDD-203", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	// v1: R1 + R2, затем утверждаем v1.
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "draft-v1",
		Expected: 0,
		Action:   "draft",
		Spec: &store.WorkflowVersion{
			Requirements: map[string]string{
				"R1": "Старое требование R1",
				"R2": "Удаляемое требование R2",
			},
		},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ := repo.ReadWorkflow(ctx, task.ID)
	if _, err := repo.WriteWorkflow(ctx, task.ID, "admin-1", store.WorkflowCommand{
		Key:      "approve-v1",
		Expected: wf.Revision,
		Action:   "approve",
		Version:  wf.Draft,
	}, true); err != nil {
		t.Fatal(err)
	}

	// v2: R1 изменено, R2 удалено, R3 добавлено.
	wf, _ = repo.ReadWorkflow(ctx, task.ID)
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "draft-v2",
		Expected: wf.Revision,
		Action:   "draft",
		Spec: &store.WorkflowVersion{
			Requirements: map[string]string{
				"R1": "Новое требование R1",
				"R3": "Добавленное требование R3",
			},
		},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ = repo.ReadWorkflow(ctx, task.ID)
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "req-v2",
		Expected: wf.Revision,
		Action:   "request",
		Decision: &store.WorkflowDecision{Key: "req-v2", Reviewer: "admin-1", Action: "approve", Version: wf.Draft},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ = repo.ReadWorkflow(ctx, task.ID)
	bodyV2, err := decisionBody(task.ID, wf)
	if err != nil {
		t.Fatal(err)
	}
	snapV2 := store.HashBytes([]byte(bodyV2))

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:                 repo,
		Scanner:              scanner,
		WorkflowReviewerKeys: map[string]string{"admin-1": pubB64},
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	code, _, html := editorialGetHTML(t, ts, "/r/"+task.ID+"?snapshot="+snapV2, adminCookies)
	if code != http.StatusOK {
		t.Fatalf("GET /r/%s status=%d", task.ID, code)
	}

	// Проверяем копируемый ключ браузера без innerHTML в скрипте согласования.
	reviewScript := extractHTMLChunk(t, html, `const expectedPub =`, `</script>`)
	for _, want := range []string{
		`id="browser-key-row"`,
		`id="browser-key-copy" class="tg-copyable"`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("GET /r missing key copy markup %q", want)
		}
	}
	for _, want := range []string{
		`createElement("button")`,
		`copyBtn.className = "tg-copyable"`,
		`setAttribute("data-copy-text", pub)`,
		`sdd-reviewer-keys`,
	} {
		if !strings.Contains(reviewScript, want) {
			t.Fatalf("GET /r review script missing %q", want)
		}
	}
	if strings.Contains(reviewScript, "innerHTML") {
		t.Fatalf("GET /r review script must not use innerHTML")
	}

	// Проверяем структурированный diff требований вместо плоского "Ранее:".
	for _, want := range []string{
		`tg-req-changed`,
		`tg-req-removed`,
		`tg-req-added`,
		`class="tg-req-diff"`,
		`class="tg-req-diff-prev"`,
		`>Было</span>`,
		`Старое требование R1`,
		`class="tg-req-diff-curr"`,
		`>Стало</span>`,
		`Новое требование R1`,
		`Удаляемое требование R2`,
		`Добавленное требование R3`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("GET /r missing diff markup %q", want)
		}
	}
	if strings.Contains(html, "Ранее:") {
		t.Fatalf("GET /r must not render legacy flat 'Ранее:' line")
	}
	for _, wantCSS := range []string{".tg-req-diff", ".tg-req-diff-prev", ".tg-req-diff-curr", ".tg-req-added", ".tg-req-removed", ".tg-req-changed"} {
		if !strings.Contains(telegraphBaseCSS, wantCSS) {
			t.Fatalf("styles.css missing requirement diff style %q", wantCSS)
		}
	}
}

func TestEditorialThreadComposerDraftAndNoInlineScript(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Composer Draft Task", TicketKey: "SDD-204", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}

	devCookie, devCSRF := loginCookieSession(t, ts.URL, "dev1-tok")
	code, _, html := editorialGetHTML(t, ts, "/t/"+task.ID, []*http.Cookie{devCookie})
	if code != http.StatusOK {
		t.Fatalf("GET /t/%s status=%d", task.ID, code)
	}

	replyBox := extractHTMLChunk(t, html, `<section class="tg-section" id="reply-box">`, `</section>`)
	if strings.Contains(strings.ToLower(replyBox), "<script") {
		t.Fatalf("#reply-box must not contain inline <script>")
	}
	for _, want := range []string{
		`data-thread-composer`,
		`data-task-id="` + task.ID + `"`,
		`data-current-actor="dev-1"`,
	} {
		if !strings.Contains(replyBox, want) {
			t.Fatalf("#reply-box missing %q", want)
		}
	}

	for _, wantJS := range []string{
		"initThreadComposer",
		"sdd_thread_draft_v1:",
		"sessionStorage",
		".tg-quote-btn[data-parent]",
		"#reply-delivery-hint",
		"htmx:afterSwap",
		"htmx:historyRestore",
	} {
		if !strings.Contains(uiEnhanceJS, wantJS) {
			t.Fatalf("ui_enhance.js missing composer logic %q", wantJS)
		}
	}
	for _, forbidJS := range []string{"_csrf", "sdd_session"} {
		if strings.Contains(uiEnhanceJS, forbidJS) {
			t.Fatalf("ui_enhance.js must not reference %q", forbidJS)
		}
	}

	// Проверяем no-JS отправку POST /t/{id}/reply -> 303 See Other.
	form := url.Values{
		"_csrf":         {devCSRF},
		"body_markdown": {"Ответ без JavaScript"},
		"kind":          {"reply"},
	}
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/t/"+task.ID+"/reply", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(devCookie)
	noRedirectClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := noRedirectClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /t/%s/reply status=%d want 303", task.ID, resp.StatusCode)
	}
	_, _, updatedHTML := editorialGetHTML(t, ts, "/t/"+task.ID, []*http.Cookie{devCookie})
	if !strings.Contains(updatedHTML, "Ответ без JavaScript") {
		t.Fatalf("reply posted without JS did not appear in thread")
	}
}

func TestEditorialMultipleReviewAnnotations(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:                 repo,
		Scanner:              scanner,
		WorkflowReviewerKeys: map[string]string{"admin-1": pubB64},
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Multi Annotations Task", TicketKey: "SDD-205", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	pageSingle, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Multi-Annotation Single Page",
		BodyMarkdown: "Review both files.",
		Mode:         store.ActionPageModeSingle,
		AllowComment: true,
		Options:      []store.ActionPageOption{{ID: "changes", Label: "Нужны правки"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pageConfirm, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Single-Row No-JS Confirm Page",
		BodyMarkdown: "Confirm with one note.",
		Mode:         store.ActionPageModeConfirm,
		AllowComment: true,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	noRedirectClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1. /p/{id}: разметка data-ann-rows / .tg-ann-row / data-ann-add / data-ann-remove.
	code, _, htmlSingle := editorialGetHTML(t, ts, "/p/"+pageSingle.ID, []*http.Cookie{adminCookie})
	if code != http.StatusOK {
		t.Fatalf("GET /p/%s status=%d", pageSingle.ID, code)
	}
	for _, want := range []string{`data-ann-rows`, `data-ann-max="50"`, `class="tg-ann-row"`, `data-ann-add`, `data-ann-remove`, `name="annotation_file_path"`, `name="annotation_comment"`} {
		if !strings.Contains(htmlSingle, want) {
			t.Fatalf("GET /p/%s missing %q", pageSingle.ID, want)
		}
	}

	// 2. Fail-closed: секрет в замечании блокируется.
	secretForm := url.Values{
		"_csrf":                      {adminCSRF},
		"page_sha256":                {pageSingle.ContentSHA256},
		"option_id":                  {"changes"},
		"annotation_file_path":       {"internal/api/server.go"},
		"annotation_line_range":      {"1-5"},
		"annotation_requirement_ref": {"R1"},
		"annotation_comment":         {"token ghp_1234567890abcdefghijklmnopqrstuvwx1234"},
	}
	reqSec, _ := http.NewRequest(http.MethodPost, ts.URL+"/p/"+pageSingle.ID+"/respond", strings.NewReader(secretForm.Encode()))
	reqSec.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSec.AddCookie(adminCookie)
	respSec, err := noRedirectClient.Do(reqSec)
	if err != nil {
		t.Fatal(err)
	}
	respSec.Body.Close()
	if respSec.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on secret in annotation, got %d", respSec.StatusCode)
	}

	// 3. Отправка двух структурированных замечаний на /p/{id}/respond.
	multiForm := url.Values{
		"_csrf":                      {adminCSRF},
		"page_sha256":                {pageSingle.ContentSHA256},
		"option_id":                  {"changes"},
		"annotation_file_path":       {"internal/api/review_page.go", "internal/api/templates/thread.html"},
		"annotation_line_range":      {"10-20", "45-60"},
		"annotation_requirement_ref": {"R1", "R2"},
		"annotation_comment":         {"Первое замечание к diff", "Второе замечание к композеру"},
	}
	reqMulti, _ := http.NewRequest(http.MethodPost, ts.URL+"/p/"+pageSingle.ID+"/respond", strings.NewReader(multiForm.Encode()))
	reqMulti.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqMulti.AddCookie(adminCookie)
	respMulti, err := noRedirectClient.Do(reqMulti)
	if err != nil {
		t.Fatal(err)
	}
	respMulti.Body.Close()
	if respMulti.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /p/%s/respond status=%d want 303", pageSingle.ID, respMulti.StatusCode)
	}
	storedPage, err := repo.GetActionPage(ctx, pageSingle.ID)
	if err != nil || storedPage.Response == nil || len(storedPage.Response.Annotations) != 2 {
		t.Fatalf("expected 2 stored annotations on action page, got %+v err=%v", storedPage.Response, err)
	}
	_, _, receiptPageHTML := editorialGetHTML(t, ts, "/p/"+pageSingle.ID, []*http.Cookie{adminCookie})
	_, _, threadHTML := editorialGetHTML(t, ts, "/t/"+task.ID, []*http.Cookie{adminCookie})
	for _, want := range []string{"Первое замечание к diff", "Второе замечание к композеру"} {
		if !strings.Contains(receiptPageHTML, want) {
			t.Fatalf("/p receipt missing annotation %q", want)
		}
		if !strings.Contains(threadHTML, want) {
			t.Fatalf("/t thread missing annotation %q", want)
		}
	}

	// 4. Graceful degradation без JS: отправка одной базовой строки на confirm-странице.
	singleRowForm := url.Values{
		"_csrf":                      {adminCSRF},
		"page_sha256":                {pageConfirm.ContentSHA256},
		"option_id":                  {"ok"},
		"annotation_file_path":       {"internal/api/page_templates.go"},
		"annotation_line_range":      {"1-10"},
		"annotation_requirement_ref": {"R3"},
		"annotation_comment":         {"Базовое замечание без JS"},
	}
	reqOne, _ := http.NewRequest(http.MethodPost, ts.URL+"/p/"+pageConfirm.ID+"/respond", strings.NewReader(singleRowForm.Encode()))
	reqOne.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqOne.AddCookie(adminCookie)
	respOne, err := noRedirectClient.Do(reqOne)
	if err != nil {
		t.Fatal(err)
	}
	respOne.Body.Close()
	if respOne.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /p/%s/respond status=%d want 303", pageConfirm.ID, respOne.StatusCode)
	}

	// 5. /r/{id}: разметка #ann-box + подпись v2 для массива из 2 замечаний.
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "draft-ann",
		Expected: 0,
		Action:   "draft",
		Spec:     &store.WorkflowVersion{Requirements: map[string]string{"R1": "Требование для замечаний"}},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ := repo.ReadWorkflow(ctx, task.ID)
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "req-ann",
		Expected: wf.Revision,
		Action:   "request",
		Decision: &store.WorkflowDecision{Key: "req-ann", Reviewer: "admin-1", Action: "approve", Version: wf.Draft},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ = repo.ReadWorkflow(ctx, task.ID)
	body, err := decisionBody(task.ID, wf)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := store.HashBytes([]byte(body))

	codeR, _, htmlR := editorialGetHTML(t, ts, "/r/"+task.ID+"?snapshot="+snapshot, []*http.Cookie{adminCookie})
	if codeR != http.StatusOK {
		t.Fatalf("GET /r/%s status=%d", task.ID, codeR)
	}
	for _, want := range []string{
		`id="ann-box"`,
		`data-ann-rows`,
		`class="tg-ann-row"`,
		`data-ann-field="file_path"`,
		`data-ann-field="line_range"`,
		`data-ann-field="requirement_ref"`,
		`data-ann-field="comment"`,
		`data-ann-add`,
		`data-ann-remove`,
		`#ann-box .tg-ann-row`,
		`sdd-harness/chat-confirmation/v2`,
	} {
		if !strings.Contains(htmlR, want) {
			t.Fatalf("GET /r/%s missing %q", task.ID, want)
		}
	}

	anns := []store.ReviewAnnotation{
		{FilePath: "internal/api/review_page.go", LineRange: "20-30", RequirementRef: "R1", Comment: "Замечание 1 при подписи v2"},
		{FilePath: "internal/api/templates/review_page.html", LineRange: "50-65", RequirementRef: "R1", Comment: "Замечание 2 при подписи v2"},
	}
	annJSON, err := json.Marshal(anns)
	if err != nil {
		t.Fatal(err)
	}
	annSum := sha256.Sum256(annJSON)
	annSHA := hex.EncodeToString(annSum[:])
	signText := strings.Join([]string{"sdd-harness/chat-confirmation/v2", task.ID, snapshot, annSHA}, "\n")
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(signText)))

	confirmPayload, err := json.Marshal(map[string]any{
		"snapshot":    snapshot,
		"signature":   sig,
		"annotations": anns,
	})
	if err != nil {
		t.Fatal(err)
	}
	reqConf, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tasks/"+task.ID+"/workflow/decision/confirm", strings.NewReader(string(confirmPayload)))
	reqConf.Header.Set("Content-Type", "application/json")
	reqConf.Header.Set("X-CSRF-Token", adminCSRF)
	reqConf.AddCookie(adminCookie)
	respConf, err := http.DefaultClient.Do(reqConf)
	if err != nil {
		t.Fatal(err)
	}
	rawConf, _ := io.ReadAll(respConf.Body)
	respConf.Body.Close()
	if respConf.StatusCode != http.StatusOK {
		t.Fatalf("confirm with 2 annotations failed status=%d body=%s", respConf.StatusCode, string(rawConf))
	}

	_, _, closedReviewHTML := editorialGetHTML(t, ts, "/r/"+task.ID+"?snapshot="+snapshot, []*http.Cookie{adminCookie})
	for _, want := range []string{"Замечание 1 при подписи v2", "Замечание 2 при подписи v2"} {
		if !strings.Contains(closedReviewHTML, want) {
			t.Fatalf("closed /r receipt missing %q", want)
		}
	}
}

func TestUISSEContinuousSoftRefreshHTMXBarAndMobileNav(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	page, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "SSE Soft Refresh Page",
		BodyMarkdown: "Body content",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	devCookies := editorialLoginCookie(t, ts, "dev1-tok")

	pages := []struct {
		path      string
		extraWant string
	}{
		{"/inbox", `id="inbox-list-wrap"`},
		{"/events", `id="events-list-wrap"`},
		{"/tasks", `id="tasks-list-wrap"`},
		{"/proposals", `id="proposals-list-wrap"`},
		{"/p/" + page.ID, `data-stream-epoch="`},
	}

	for _, p := range pages {
		code, hdr, html := editorialGetHTML(t, ts, p.path, devCookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d, want 200", p.path, code)
		}
		if hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
			t.Fatalf("GET %s headers mismatch: csp=%q cc=%q", p.path, hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
		}
		for _, want := range []string{
			`<link rel="stylesheet" href="` + uiAssets.styles.path + `">`,
			`<script src="` + uiAssets.htmx.path + `"></script>`,
			`<script src="` + uiAssets.uiEnhance.path + `"></script>`,
			`htmx.config.allowEval=false`,
			`data-stream-epoch="`,
			`data-stream-cursor="`,
			`id="tg-htmx-bar"`,
			`<dialog id="tg-cmdk"`,
			`id="tg-sse-toast"`,
			`id="tg-nav-inbox"`,
			`id="tg-nav-proposals"`,
			p.extraWant,
		} {
			if !strings.Contains(html, want) {
				t.Fatalf("GET %s missing %q", p.path, want)
			}
		}
		if strings.Contains(html, ".tg-topbar-wrap {") || strings.Contains(html, `"Recovery-Version": "recovery.v1"`) {
			t.Fatalf("GET %s must not inline styles.css or ui_enhance.js", p.path)
		}
	}

	// Verify ui_enhance.js contract: continuous SSE, soft refresh via htmx.ajax, active-input guard, HTMX bar, logout, no token storage.
	jsCode, _, jsBody := editorialGetHTML(t, ts, uiAssets.uiEnhance.path, nil)
	if jsCode != http.StatusOK {
		t.Fatalf("GET %s status=%d", uiAssets.uiEnhance.path, jsCode)
	}
	for _, want := range []string{
		`"Recovery-Version": "recovery.v1"`,
		`htmx.ajax`,
		`#inbox-list-wrap`,
		`#events-list-wrap`,
		`#tasks-list-wrap`,
		`#proposals-list-wrap`,
		`tg-nav-inbox`,
		`tg-nav-proposals`,
		`tg-htmx-bar`,
		`is-loading`,
		`htmx:beforeRequest`,
		`htmx:afterRequest`,
		`pendingSoftToastInfo`,
		`onDeferred(deferredInfo)`,
		`).finally(() => {`,
		`isEditable(active)`,
		`dialog[open]`,
		`:popover-open`,
		`[data-logout]`,
		`/api/v1/auth/session`,
		`X-CSRF-Token`,
	} {
		if !strings.Contains(jsBody, want) {
			t.Fatalf("ui_enhance.js missing %q", want)
		}
	}
	if strings.Contains(jsBody, "htmx:responseError") {
		t.Fatalf("ui_enhance.js must not double-decrement htmxInFlight on htmx:responseError")
	}
	if strings.Contains(jsBody, "notified = true") {
		t.Fatalf("ui_enhance.js must not stop SSE stream after first event")
	}
	if strings.Contains(jsBody, "sdd_session") || strings.Contains(jsBody, "_csrf") {
		t.Fatalf("ui_enhance.js must not store session or CSRF tokens")
	}

	// Verify styles.css contract: HTMX progress bar, reduced motion, mobile <640px horizontal scroll and hidden .tg-kbd, no external URLs.
	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK {
		t.Fatalf("GET %s status=%d", uiAssets.styles.path, cssCode)
	}
	for _, want := range []string{
		`.tg-htmx-bar`,
		`.tg-htmx-bar.is-loading`,
		`prefers-reduced-motion: reduce`,
		`.tg-popover-logout`,
		`@media (max-width: 640px)`,
		`overflow-x: auto;`,
		`flex-wrap: nowrap;`,
		`.tg-topnav-right .tg-kbd { display: none; }`,
	} {
		if !strings.Contains(cssBody, want) {
			t.Fatalf("styles.css missing %q", want)
		}
	}
	for _, forbidden := range []string{"http://", "https://", "data:image/"} {
		if strings.Contains(cssBody, forbidden) {
			t.Fatalf("styles.css must not contain external or image URL %q", forbidden)
		}
	}
}

func TestUIPopoverLogoutForMemberAndViewerAndNoFormOnAnsweredPage(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Viewer 1", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer1-tok"), Active: true})

	page, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Answered Page Logout Invariant",
		BodyMarkdown: "Decided",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "OK"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.RecordActionPageResponseTx(ctx, page.ID, page.ContentSHA256, store.ActionPageResponse{
		ActorID:     "dev-1",
		ActorName:   "Dev 1",
		SelectedIDs: []string{"A"},
	}, nil); err != nil {
		t.Fatal(err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	for _, tc := range []struct {
		name  string
		token string
	}{
		{"member", "dev1-tok"},
		{"viewer", "viewer1-tok"},
	} {
		cookies := editorialLoginCookie(t, ts, tc.token)

		// 1. /inbox has data-logout + data-csrf-token inside #tg-prefs-popover.
		codeInbox, _, htmlInbox := editorialGetHTML(t, ts, "/inbox", cookies)
		if codeInbox != http.StatusOK {
			t.Fatalf("%s GET /inbox status=%d", tc.name, codeInbox)
		}
		if !strings.Contains(htmlInbox, `data-logout data-csrf-token="`) {
			t.Fatalf("%s GET /inbox missing logout button in #tg-prefs-popover", tc.name)
		}

		// 2. Answered /p/{id} has data-logout but MUST NOT contain any <form> element.
		codePage, _, htmlPage := editorialGetHTML(t, ts, "/p/"+page.ID, cookies)
		if codePage != http.StatusOK {
			t.Fatalf("%s GET /p/%s status=%d", tc.name, page.ID, codePage)
		}
		if !strings.Contains(htmlPage, `data-logout data-csrf-token="`) {
			t.Fatalf("%s answered /p/%s missing logout button", tc.name, page.ID)
		}
		if strings.Contains(htmlPage, "<form") {
			t.Fatalf("%s answered /p/%s must not contain any <form> element", tc.name, page.ID)
		}

		csrf := extractAttrValue(t, htmlPage, `data-logout data-csrf-token="`)
		if csrf == "" {
			t.Fatalf("%s extracted empty csrf token", tc.name)
		}

		// 3. Invalid CSRF token on DELETE /api/v1/auth/session is rejected with 403.
		badReq, err := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/auth/session", nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cookies {
			badReq.AddCookie(c)
		}
		badReq.Header.Set("X-CSRF-Token", "wrong-csrf")
		badResp, err := http.DefaultClient.Do(badReq)
		if err != nil {
			t.Fatal(err)
		}
		_ = badResp.Body.Close()
		if badResp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s DELETE /api/v1/auth/session with wrong CSRF status=%d, want 403", tc.name, badResp.StatusCode)
		}

		// 4. Valid CSRF token revokes the session for both member and viewer.
		delReq, err := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/auth/session", nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cookies {
			delReq.AddCookie(c)
		}
		delReq.Header.Set("X-CSRF-Token", csrf)
		delResp, err := http.DefaultClient.Do(delReq)
		if err != nil {
			t.Fatal(err)
		}
		_ = delResp.Body.Close()
		if delResp.StatusCode != http.StatusOK {
			t.Fatalf("%s DELETE /api/v1/auth/session status=%d, want 200", tc.name, delResp.StatusCode)
		}

		// 5. Subsequent GET /inbox with revoked cookie renders login.html without data-logout.
		codeAfter, _, htmlAfter := editorialGetHTML(t, ts, "/inbox", cookies)
		if codeAfter != http.StatusOK || !strings.Contains(htmlAfter, `id="login-form"`) || strings.Contains(htmlAfter, "data-logout") {
			t.Fatalf("%s GET /inbox after logout did not render clean login.html (code=%d)", tc.name, codeAfter)
		}
	}
}

func TestEditorialSpecsMaintainersCompactMatrix(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	_ = mem.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Team Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = mem.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: mem, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	for _, slug := range []string{"action-pages", "tui-cli"} {
		mat, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
			ExternalKey: "openspec/specs/" + slug + "/spec.md",
			Zone:        contracts.ZoneConfirmed,
			Title:       "Capability: " + slug,
			BodyText:    "# Capability: " + slug + "\n\n### Requirement: R1\nBody.",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := mem.UpsertSpec(ctx, slug, "Capability: "+slug, mat.ID, mat.BlobSHA256); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := mem.UpsertCapabilityMaintainer(ctx, "action-pages", "dev-1"); err != nil {
		t.Fatal(err)
	}

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	memberCookies := editorialLoginCookie(t, ts, "dev-tok")

	// 1. Администратор видит бейдж на карточке action-pages, матрицу обеих capabilities, предвыбранного dev-1 и datalist.
	codeAdmin, _, htmlAdmin := editorialGetHTML(t, ts, "/specs", adminCookies)
	if codeAdmin != http.StatusOK {
		t.Fatalf("GET /specs (admin) status=%d", codeAdmin)
	}
	for _, want := range []string{
		`Мейнтейнер: <strong>Developer 1</strong>`,
		`class="tg-maint-table"`,
		`<input type="hidden" name="capability" value="action-pages">`,
		`<input type="hidden" name="capability" value="tui-cli">`,
		`<option value="dev-1" selected>Developer 1 (dev-1)</option>`,
		`action="/specs/maintainers/delete"`,
		`list="maint-capabilities-list"`,
		`<datalist id="maint-capabilities-list">`,
	} {
		if !strings.Contains(htmlAdmin, want) {
			t.Fatalf("GET /specs (admin) missing %q", want)
		}
	}

	// 2. Не-администратор видит текущих мейнтейнеров, но не видит форм изменения/удаления.
	codeMember, _, htmlMember := editorialGetHTML(t, ts, "/specs", memberCookies)
	if codeMember != http.StatusOK {
		t.Fatalf("GET /specs (member) status=%d", codeMember)
	}
	if !strings.Contains(htmlMember, `Мейнтейнер: <strong>Developer 1</strong>`) || !strings.Contains(htmlMember, `class="tg-maint-table"`) {
		t.Fatalf("GET /specs (member) missing read-only maintainer display")
	}
	for _, forbidden := range []string{`action="/specs/maintainers"`, `action="/specs/maintainers/delete"`} {
		if strings.Contains(htmlMember, forbidden) {
			t.Fatalf("GET /specs (member) leaked mutation form %q", forbidden)
		}
	}
}

func TestEditorialSpecAndTaskL0L1Blocks(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	_ = mem.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Team Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: mem, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	mat, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "openspec/specs/l0-demo/spec.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/l0-demo/spec.md",
		Title:       "Capability: l0-demo",
		BodyText:    "# Capability: l0-demo\n\n### Requirement: R1\nSystem SHALL render L0 and L1.",
		AbstractL0:  "L0 summary for l0-demo spec",
		OverviewL1:  "# l0-demo\n\n- Requirement: R1",
	})
	if err != nil {
		t.Fatal(err)
	}
	sp, _, err := mem.UpsertSpec(ctx, "l0-demo", "Capability: l0-demo", mat.ID, mat.BlobSHA256)
	if err != nil {
		t.Fatal(err)
	}
	pr, err := mem.CreateProposal(ctx, sp.ID, "admin-1", contracts.ProposalDecision, "ADR: L0 Caching", "Cache L0 in PostgreSQL.")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = mem.ApproveProposal(ctx, pr.ID, pr.BlobSHA256, "admin-1", "")

	task, err := mem.CreateTask(ctx, store.CreateTaskInput{
		Title:      "Task with L0 Context",
		CreatedBy:  "admin-1",
		SpecID:     sp.ID,
		PinnedURIs: []string{mat.VikingURI},
	})
	if err != nil {
		t.Fatal(err)
	}

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")

	// 1. /s/l0-demo показывает сворачиваемый блок L0/L1 и секцию связанных решений.
	codeSpec, _, htmlSpec := editorialGetHTML(t, ts, "/s/l0-demo", adminCookies)
	if codeSpec != http.StatusOK {
		t.Fatalf("GET /s/l0-demo status=%d", codeSpec)
	}
	for _, want := range []string{
		`Краткая выжимка`,
		`L0 summary for l0-demo spec`,
		`Связанные решения и источники`,
		`ADR: L0 Caching`,
	} {
		if !strings.Contains(htmlSpec, want) {
			t.Fatalf("GET /s/l0-demo missing %q", want)
		}
	}

	// 2. /t/{task_id} показывает сворачиваемый блок Контекст задачи (L0/L1).
	codeTask, _, htmlTask := editorialGetHTML(t, ts, "/t/"+task.ID, adminCookies)
	if codeTask != http.StatusOK {
		t.Fatalf("GET /t/%s status=%d", task.ID, codeTask)
	}
	for _, want := range []string{
		`Связанный контекст (`,
		`Capability: l0-demo`,
	} {
		if !strings.Contains(htmlTask, want) {
			t.Fatalf("GET /t/%s missing %q", task.ID, want)
		}
	}
}

func TestEditorialTasksFiltersSearchAndLocalization(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	scanner, err := security.NewScanner()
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
	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK {
		t.Fatalf("GET %s status=%d", uiAssets.styles.path, cssCode)
	}
	for _, wantCSS := range []string{`button.tg-btn, a.tg-btn`, `.tg-btn.tg-btn-sm`} {
		if !strings.Contains(cssBody, wantCSS) {
			t.Fatalf("GET %s missing %q", uiAssets.styles.path, wantCSS)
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

	scanner, err := security.NewScanner()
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

	scanner, err := security.NewScanner()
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
		"Ответственные за разделы",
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
	if !strings.Contains(htmlDraft, "Draft Revoked Spec") || !strings.Contains(htmlDraft, "Ответственные за разделы") {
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
	if !strings.Contains(htmlRevSearch, "Ничего не найдено") || !strings.Contains(htmlRevSearch, "Ответственные за разделы") {
		t.Fatalf("GET /specs?q=REVOKED_SECRET_NEEDLE_999 missing empty state or MAINTAINERS")
	}
}

func TestEditorialInboxL3IndicatorsAndCmdKLayoutSupport(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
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

	// Проверяем CSS и JS в версионированных ассетах.
	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK || !strings.Contains(cssBody, `.tg-status-inline.danger { color: var(--danger); }`) {
		t.Fatalf("GET %s missing danger status inline style (code=%d)", uiAssets.styles.path, cssCode)
	}
	jsCode, _, jsBody := editorialGetHTML(t, ts, uiAssets.uiEnhance.path, nil)
	if jsCode != http.StatusOK {
		t.Fatalf("GET %s status=%d", uiAssets.uiEnhance.path, jsCode)
	}
	for _, wantJS := range []string{
		`ev.code === "KeyK"`,
		`.tg-mail-item a[href^='/p/']`,
	} {
		if !strings.Contains(jsBody, wantJS) {
			t.Fatalf("GET %s missing %q", uiAssets.uiEnhance.path, wantJS)
		}
	}

	extractCard := func(pageID string) string {
		marker := `href="/p/` + pageID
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

	scanner, err := security.NewScanner()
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

	// 1. Unauthenticated GET /tasks, GET /s/no-inline-spec, and GET /agents: theme boot, label, isolation, no inline styles.
	for _, path := range []string{"/tasks", "/s/no-inline-spec", "/agents"} {
		code, hdr, loginHTML := editorialGetHTML(t, ts, path, nil)
		if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
			t.Fatalf("unauth %s bad headers code=%d csp=%q cc=%q", path, code, hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
		}
		for _, want := range []string{`sdd_theme`, `<label class="tg-field-label" for="token-input">`, `id="login-form"`} {
			if !strings.Contains(loginHTML, want) {
				t.Fatalf("unauth %s missing %q", path, want)
			}
		}
		for _, forbidden := range []string{"localStorage.setItem", "sessionStorage", "data-stream-epoch", "data-count=", "data-agents-state=", "Lease Strip Task", "No Inline Spec", `style="`} {
			if strings.Contains(loginHTML, forbidden) {
				t.Fatalf("unauth %s must not contain %q", path, forbidden)
			}
		}
	}

	// 2. Authenticated /inbox and /tasks omit .tg-agents-strip, show #tg-nav-agents, and emit zero inline styles.
	devCookies := editorialLoginCookie(t, ts, "dev1-tok")
	for _, path := range []string{"/inbox", "/tasks"} {
		code, _, html := editorialGetHTML(t, ts, path, devCookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, code)
		}
		if strings.Contains(html, `tg-agents-strip`) {
			t.Fatalf("GET %s must not contain .tg-agents-strip", path)
		}
		if !strings.Contains(html, `id="tg-nav-agents"`) {
			t.Fatalf("GET %s missing #tg-nav-agents", path)
		}
		if strings.Contains(html, `style="`) {
			t.Fatalf("GET %s must not contain inline style= attributes", path)
		}
	}

	// 2b. Authenticated /agents renders agent card with /p/{id}, CSRF release form (return_to=/agents), and zero inline styles.
	codeAg, _, agentsHTML := editorialGetHTML(t, ts, "/agents", devCookies)
	if codeAg != http.StatusOK {
		t.Fatalf("GET /agents status=%d", codeAg)
	}
	for _, want := range []string{
		`class="tg-agent-card`,
		`href="/p/` + waitPage.ID,
		`action="/leases/release"`,
		`<input type="hidden" name="return_to" value="/agents">`,
	} {
		if !strings.Contains(agentsHTML, want) {
			t.Fatalf("GET /agents missing %q", want)
		}
	}
	if strings.Contains(agentsHTML, `style="`) {
		t.Fatalf("GET /agents must not contain inline style= attributes")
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

func TestEditorialInlineAnnotationsSSRAndSecurity(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "viewer-1", Name: "Viewer", Role: contracts.RoleViewer, TokenHash: store.HashToken("viewer-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{
		Repo:                 repo,
		Scanner:              scanner,
		WorkflowReviewerKeys: map[string]string{"admin-1": pubB64},
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Inline Annotations Task", TicketKey: "SDD-310", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}

	mdBody := "## Архитектура решения\n\n" +
		"```go title=internal/api/action_pages.go\npackage api\n```\n\n" +
		"```go title=../../etc/passwd\nsecret\n```\n\n" +
		"```go file=/etc/passwd\nsecret2\n```\n"

	pageOpen, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Annotatable Action Page",
		BodyMarkdown: mdBody,
		Mode:         store.ActionPageModeSingle,
		AllowComment: true,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Утвердить"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pageDirect, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		Audience:         store.AudienceTeam,
		RecipientActorID: "admin-1",
		Title:            "Direct Action Page",
		BodyMarkdown:     "## Прямой запрос\n\nТекст.",
		Mode:             store.ActionPageModeConfirm,
		AllowComment:     true,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pageNoComment, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "No Comment Page",
		BodyMarkdown: "## Без комментариев\n\nТекст.",
		Mode:         store.ActionPageModeSingle,
		AllowComment: false,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pageClosed, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Closed Action Page",
		BodyMarkdown: "## Закрытый запрос\n\nТекст.",
		Mode:         store.ActionPageModeSingle,
		AllowComment: true,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "Ок"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.CloseActionPage(ctx, pageClosed.ID, "admin-1", "устарело"); err != nil {
		t.Fatal(err)
	}

	adminCookie, adminCSRF := loginCookieSession(t, ts.URL, "admin-tok")
	devCookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")
	viewerCookie, _ := loginCookieSession(t, ts.URL, "viewer-tok")

	// 1. Open /p/{id} with CanRespond=true and AllowComment=true -> annotatable + safe data-file-path + [data-ann-count], no static JS buttons.
	code, _, htmlOpen := editorialGetHTML(t, ts, "/p/"+pageOpen.ID, []*http.Cookie{adminCookie})
	if code != http.StatusOK {
		t.Fatalf("GET /p/%s status=%d", pageOpen.ID, code)
	}
	for _, want := range []string{
		`data-annotatable="true"`,
		`data-ann-count`,
		`id="sec-архитектура-решения"`,
		`data-file-path="internal/api/action_pages.go"`,
		`<span class="tg-codefile">internal/api/action_pages.go</span>`,
	} {
		if !strings.Contains(htmlOpen, want) {
			t.Fatalf("open /p/%s missing %q", pageOpen.ID, want)
		}
	}
	for _, forbidden := range []string{
		`data-ann-trigger`,
		`../../etc/passwd`,
		`data-file-path="/etc/passwd"`,
	} {
		if strings.Contains(htmlOpen, forbidden) {
			t.Fatalf("open /p/%s must not contain %q", pageOpen.ID, forbidden)
		}
	}

	// 2. Viewer on open /p/{id} -> no data-annotatable.
	_, _, htmlViewer := editorialGetHTML(t, ts, "/p/"+pageOpen.ID, []*http.Cookie{viewerCookie})
	if strings.Contains(htmlViewer, `data-annotatable="true"`) {
		t.Fatalf("viewer must not receive data-annotatable on /p/%s", pageOpen.ID)
	}

	// 3. Direct /p/{id}: recipient gets data-annotatable (confirm mode with [data-ann-count]), non-recipient does not.
	_, _, htmlDirectAdmin := editorialGetHTML(t, ts, "/p/"+pageDirect.ID, []*http.Cookie{adminCookie})
	if !strings.Contains(htmlDirectAdmin, `data-annotatable="true"`) || !strings.Contains(htmlDirectAdmin, `data-ann-count`) {
		t.Fatalf("direct recipient missing data-annotatable or data-ann-count on confirm /p/%s", pageDirect.ID)
	}
	_, _, htmlDirectDev := editorialGetHTML(t, ts, "/p/"+pageDirect.ID, []*http.Cookie{devCookie})
	if strings.Contains(htmlDirectDev, `data-annotatable="true"`) {
		t.Fatalf("non-recipient must not receive data-annotatable on direct /p/%s", pageDirect.ID)
	}

	// 4. AllowComment=false and closed /p/{id} -> no data-annotatable.
	_, _, htmlNoComment := editorialGetHTML(t, ts, "/p/"+pageNoComment.ID, []*http.Cookie{adminCookie})
	if strings.Contains(htmlNoComment, `data-annotatable="true"`) {
		t.Fatalf("AllowComment=false page must not receive data-annotatable")
	}
	_, _, htmlClosed := editorialGetHTML(t, ts, "/p/"+pageClosed.ID, []*http.Cookie{adminCookie})
	if strings.Contains(htmlClosed, `data-annotatable="true"`) {
		t.Fatalf("closed page must not receive data-annotatable")
	}

	// 5. Fail-closed secret check on POST /p/{id}/respond: 422 and no secret reflection in HTML.
	noRedirectClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	leakedSecret := "ghp_1234567890abcdefghijklmnopqrstuvwx1234"
	secForm := url.Values{
		"_csrf":                      {adminCSRF},
		"page_sha256":                {pageOpen.ContentSHA256},
		"option_id":                  {"ok"},
		"annotation_file_path":       {"internal/api/action_pages.go"},
		"annotation_requirement_ref": {"R1"},
		"annotation_comment":         {"secret " + leakedSecret},
	}
	reqSec, _ := http.NewRequest(http.MethodPost, ts.URL+"/p/"+pageOpen.ID+"/respond", strings.NewReader(secForm.Encode()))
	reqSec.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqSec.AddCookie(adminCookie)
	respSec, err := noRedirectClient.Do(reqSec)
	if err != nil {
		t.Fatal(err)
	}
	secBody, _ := io.ReadAll(respSec.Body)
	respSec.Body.Close()
	if respSec.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on secret annotation, got %d", respSec.StatusCode)
	}
	if strings.Contains(string(secBody), leakedSecret) {
		t.Fatalf("422 response reflected secret in HTML")
	}

	// 6. No-JS submission of /p/{id}/respond succeeds with 303, then answered page has no data-annotatable.
	okForm := url.Values{
		"_csrf":                      {adminCSRF},
		"page_sha256":                {pageOpen.ContentSHA256},
		"option_id":                  {"ok"},
		"annotation_file_path":       {"internal/api/action_pages.go"},
		"annotation_requirement_ref": {"R1"},
		"annotation_comment":         {"Проверено без JS"},
	}
	reqOK, _ := http.NewRequest(http.MethodPost, ts.URL+"/p/"+pageOpen.ID+"/respond", strings.NewReader(okForm.Encode()))
	reqOK.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqOK.AddCookie(adminCookie)
	respOK, err := noRedirectClient.Do(reqOK)
	if err != nil {
		t.Fatal(err)
	}
	respOK.Body.Close()
	if respOK.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /p/%s/respond status=%d want 303", pageOpen.ID, respOK.StatusCode)
	}
	_, _, htmlAnswered := editorialGetHTML(t, ts, "/p/"+pageOpen.ID, []*http.Cookie{adminCookie})
	if strings.Contains(htmlAnswered, `data-annotatable="true"`) {
		t.Fatalf("answered page must not receive data-annotatable")
	}
	if !strings.Contains(htmlAnswered, "Проверено без JS") {
		t.Fatalf("answered receipt missing saved annotation")
	}

	// 7. /review/{id} and /r/{id}: CanSign=true vs CanSign=false, data-ann-req, section IDs, [data-ann-count], canonical SHA-256 v2.
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "draft-inline-ann",
		Expected: 0,
		Action:   "draft",
		Spec:     &store.WorkflowVersion{Requirements: map[string]string{"R1": "Первое требование", "R2": "Второе требование"}},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ := repo.ReadWorkflow(ctx, task.ID)
	if _, err := repo.WriteWorkflow(ctx, task.ID, "dev-1", store.WorkflowCommand{
		Key:      "req-inline-ann",
		Expected: wf.Revision,
		Action:   "request",
		Decision: &store.WorkflowDecision{Key: "req-inline-ann", Reviewer: "admin-1", Action: "approve", Version: wf.Draft},
	}, false); err != nil {
		t.Fatal(err)
	}
	wf, _ = repo.ReadWorkflow(ctx, task.ID)
	body, err := decisionBody(task.ID, wf)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := store.HashBytes([]byte(body))

	for _, reviewPath := range []string{"/review/" + task.ID + "?snapshot=" + snapshot, "/r/" + task.ID + "?snapshot=" + snapshot} {
		codeR, _, htmlAdmin := editorialGetHTML(t, ts, reviewPath, []*http.Cookie{adminCookie})
		if codeR != http.StatusOK {
			t.Fatalf("GET %s status=%d", reviewPath, codeR)
		}
		for _, want := range []string{
			`data-annotatable="true"`,
			`data-ann-req="R1"`,
			`data-ann-req="R2"`,
			`id="sec-review-subject"`,
			`id="sec-review-questions"`,
			`id="sec-review-sources"`,
			`data-ann-count`,
		} {
			if !strings.Contains(htmlAdmin, want) {
				t.Fatalf("GET %s (CanSign=true) missing %q", reviewPath, want)
			}
		}
		if strings.Contains(htmlAdmin, `data-ann-trigger`) {
			t.Fatalf("GET %s must not render static data-ann-trigger buttons", reviewPath)
		}

		_, _, htmlDev := editorialGetHTML(t, ts, reviewPath, []*http.Cookie{devCookie})
		if strings.Contains(htmlDev, `data-annotatable="true"`) {
			t.Fatalf("GET %s (CanSign=false) must not contain data-annotatable", reviewPath)
		}
	}

	// Sign with canonical sdd-harness/chat-confirmation/v2 SHA-256 of annotations[].
	anns := []store.ReviewAnnotation{
		{FilePath: "internal/api/action_pages.go", LineRange: "10-20", RequirementRef: "R1", Comment: "Уточнить проверку прав"},
		{RequirementRef: "R2", Comment: "Проверить бейдж счетчика"},
	}
	annJSON, err := json.Marshal(anns)
	if err != nil {
		t.Fatal(err)
	}
	annSum := sha256.Sum256(annJSON)
	annSHA := hex.EncodeToString(annSum[:])
	signText := strings.Join([]string{"sdd-harness/chat-confirmation/v2", task.ID, snapshot, annSHA}, "\n")
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(signText)))

	confirmPayload, err := json.Marshal(map[string]any{
		"snapshot":    snapshot,
		"signature":   sig,
		"annotations": anns,
	})
	if err != nil {
		t.Fatal(err)
	}
	reqConf, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tasks/"+task.ID+"/workflow/decision/confirm", strings.NewReader(string(confirmPayload)))
	reqConf.Header.Set("Content-Type", "application/json")
	reqConf.Header.Set("X-CSRF-Token", adminCSRF)
	reqConf.AddCookie(adminCookie)
	respConf, err := http.DefaultClient.Do(reqConf)
	if err != nil {
		t.Fatal(err)
	}
	rawConf, _ := io.ReadAll(respConf.Body)
	respConf.Body.Close()
	if respConf.StatusCode != http.StatusOK {
		t.Fatalf("confirm v2 failed status=%d body=%s", respConf.StatusCode, string(rawConf))
	}

	_, _, htmlSigned := editorialGetHTML(t, ts, "/review/"+task.ID+"?snapshot="+snapshot, []*http.Cookie{adminCookie})
	if strings.Contains(htmlSigned, `data-annotatable="true"`) {
		t.Fatalf("signed /review page must not contain data-annotatable")
	}

	// 8. Verify ui_enhance.js and styles.css Click-to-Annotate assets and no innerHTML.
	jsCode, _, jsBody := editorialGetHTML(t, ts, uiAssets.uiEnhance.path, nil)
	if jsCode != http.StatusOK {
		t.Fatalf("GET %s status=%d", uiAssets.uiEnhance.path, jsCode)
	}
	for _, wantJS := range []string{
		"function initInlineAnnotations()",
		"initInlineAnnotations();",
		`[data-annotatable="true"]`,
		"data-ann-trigger",
		"data-ann-count",
		"data-ann-target-count",
		"data-ann-jump",
		"data-ann-source-id",
		"isSafeAnnotationFilePath",
		"ANN_REQ_MAX_RUNES = 64",
		"ANN_PATH_MAX_RUNES = 240",
		"htmx:afterSwap",
		"htmx:historyRestore",
	} {
		if !strings.Contains(jsBody, wantJS) {
			t.Fatalf("ui_enhance.js missing inline annotation logic %q", wantJS)
		}
	}
	if strings.Contains(jsBody, "innerHTML") {
		t.Fatalf("ui_enhance.js must not use innerHTML")
	}

	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK {
		t.Fatalf("GET %s status=%d", uiAssets.styles.path, cssCode)
	}
	for _, wantCSS := range []string{
		".tg-inline-ann-btn",
		".tg-codehead-actions",
		".tg-codefile",
		".tg-ann-count",
		".tg-ann-count[hidden]",
		".tg-ann-target-badge[hidden]",
		"display: none;",
		".tg-ann-target-badge",
		".tg-ann-jump",
		".is-ann-highlight",
	} {
		if !strings.Contains(cssBody, wantCSS) {
			t.Fatalf("styles.css missing inline annotation rule %q", wantCSS)
		}
	}
}

func TestTopNavSingleRowDesktopAndResponsiveLayout(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	longName := `Very Long Team Administrator <"Name">`
	escapedLongName := `Very Long Team Administrator &lt;&#34;Name&#34;&gt;`
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "admin-long",
		Name:      longName,
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("admin-long-tok"),
		Active:    true,
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Single Row Topnav Task",
		TicketKey:       "SDD-101",
		CreatedBy:       "admin-long",
		AssigneeActorID: "admin-long",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "admin-long",
		RecipientActorID: "admin-long",
		Audience:         store.AudienceTeam,
		Title:            "Topnav Counter Question",
		BodyMarkdown:     "Check single row",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "OK"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateProposal(ctx, "", "admin-long", contracts.ProposalDecision, "Topnav Proposal", "Keep single row."); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/topnav",
		TaskID:          task.ID,
		RepoName:        "sdd-harness",
		Branch:          "feat/topnav",
		ActorID:         "admin-long",
		AgentKind:       "agy",
		SessionID:       "sess-topnav-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWorking,
		ActivitySummary: "edit_file styles.css",
	}, 30*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}

	cookies := editorialLoginCookie(t, ts, "admin-long-tok")

	// Scenario 1: Desktop single-row HTML markup with 7 links, live badges, compact triggers, and escaped long profile name without inline style.
	for _, path := range []string{"/inbox", "/tasks"} {
		code, _, html := editorialGetHTML(t, ts, path, cookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, code)
		}
		start := strings.Index(html, `<header class="tg-topbar-wrap">`)
		end := strings.Index(html, `</header>`)
		if start < 0 || end <= start {
			t.Fatalf("GET %s missing <header class=\"tg-topbar-wrap\">", path)
		}
		headerHTML := html[start : end+len("</header>")]
		if strings.Contains(strings.ToLower(headerHTML), "style=") {
			t.Fatalf("GET %s topnav header must not emit inline style attribute: %s", path, headerHTML)
		}
		if strings.Contains(headerHTML, longName) {
			t.Fatalf("GET %s topnav header must HTML-escape actor name", path)
		}
		for _, want := range []string{
			`class="tg-topnav"`,
			`id="tg-nav-inbox" href="/inbox"`,
			`data-count="1">Входящие</a>`,
			`href="/tasks"`,
			`>Задачи</a>`,
			`id="tg-nav-agents" href="/agents"`,
			`data-count="1" data-agents-state="working">Агенты</a>`,
			`id="tg-nav-proposals" href="/proposals"`,
			`data-count="1">Предложения</a>`,
			`href="/specs"`,
			`>Спецификации</a>`,
			`href="/events"`,
			`>События</a>`,
			`href="/team"`,
			`>Команда</a>`,
			`class="tg-nav-action tg-cmdk-trigger" data-open-cmdk aria-label="Быстрый переход"><span class="tg-cmdk-label">Переход</span><span class="tg-kbd">Ctrl+K</span></button>`,
			`class="tg-nav-action tg-prefs-btn" popovertarget="tg-prefs-popover" aria-label="Меню темы и профиля: ` + escapedLongName + `" title="` + escapedLongName + `"><span class="tg-prefs-label">` + escapedLongName + `</span></button>`,
		} {
			if !strings.Contains(headerHTML, want) {
				t.Fatalf("GET %s topnav missing %q in %s", path, want, headerHTML)
			}
		}
	}

	// Scenario 1 & 2: CSS rules verified inside their exact target blocks.
	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK {
		t.Fatalf("GET %s status=%d", uiAssets.styles.path, cssCode)
	}
	extractCSSBlock := func(selector string) string {
		t.Helper()
		idx := strings.Index(cssBody, "\n"+selector)
		if idx >= 0 {
			idx++
		} else if strings.HasPrefix(cssBody, selector) {
			idx = 0
		}
		if idx < 0 {
			t.Fatalf("styles.css missing block %q", selector)
		}
		openIdx := strings.Index(cssBody[idx:], "{")
		if openIdx < 0 {
			t.Fatalf("styles.css block %q missing opening brace", selector)
		}
		depth := 0
		for i := idx + openIdx; i < len(cssBody); i++ {
			switch cssBody[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					return cssBody[idx : i+1]
				}
			}
		}
		t.Fatalf("styles.css block %q has unbalanced braces", selector)
		return ""
	}

	topnavBlock := extractCSSBlock(".tg-topnav {")
	for _, want := range []string{"max-width: 1240px;", "flex-wrap: nowrap;"} {
		if !strings.Contains(topnavBlock, want) {
			t.Fatalf(".tg-topnav block missing %q:\n%s", want, topnavBlock)
		}
	}
	topnavLinksBlock := extractCSSBlock(".tg-topnav-links {")
	for _, want := range []string{"flex-wrap: nowrap;", "overflow-x: auto;", "padding-block: 4px;", "margin-block: -4px;"} {
		if !strings.Contains(topnavLinksBlock, want) {
			t.Fatalf(".tg-topnav-links block missing %q:\n%s", want, topnavLinksBlock)
		}
	}
	topnavAnchorBlock := extractCSSBlock(".tg-topnav a {")
	for _, want := range []string{"white-space: nowrap;", "flex-shrink: 0;"} {
		if !strings.Contains(topnavAnchorBlock, want) {
			t.Fatalf(".tg-topnav a block missing %q:\n%s", want, topnavAnchorBlock)
		}
	}
	topnavRightBlock := extractCSSBlock(".tg-topnav-right {")
	if !strings.Contains(topnavRightBlock, "flex-shrink: 0;") {
		t.Fatalf(".tg-topnav-right block missing flex-shrink: 0:\n%s", topnavRightBlock)
	}
	prefsLabelBlock := extractCSSBlock(".tg-prefs-label {")
	for _, want := range []string{"max-width: 132px;", "overflow: hidden;", "text-overflow: ellipsis;", "white-space: nowrap;"} {
		if !strings.Contains(prefsLabelBlock, want) {
			t.Fatalf(".tg-prefs-label block missing %q:\n%s", want, prefsLabelBlock)
		}
	}

	mediumBlock := extractCSSBlock("@media (min-width: 960px) and (max-width: 1160px) {")
	for _, want := range []string{
		".tg-topnav a { padding: 5px 5px; font-size: 12.5px; }",
		".tg-cmdk-trigger .tg-cmdk-label { display: none; }",
		".tg-prefs-label { max-width: 88px; }",
	} {
		if !strings.Contains(mediumBlock, want) {
			t.Fatalf("medium desktop media block missing %q:\n%s", want, mediumBlock)
		}
	}

	narrowBlock := extractCSSBlock("@media (max-width: 959px) {")
	for _, want := range []string{
		".tg-topnav { flex-wrap: wrap; gap: 8px 12px; }",
		".tg-topnav-left { display: contents; }",
		"flex: 1 0 100%;",
		"flex-wrap: nowrap;",
		"overflow-x: auto;",
	} {
		if !strings.Contains(narrowBlock, want) {
			t.Fatalf("narrow (<960px) media block missing %q:\n%s", want, narrowBlock)
		}
	}

	mobileBlock := extractCSSBlock("@media (max-width: 640px) {")
	for _, want := range []string{
		".tg-topnav-right .tg-kbd { display: none; }",
		".tg-prefs-label { max-width: 110px; }",
	} {
		if !strings.Contains(mobileBlock, want) {
			t.Fatalf("mobile (<=640px) media block missing %q:\n%s", want, mobileBlock)
		}
	}

	for _, forbidden := range []string{"http://", "https://", "data:image/", "@import"} {
		if strings.Contains(strings.ToLower(cssBody), forbidden) {
			t.Fatalf("styles.css must not contain %q", forbidden)
		}
	}
}

func TestHxBoostAssetHashReloadContract(t *testing.T) {
	js := string(uiAssets.uiEnhance.body)
	for _, want := range []string{
		`htmx:beforeSwap`,
		`detail.boosted`,
		`\/assets\/styles\.[a-f0-9]+\.css`,
		`\/assets\/ui_enhance\.[a-f0-9]+\.js`,
		`detail.shouldSwap = false`,
		`window.location.assign`,
	} {
		if !strings.Contains(js, want) {
			t.Fatalf("ui_enhance.js missing hx-boost asset reload guard %q", want)
		}
	}
}

func TestDocTabsSingleRowAndTopNavOverflowGuard(t *testing.T) {
	css := string(uiAssets.styles.body)
	for _, want := range []string{
		"width: 100%;",
		"overflow: hidden;",
		".tg-doc-tabs {\n  display: flex;\n  align-items: center;\n  gap: 6px;\n  flex-wrap: nowrap;\n  overflow-x: auto;",
		"white-space: nowrap;\n  flex-shrink: 0;",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("styles.css missing expected layout guard %q", want)
		}
	}
}

func TestWebDesignVerticalRhythmAndGridCalibration(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Lead",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("admin-tok"),
		Active:    true,
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Vertical Rhythm Task",
		TicketKey:       "SDD-120",
		Description:     "## Scope\nRhythm check.",
		CreatedBy:       "admin-1",
		AssigneeActorID: "admin-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	page, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "admin-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceTeam,
		Title:            "Rhythm Action Page",
		BodyMarkdown:     "## Details\nBody text.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	createEditorialSpec(t, ctx, repo, "rhythm-spec", "Rhythm Spec", "## Intro\nSpec body.")
	if _, err := repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventSpecUpdated,
		EntityID: "spec-rhythm",
		SpecID:   "rhythm-spec",
		Revision: 1,
		Summary:  "Обновлена спецификация rhythm-spec",
	}); err != nil {
		t.Fatal(err)
	}

	// Scenario 1: CSS tokens, 1240px grid alignment, 36px/28px toolbar heights, calm hover, single .tg-agent-actions, reading calibration.
	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK {
		t.Fatalf("GET %s status=%d", uiAssets.styles.path, cssCode)
	}
	extractCSSBlock := func(selector string) string {
		t.Helper()
		idx := strings.Index(cssBody, "\n"+selector)
		if idx >= 0 {
			idx++
		} else if strings.HasPrefix(cssBody, selector) {
			idx = 0
		}
		if idx < 0 {
			t.Fatalf("styles.css missing block %q", selector)
		}
		openIdx := strings.Index(cssBody[idx:], "{")
		if openIdx < 0 {
			t.Fatalf("styles.css block %q missing opening brace", selector)
		}
		depth := 0
		for i := idx + openIdx; i < len(cssBody); i++ {
			switch cssBody[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					return cssBody[idx : i+1]
				}
			}
		}
		t.Fatalf("styles.css block %q has unbalanced braces", selector)
		return ""
	}

	cssAssertions := []struct {
		selector string
		wants    []string
		forbids  []string
	}{
		{
			selector: ":root {",
			wants: []string{
				"--space-1: 4px;",
				"--space-2: 8px;",
				"--space-3: 12px;",
				"--space-4: 16px;",
				"--space-5: 20px;",
				"--space-6: 24px;",
				"--space-8: 32px;",
			},
		},
		{
			selector: "html {",
			wants:    []string{"scroll-padding-top: 72px;"},
		},
		{
			selector: ".tg-topnav {",
			wants:    []string{"max-width: 1240px;", "padding: 10px 20px;"},
		},
		{
			selector: "main.tg-shell {",
			wants:    []string{"max-width: 1240px;", "padding: var(--space-5) var(--space-5) 80px;"},
		},
		{
			selector: "main.tg-shell:has(.tg-action-dock) {",
			wants:    []string{"padding-bottom: 96px;"},
		},
		{
			selector: ".tg-split {",
			wants:    []string{"grid-template-columns: minmax(0, 1fr) minmax(268px, 300px);", "gap: var(--space-8);"},
		},
		{
			selector: ".tg-aside {",
			wants:    []string{"top: 68px;"},
		},
		{
			selector: ".tg-kv {",
			wants:    []string{"gap: var(--space-2);"},
		},
		{
			selector: ".tg-page-head {",
			wants:    []string{"margin-bottom: var(--space-4);"},
		},
		{
			selector: ".tg-page-head h1.tg-title {",
			wants:    []string{"font-size: clamp(22px, 2.2vw, 26px);", "line-height: 1.25;", "margin-bottom: var(--space-1);"},
		},
		{
			selector: ".tg-subtitle {",
			wants:    []string{"max-width: 72ch;"},
		},
		{
			selector: ".tg-body {",
			wants:    []string{"margin-bottom: var(--space-6);"},
			forbids:  []string{"max-width: 72ch;"},
		},
		{
			selector: ".tg-body > p,\n.tg-body > ul,\n.tg-body > ol,\n.tg-body > blockquote,\n.tg-body .tg-doc-panel > p,\n.tg-body .tg-doc-panel > ul,\n.tg-body .tg-doc-panel > ol,\n.tg-body .tg-doc-panel > blockquote {",
			wants:    []string{"max-width: 72ch;"},
		},
		{
			selector: ".tg-body h2 {",
			wants:    []string{"margin: var(--space-8) 0 var(--space-3);", "padding-bottom: var(--space-2);"},
		},
		{
			selector: ".tg-body h3 {",
			wants:    []string{"margin: var(--space-6) 0 var(--space-2);", "padding-top: var(--space-4);"},
		},
		{
			selector: ".tg-body p {",
			wants:    []string{"margin: 0 0 var(--space-4);"},
		},
		{
			selector: ".tg-codeblock {",
			wants:    []string{"margin: var(--space-4) 0;"},
		},
		{
			selector: ".tg-agents-cards {",
			wants:    []string{"gap: var(--space-3);"},
		},
		{
			selector: ".tg-inbox-zone + .tg-inbox-zone {",
			wants:    []string{"margin-top: var(--space-6);"},
		},
		{
			selector: ".tg-filters-stack {",
			wants:    []string{"gap: var(--space-2);", "margin-bottom: var(--space-4);"},
		},
		{
			selector: ".tg-chip {",
			wants:    []string{"min-height: 28px;", "display: inline-flex;", "align-items: center;"},
		},
		{
			selector: ".tg-tab {",
			wants:    []string{"min-height: 28px;", "display: inline-flex;", "align-items: center;"},
		},
		{
			selector: ".tg-tab-count {",
			forbids:  []string{"margin-left:"},
		},
		{
			selector: ".tg-mail-list {",
			wants:    []string{"gap: var(--space-3);"},
		},
		{
			selector: ".tg-mail-item:hover {",
			wants:    []string{"border-color: var(--border-strong);", "box-shadow: var(--shadow-sm);"},
			forbids:  []string{"var(--shadow-md)"},
		},
		{
			selector: ".tg-tabs {",
			wants:    []string{"min-height: 36px;", "align-items: center;"},
		},
		{
			selector: ".tg-search-bar input.tg-input {",
			wants:    []string{"height: 36px;"},
		},
		{
			selector: ".tg-btn.tg-btn-search {",
			wants:    []string{"height: 36px;", "align-items: center;"},
		},
	}

	for _, tc := range cssAssertions {
		block := extractCSSBlock(tc.selector)
		for _, want := range tc.wants {
			if !strings.Contains(block, want) {
				t.Fatalf("CSS block %q missing %q:\n%s", tc.selector, want, block)
			}
		}
		for _, forbid := range tc.forbids {
			if strings.Contains(block, forbid) {
				t.Fatalf("CSS block %q must not contain %q:\n%s", tc.selector, forbid, block)
			}
		}
	}

	if got := strings.Count(cssBody, ".tg-agent-actions {"); got != 1 {
		t.Fatalf("expected exactly 1 .tg-agent-actions rule in styles.css, got %d", got)
	}
	for _, forbidden := range []string{"http://", "https://", "data:image/", "@import"} {
		if strings.Contains(strings.ToLower(cssBody), forbidden) {
			t.Fatalf("styles.css must not contain %q", forbidden)
		}
	}

	// Scenario 2: Compact list page headers without duplicate ActorName (ActorID), no inline style="...", and preserved #inbox-selection-kicker.
	cookies := editorialLoginCookie(t, ts, "admin-tok")
	for _, path := range []string{"/inbox", "/tasks", "/agents", "/proposals", "/specs", "/events", "/team"} {
		code, hdr, html := editorialGetHTML(t, ts, path, cookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, code)
		}
		if hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
			t.Fatalf("GET %s unexpected security headers csp=%q cc=%q", path, hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
		}
		if strings.Contains(strings.ToLower(html), `style="`) {
			t.Fatalf("GET %s must not emit inline style attribute", path)
		}
		pageHead := extractHTMLChunk(t, html, `<header class="tg-page-head">`, `</header>`)
		if strings.Contains(pageHead, `<div class="tg-kicker">`) {
			kicker := extractHTMLChunk(t, pageHead, `<div class="tg-kicker">`, `</div>`)
			if strings.Contains(kicker, "<code>admin-1</code>") || strings.Contains(kicker, "Lead (") {
				t.Fatalf("GET %s .tg-kicker must not duplicate ActorName (ActorID): %s", path, kicker)
			}
		}
		if path == "/inbox" {
			for _, want := range []string{
				`id="inbox-selection-kicker"`,
				`hx-select-oob="#inbox-scope-tabs,#inbox-gate-chips,#inbox-clear-search,#inbox-selection-kicker,#inbox-task-filter"`,
			} {
				if !strings.Contains(html, want) {
					t.Fatalf("GET /inbox missing %q", want)
				}
			}
		}
	}

	// Scenario 3: Reading pages keep .tg-split, .tg-aside, .tg-footer, .tg-action-dock, CSP, and no-store.
	for _, tc := range []struct {
		path       string
		wantStatus int
		wantFooter bool
		wantDock   bool
	}{
		{path: "/p/" + page.ID, wantStatus: http.StatusOK, wantFooter: true, wantDock: true},
		{path: "/t/" + task.ID, wantStatus: http.StatusOK, wantFooter: false, wantDock: false},
		{path: "/s/rhythm-spec", wantStatus: http.StatusOK, wantFooter: true, wantDock: false},
		{path: "/r/" + task.ID + "?snapshot=deadbeef", wantStatus: http.StatusBadRequest, wantFooter: true, wantDock: true},
		{path: "/review/" + task.ID + "?snapshot=deadbeef", wantStatus: http.StatusBadRequest, wantFooter: true, wantDock: true},
	} {
		code, hdr, html := editorialGetHTML(t, ts, tc.path, cookies)
		if code != tc.wantStatus {
			t.Fatalf("GET %s status=%d want=%d", tc.path, code, tc.wantStatus)
		}
		if hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
			t.Fatalf("GET %s bad security headers", tc.path)
		}
		for _, want := range []string{`class="tg-split"`, `class="tg-aside"`, `class="tg-topnav"`} {
			if !strings.Contains(html, want) {
				t.Fatalf("GET %s missing %q", tc.path, want)
			}
		}
		if tc.wantFooter && !strings.Contains(html, `class="tg-footer"`) {
			t.Fatalf("GET %s missing .tg-footer", tc.path)
		}
		if tc.wantDock && !strings.Contains(html, `class="tg-action-dock"`) {
			t.Fatalf("GET %s missing .tg-action-dock", tc.path)
		}
	}
}

func TestWebStyleEditorialPolishCSSContracts(t *testing.T) {
	repo := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK {
		t.Fatalf("GET %s status=%d", uiAssets.styles.path, cssCode)
	}

	extractCSSBlock := func(selector string) string {
		t.Helper()
		idx := strings.Index(cssBody, "\n"+selector)
		if idx >= 0 {
			idx++
		} else if strings.HasPrefix(cssBody, selector) {
			idx = 0
		}
		if idx < 0 {
			t.Fatalf("styles.css missing block %q", selector)
		}
		openIdx := strings.Index(cssBody[idx:], "{")
		if openIdx < 0 {
			t.Fatalf("styles.css block %q missing opening brace", selector)
		}
		depth := 0
		for i := idx + openIdx; i < len(cssBody); i++ {
			switch cssBody[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					return cssBody[idx : i+1]
				}
			}
		}
		t.Fatalf("styles.css block %q has unbalanced braces", selector)
		return ""
	}

	// Scenario 1: Semantic surface/focus/highlight tokens across light, system dark, and explicit dark themes + invariants.
	themeBlocks := []struct {
		selector string
		wants    []string
	}{
		{
			selector: ":root {",
			wants: []string{
				"--surface-elevated:",
				"--ring: 0 0 0 3px var(--accent-soft);",
				"--inset-highlight:",
				"--space-1: 4px;",
				"--space-8: 32px;",
			},
		},
		{
			selector: "@media (prefers-color-scheme: dark) {",
			wants: []string{
				`:root:not([data-theme="light"])`,
				"--bg: #161615;",
				"--card: #1e1e1c;",
				"--surface: #262623;",
				"--surface-elevated: #282825;",
				"--ring: 0 0 0 3px var(--accent-soft);",
				"--inset-highlight:",
			},
		},
		{
			selector: `:root[data-theme="dark"] {`,
			wants: []string{
				"--bg: #161615;",
				"--card: #1e1e1c;",
				"--surface: #262623;",
				"--surface-elevated: #282825;",
				"--ring: 0 0 0 3px var(--accent-soft);",
				"--inset-highlight:",
			},
		},
	}
	for _, tc := range themeBlocks {
		block := extractCSSBlock(tc.selector)
		for _, want := range tc.wants {
			if !strings.Contains(block, want) {
				t.Fatalf("theme block %q missing %q:\n%s", tc.selector, want, block)
			}
		}
	}

	if !strings.Contains(cssBody, "[hidden] { display: none !important; }") {
		t.Fatalf("styles.css missing global [hidden] { display: none !important; } rule")
	}
	lowerCSS := strings.ToLower(cssBody)
	for _, forbidden := range []string{"http://", "https://", "data:image/", "@import", "var(--warn)", "var(--text-muted)"} {
		if strings.Contains(lowerCSS, forbidden) {
			t.Fatalf("styles.css must not contain %q", forbidden)
		}
	}

	// Scenario 2 & 3: Refined buttons, inputs, tabs, cards, banners, Markdown, and reduced-motion.
	cssChecks := []struct {
		selector string
		wants    []string
		forbids  []string
	}{
		{
			selector: "button.tg-btn:focus-visible,",
			wants: []string{
				"button.tg-btn.secondary:focus-visible",
				"button.tg-btn.danger:focus-visible",
				".tg-tab.active:focus-visible",
				".tg-chip.active:focus-visible",
				"outline: 2px solid transparent;",
				"outline-offset: 2px;",
				"box-shadow: var(--ring);",
			},
			forbids: []string{"outline: none;"},
		},
		{
			selector: "button.tg-btn, a.tg-btn {",
			wants:    []string{"inset 0 1px 0", "box-shadow:"},
		},
		{
			selector: "button.tg-btn:active, a.tg-btn:active {",
			wants:    []string{"transform: translateY(0.5px);"},
		},
		{
			selector: "button.tg-btn.secondary, a.tg-btn.secondary {",
			wants:    []string{"var(--inset-highlight)"},
		},
		{
			selector: "textarea.tg-comment, input.tg-input, select.tg-select {",
			wants:    []string{"background: var(--card);", "border: 1px solid var(--border);"},
		},
		{
			selector: "textarea.tg-comment:focus, input.tg-input:focus, select.tg-select:focus,",
			wants:    []string{"outline: 2px solid transparent;", "outline-offset: 2px;", "border-color: var(--accent-border);", "box-shadow: var(--ring);"},
			forbids:  []string{"outline: none;"},
		},
		{
			selector: ".tg-tabs {",
			wants:    []string{"background: var(--surface);", "min-height: 36px;", "align-items: center;", "inset 0 1px 2px"},
		},
		{
			selector: ".tg-tab:hover:not(.active) {",
			wants:    []string{"background: var(--surface-hover);"},
		},
		{
			selector: ".tg-tab.active {",
			wants:    []string{"background: var(--surface-elevated);", "var(--shadow-sm)", "var(--inset-highlight)"},
		},
		{
			selector: ".tg-mail-item {",
			wants:    []string{"background: var(--card);", "var(--inset-highlight)"},
		},
		{
			selector: ".tg-mail-item:hover {",
			wants:    []string{"border-color: var(--border-strong);", "box-shadow: var(--shadow-sm);"},
			forbids:  []string{"var(--shadow-md)"},
		},
		{
			selector: ".tg-agent-card {",
			wants:    []string{"background: var(--card);", "var(--inset-highlight)"},
		},
		{
			selector: ".tg-doc-card {",
			wants:    []string{"background: var(--card);", "var(--inset-highlight)"},
		},
		{
			selector: ".tg-aside-card {",
			wants:    []string{"background: var(--card);", "var(--inset-highlight)"},
		},
		{
			selector: ".tg-banner {",
			wants:    []string{"border-left-width: 3px;", "border-left-color: var(--ok-dot);"},
		},
		{
			selector: ".tg-banner.ok {",
			wants:    []string{"border-left-color: var(--ok-dot);", "background: var(--ok-bg);"},
		},
		{
			selector: ".tg-banner.neutral {",
			wants:    []string{"border-left-color: var(--border-strong);", "background: var(--card);"},
		},
		{
			selector: ".tg-banner.warn {",
			wants:    []string{"border-left-color: var(--warn-dot);"},
		},
		{
			selector: ".tg-banner.error,",
			wants:    []string{".tg-banner.danger", "border-left-color: var(--danger);"},
		},
		{
			selector: ".tg-body blockquote {",
			wants:    []string{"border-left: 3px solid var(--accent-border);", "background: var(--surface);"},
		},
		{
			selector: ".tg-body tbody tr:hover td {",
			wants:    []string{"background: var(--surface);"},
		},
		{
			selector: ".tg-codeblock {",
			wants:    []string{"margin: var(--space-4) 0;", "box-shadow: var(--shadow-sm);"},
		},
		{
			selector: ".tg-copy-btn {",
			wants:    []string{"var(--inset-highlight)"},
		},
		{
			selector: ".tg-popover.tg-nav-more-menu {",
			wants:    []string{"background: var(--surface-elevated);", "var(--inset-highlight)"},
		},
		{
			selector: "pre code, .tg-body pre code {",
			wants:    []string{"background: transparent;", "padding: 0;", "border: 0;", "color: inherit;", "display: block;"},
		},
		{
			selector: ".tg-arch-card {",
			wants:    []string{"var(--shadow-sm), var(--inset-highlight)"},
		},
		{
			selector: ".tg-arch-card code {",
			wants:    []string{"background: var(--surface);", "color: var(--muted);", "border: 1px solid var(--border);"},
		},
		{
			selector: ".tg-arch-mermaid {",
			wants:    []string{"background: var(--code-bg);", "color: var(--text);", "line-height: 1.58;"},
		},
	}

	for _, tc := range cssChecks {
		block := extractCSSBlock(tc.selector)
		for _, want := range tc.wants {
			if !strings.Contains(block, want) {
				t.Fatalf("CSS block %q missing %q:\n%s", tc.selector, want, block)
			}
		}
		for _, forbid := range tc.forbids {
			if strings.Contains(block, forbid) {
				t.Fatalf("CSS block %q must not contain %q:\n%s", tc.selector, forbid, block)
			}
		}
	}

	// Verify cascade order: unified :focus-visible comes after component rules so box-shadow: var(--ring) is not overwritten.
	focusIdx := strings.Index(cssBody, "\nbutton.tg-btn:focus-visible,")
	for _, comp := range []string{"\nbutton.tg-btn.secondary, a.tg-btn.secondary {", "\nbutton.tg-btn.danger, a.tg-btn.danger {", "\n.tg-chip.active {", "\n.tg-tab.active {"} {
		compIdx := strings.Index(cssBody, comp)
		if compIdx < 0 || focusIdx <= compIdx {
			t.Fatalf("unified :focus-visible block (idx=%d) must appear after %q (idx=%d)", focusIdx, comp, compIdx)
		}
	}

	// Verify prefers-reduced-motion appears after dialog.tg-cmdk and disables transitions/transforms.
	cmdkIdx := strings.Index(cssBody, "\ndialog.tg-cmdk {")
	reducedIdx := strings.LastIndex(cssBody, "\n@media (prefers-reduced-motion: reduce) {")
	if cmdkIdx < 0 || reducedIdx <= cmdkIdx {
		t.Fatalf("final @media (prefers-reduced-motion: reduce) (idx=%d) must appear after dialog.tg-cmdk (idx=%d)", reducedIdx, cmdkIdx)
	}
	reducedTail := cssBody[reducedIdx:]
	for _, want := range []string{"dialog.tg-cmdk", "button.tg-btn:active,", "a.tg-btn:active", "transform: none;"} {
		if !strings.Contains(reducedTail, want) {
			t.Fatalf("final prefers-reduced-motion block missing %q", want)
		}
	}
	if got := strings.Count(cssBody, ".tg-agent-actions {"); got != 1 {
		t.Fatalf("expected exactly 1 .tg-agent-actions rule in styles.css, got %d", got)
	}
}
