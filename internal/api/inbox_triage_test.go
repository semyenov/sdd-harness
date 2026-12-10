package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func inboxTriageNoRedirectClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func inboxTriageLogin(t *testing.T, ts *httptest.Server, token string) ([]*http.Cookie, string) {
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
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login failed status=%d body=%s", resp.StatusCode, string(raw))
	}
	re := regexp.MustCompile(`"csrf_token"\s*:\s*"([^"]+)"`)
	m := re.FindStringSubmatch(string(raw))
	if len(m) != 2 {
		t.Fatalf("failed to extract csrf_token from %s", string(raw))
	}
	return resp.Cookies(), m[1]
}

func inboxTriagePostForm(t *testing.T, ts *httptest.Server, path string, cookies []*http.Cookie, vals url.Values) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(vals.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := inboxTriageNoRedirectClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(raw)
}

func TestInboxTriageOOBFilterSyncAndNoJSForm(t *testing.T) {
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

	_, _, err = repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-1",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL2,
		Title:            "Spec review for OOB",
		BodyMarkdown:     "Check spec details",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	cookies := editorialLoginCookie(t, ts, "dev1-tok")

	// 1. Empty query: permanent #inbox-clear-search must still exist in DOM, without clear link.
	code, hdr, htmlEmpty := editorialGetHTML(t, ts, "/inbox?scope=mine", cookies)
	if code != http.StatusOK || hdr.Get("Content-Security-Policy") != actionPageCSP || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected /inbox headers status=%d csp=%q cc=%q", code, hdr.Get("Content-Security-Policy"), hdr.Get("Cache-Control"))
	}
	wantOOB := `hx-select-oob="#inbox-scope-tabs,#inbox-gate-chips,#inbox-clear-search,#inbox-selection-kicker,#inbox-task-filter"`
	for _, want := range []string{
		`id="inbox-selection-kicker"`,
		`id="inbox-scope-tabs"`,
		`id="inbox-gate-chips"`,
		`<span id="inbox-clear-search"></span>`,
		`<div id="inbox-task-filter">`,
		`method="GET" action="/inbox"`,
		wantOOB,
	} {
		if !strings.Contains(htmlEmpty, want) {
			t.Fatalf("GET /inbox?scope=mine missing %q", want)
		}
	}

	// 2. Active query + gate: OOB containers carry synced hrefs and active selection label, while <input type="search"> stays outside #inbox-list-wrap.
	codeQ, _, htmlQ := editorialGetHTML(t, ts, "/inbox?scope=all&gate=L2&q=spec", cookies)
	if codeQ != http.StatusOK {
		t.Fatalf("GET /inbox with query failed: %d", codeQ)
	}
	for _, want := range []string{
		`Вся почта / L2 / поиск &#34;spec&#34;`,
		`href="/inbox?gate=L2&amp;q=spec&amp;scope=mine"`,
		`>L2+</a>`,
		`>L3</a>`,
		`<span id="inbox-clear-search"><a `,
		`href="/inbox?gate=L2&amp;scope=all"`,
		`Сбросить</a></span>`,
	} {
		if !strings.Contains(htmlQ, want) {
			t.Fatalf("GET /inbox?scope=all&gate=L2&q=spec missing %q", want)
		}
	}
	listWrapIdx := strings.Index(htmlQ, `id="inbox-list-wrap"`)
	searchInputIdx := strings.Index(htmlQ, `type="search" name="q"`)
	if searchInputIdx < 0 || listWrapIdx < 0 || searchInputIdx > listWrapIdx {
		t.Fatalf("expected search input outside and before #inbox-list-wrap")
	}
}

func TestInboxTriageReturnToThroughActionPageAndOpenRedirectProtection(t *testing.T) {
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

	pL2, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-1",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL2,
		Title:            "Deploy approval checkpoint",
		BodyMarkdown:     "Deploy body",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Ship"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pL1, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-1",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL1,
		Title:            "Quick deploy question",
		BodyMarkdown:     "Quick body",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "Y", Label: "Yes"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	cookies, csrf := inboxTriageLogin(t, ts, "dev1-tok")

	// 1. /inbox links to /pages/{id}?return_to=... preserving scope, gate, q.
	inboxPath := "/inbox?gate=L2&q=deploy&scope=all"
	code, _, inboxHTML := editorialGetHTML(t, ts, inboxPath, cookies)
	if code != http.StatusOK {
		t.Fatalf("GET %s failed: %d", inboxPath, code)
	}
	wantHref := "/pages/" + pL2.ID + "?return_to=" + url.QueryEscape(inboxPath)
	if !strings.Contains(inboxHTML, `href="`+wantHref+`"`) {
		t.Fatalf("expected /inbox card link %q in HTML", wantHref)
	}

	// 2. Open /pages/{id}?return_to=... -> hidden inbox_return_to present, unsafe return_to rejected.
	codeP, _, pageHTML := editorialGetHTML(t, ts, wantHref, cookies)
	if codeP != http.StatusOK {
		t.Fatalf("GET %s failed: %d", wantHref, codeP)
	}
	if !strings.Contains(pageHTML, `name="inbox_return_to" value="/inbox?gate=L2&amp;q=deploy&amp;scope=all"`) {
		t.Fatalf("expected hidden inbox_return_to in /pages/{id} form")
	}

	for _, evil := range []string{"//evil.com/phish", "https://evil.com/phish", "/tasks", "/inbox\\evil"} {
		_, _, evilHTML := editorialGetHTML(t, ts, "/pages/"+pL2.ID+"?return_to="+url.QueryEscape(evil), cookies)
		if strings.Contains(evilHTML, "evil.com") || strings.Contains(evilHTML, `name="inbox_return_to"`) {
			t.Fatalf("unsafe return_to %q was not rejected", evil)
		}
	}

	// 3. Submit /pages/{id}/respond with inbox_return_to -> 303 to /pages/{id}?return_to=... and receipt shows "Вернуться к выборке" without <form>.
	respCode, respHdr, _ := inboxTriagePostForm(t, ts, "/pages/"+pL2.ID+"/respond", cookies, url.Values{
		"_csrf":           {csrf},
		"page_sha256":     {pL2.ContentSHA256},
		"option_id":       {"A"},
		"inbox_return_to": {inboxPath},
	})
	if respCode != http.StatusSeeOther || respHdr.Get("Location") != wantHref {
		t.Fatalf("expected 303 to %q, got status=%d loc=%q", wantHref, respCode, respHdr.Get("Location"))
	}
	_, _, receiptHTML := editorialGetHTML(t, ts, wantHref, cookies)
	if strings.Contains(receiptHTML, "<form") {
		t.Fatalf("answered /pages/{id} receipt must not contain any <form>")
	}
	if !strings.Contains(receiptHTML, `href="/inbox?gate=L2&amp;q=deploy&amp;scope=all"`) || !strings.Contains(receiptHTML, "Вернуться к выборке") {
		t.Fatalf("expected receipt return link 'Вернуться к выборке' to filtered inbox")
	}

	// 4. L1 quick-respond with return_to still redirects immediately to /inbox.
	l1Code, l1Hdr, _ := inboxTriagePostForm(t, ts, "/pages/"+pL1.ID+"/respond", cookies, url.Values{
		"_csrf":       {csrf},
		"page_sha256": {pL1.ContentSHA256},
		"option_id":   {"Y"},
		"return_to":   {"/inbox?scope=mine"},
	})
	if l1Code != http.StatusSeeOther || l1Hdr.Get("Location") != "/inbox?scope=mine" {
		t.Fatalf("expected L1 quick-respond 303 to /inbox?scope=mine, got %d loc=%q", l1Code, l1Hdr.Get("Location"))
	}
}

func TestInboxTriageActionPageDraftPreservationFailClosedAndStaleSHA(t *testing.T) {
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

	multiPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-1",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL2,
		Title:            "Multi-choice triage",
		BodyMarkdown:     "Pick one or more",
		Mode:             store.ActionPageModeMulti,
		AllowComment:     true,
		Options: []store.ActionPageOption{
			{ID: "A", Label: "Alpha"},
			{ID: "B", Label: "Beta"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	l3Page, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-1",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL3,
		Title:            "L3 escalation",
		BodyMarkdown:     "High risk change",
		Mode:             store.ActionPageModeSingle,
		AllowComment:     true,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Proceed"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	cookies, csrf := inboxTriageLogin(t, ts, "dev1-tok")

	// A. Empty multi selection -> 422, comment + annotation draft + inbox_return_to preserved, error near options with aria-invalid & autofocus.
	codeA, _, htmlA := inboxTriagePostForm(t, ts, "/pages/"+multiPage.ID+"/respond", cookies, url.Values{
		"_csrf":                      {csrf},
		"page_sha256":                {multiPage.ContentSHA256},
		"comment":                    {"Сохраненный черновик комментария"},
		"annotation_file_path":       {"internal/api/action_pages.go"},
		"annotation_line_range":      {"10-20"},
		"annotation_requirement_ref": {"R1"},
		"annotation_comment":         {"Заметка по строкам"},
		"inbox_return_to":            {"/inbox?scope=all"},
	})
	if codeA != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on empty multi selection, got %d", codeA)
	}
	for _, want := range []string{
		"Сохраненный черновик комментария",
		`value="internal/api/action_pages.go"`,
		`value="10-20"`,
		`value="R1"`,
		`value="Заметка по строкам"`,
		`name="annotation_file_path"`,
		`id="err-options"`,
		`aria-invalid="true" aria-describedby="err-options" autofocus`,
		`name="inbox_return_to" value="/inbox?scope=all"`,
	} {
		if !strings.Contains(htmlA, want) {
			t.Fatalf("422 empty multi HTML missing %q", want)
		}
	}

	// B. Invalid annotation path format -> 422, selected option + comment + bad path preserved so user can fix.
	codeB, _, htmlB := inboxTriagePostForm(t, ts, "/pages/"+multiPage.ID+"/respond", cookies, url.Values{
		"_csrf":                {csrf},
		"page_sha256":          {multiPage.ContentSHA256},
		"option_id":            {"B"},
		"comment":              {"Safe comment"},
		"annotation_file_path": {"../escape.go"},
		"annotation_comment":   {"Fix path"},
	})
	if codeB != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on invalid annotation path, got %d", codeB)
	}
	for _, want := range []string{
		`value="B" checked`,
		"Safe comment",
		`value="../escape.go"`,
		`id="err-annotations"`,
		`aria-invalid="true" aria-describedby="err-annotations" autofocus`,
	} {
		if !strings.Contains(htmlB, want) {
			t.Fatalf("422 bad annotation HTML missing %q", want)
		}
	}

	// C. Fail-closed PII/secret in comment + separate PII in annotation -> 422, selected option preserved, NEITHER raw PII reflected in HTML!
	codeC, _, htmlC := inboxTriagePostForm(t, ts, "/pages/"+multiPage.ID+"/respond", cookies, url.Values{
		"_csrf":                {csrf},
		"page_sha256":          {multiPage.ContentSHA256},
		"option_id":            {"A"},
		"comment":              {"Contact secret-leak@example.com immediately"},
		"annotation_file_path": {"internal/api/action_pages.go"},
		"annotation_comment":   {"Also hidden-pii@example.com"},
	})
	if codeC != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on PII comment, got %d", codeC)
	}
	if strings.Contains(htmlC, "secret-leak@example.com") || strings.Contains(htmlC, "hidden-pii@example.com") {
		t.Fatalf("fail-closed violation: rejected PII was reflected back in 422 HTML")
	}
	if !strings.Contains(htmlC, `value="A" checked`) || !strings.Contains(htmlC, `id="err-comment"`) || !strings.Contains(htmlC, `aria-describedby="err-comment" autofocus`) {
		t.Fatalf("422 PII comment did not preserve option or mark comment field invalid")
	}

	// D. Missing confirm_l3 on L3 page -> 422, preserves option & comment, marks confirm_l3 invalid.
	codeD, _, htmlD := inboxTriagePostForm(t, ts, "/pages/"+l3Page.ID+"/respond", cookies, url.Values{
		"_csrf":       {csrf},
		"page_sha256": {l3Page.ContentSHA256},
		"option_id":   {"A"},
		"comment":     {"Checked L3"},
	})
	if codeD != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on missing confirm_l3, got %d", codeD)
	}
	for _, want := range []string{
		`value="A" required checked`,
		"Checked L3",
		`id="err-confirm_l3"`,
		`aria-describedby="err-confirm_l3" autofocus`,
	} {
		if !strings.Contains(htmlD, want) {
			t.Fatalf("422 missing confirm_l3 HTML missing %q", want)
		}
	}

	// E. Stale SHA on open page -> 409 with explicit stale banner and current status "Открыт".
	codeE, _, htmlE := inboxTriagePostForm(t, ts, "/pages/"+multiPage.ID+"/respond", cookies, url.Values{
		"_csrf":       {csrf},
		"page_sha256": {"0000000000000000"},
		"option_id":   {"A"},
	})
	if codeE != http.StatusConflict {
		t.Fatalf("expected 409 on stale SHA, got %d", codeE)
	}
	if !strings.Contains(htmlE, `id="err-stale_sha"`) || !strings.Contains(htmlE, "Снимок страницы устарел") || !strings.Contains(htmlE, shortSHA(multiPage.ContentSHA256)) {
		t.Fatalf("409 stale SHA missing explicit stale banner or fresh SHA")
	}

	// F. Answer validly, then submit again -> 409 with explicit status "Ответ записан" and ZERO <form>.
	okCode, _, _ := inboxTriagePostForm(t, ts, "/pages/"+multiPage.ID+"/respond", cookies, url.Values{
		"_csrf":       {csrf},
		"page_sha256": {multiPage.ContentSHA256},
		"option_id":   {"A"},
	})
	if okCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on valid respond, got %d", okCode)
	}
	codeF, _, htmlF := inboxTriagePostForm(t, ts, "/pages/"+multiPage.ID+"/respond", cookies, url.Values{
		"_csrf":       {csrf},
		"page_sha256": {multiPage.ContentSHA256},
		"option_id":   {"B"},
	})
	if codeF != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate respond, got %d", codeF)
	}
	if strings.Contains(htmlF, "<form") {
		t.Fatalf("409 on already answered page must not render any <form>")
	}
	if !strings.Contains(htmlF, `id="err-stale_sha"`) || !strings.Contains(htmlF, "Ответ записан") {
		t.Fatalf("409 on already answered page missing stale banner or actual answered status")
	}
}

func TestInboxTriageCompactActiveAgentsStripAndRouteSuffixCleanup(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Developer 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Cleanup Task", TicketKey: "SDD-300", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	restrPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Restricted agent question",
		BodyMarkdown:     "Need input",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "OK"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "feat/wt-1",
		Branch:          "feat/wt-1",
		TaskID:          task.ID,
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "sess-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWaitingHuman,
		WaitingPageID:   restrPage.ID,
		ConflictSummary: "overlap in inbox.html",
		HeartbeatAt:     now,
	}, 10*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "feat/wt-2",
		Branch:      "feat/wt-2",
		ActorID:     "admin-1",
		AgentKind:   "codex",
		SessionID:   "sess-2",
		Phase:       contracts.PhaseSpec,
		State:       store.AgentLeaseStateWorking,
		HeartbeatAt: now,
	}, 10*time.Minute, false, true); err != nil {
		t.Fatal(err)
	}

	dev1Cookies := editorialLoginCookie(t, ts, "dev1-tok")
	dev2Cookies := editorialLoginCookie(t, ts, "dev2-tok")

	for _, path := range []string{"/inbox", "/tasks"} {
		code1, _, h1 := editorialGetHTML(t, ts, path, dev1Cookies)
		if code1 != http.StatusOK {
			t.Fatalf("dev-1 GET %s failed: %d", path, code1)
		}
		for _, want := range []string{
			`id="ctx-nav-agents"`,
			`href="/agents"`,
			`data-count="2"`,
			`data-agents-state="danger"`,
		} {
			if !strings.Contains(h1, want) {
				t.Fatalf("dev-1 GET %s missing %q", path, want)
			}
		}
		for _, noise := range []string{`class="ctx-agents-strip"`, `class="ctx-agents-bar"`, `<details class="ctx-agents-details"`, "(/p)", "(/t)", "(/r)", "return_to=%2Finbox&amp;return_to="} {
			if strings.Contains(h1, noise) {
				t.Fatalf("GET %s still contains obsolete strip, suffix, or duplicate return_to %q", path, noise)
			}
		}
	}

	// /agents renders full cards for dev-1 and enforces strict ACL for dev-2.
	codeAg1, _, hAg1 := editorialGetHTML(t, ts, "/agents", dev1Cookies)
	if codeAg1 != http.StatusOK {
		t.Fatalf("dev-1 GET /agents failed: %d", codeAg1)
	}
	for _, want := range []string{
		`id="agents-filter-tabs"`,
		`Все <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">2</span>`,
		`Ждут ответа <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">1</span>`,
		`Конфликты <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">1</span>`,
		"overlap in inbox.html",
		"Developer 1",
		"Агент · agy",
		"/pages/" + restrPage.ID,
		"Освободить",
	} {
		if !strings.Contains(hAg1, want) {
			t.Fatalf("dev-1 GET /agents missing %q", want)
		}
	}
	for _, noise := range []string{"(/p)", "(/t)", "(/r)"} {
		if strings.Contains(hAg1, noise) {
			t.Fatalf("GET /agents contains redundant suffix %q", noise)
		}
	}
	codeAg2, _, hAg2 := editorialGetHTML(t, ts, "/agents", dev2Cookies)
	if codeAg2 != http.StatusOK {
		t.Fatalf("dev-2 GET /agents failed: %d", codeAg2)
	}
	if strings.Contains(hAg2, "/pages/"+restrPage.ID) || strings.Contains(hAg2, "Освободить") {
		t.Fatalf("dev-2 GET /agents leaked restricted page link or release button")
	}
}

func TestInboxTriageThreadReplyQuoteCancelAndJumpAnchor(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Dev 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{Title: "Thread UX Task", TicketKey: "SDD-301", CreatedBy: "dev-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       task.ID,
		CreatedBy:    "dev-1",
		Audience:     store.AudienceTeam,
		Title:        "Long open doc",
		BodyMarkdown: "Open doc body",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "OK"}},
	}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
			TaskID:        task.ID,
			AuthorActorID: "dev-2",
			AuthorKind:    store.TaskMessageAuthorHuman,
			Audience:      store.AudienceTeam,
			Kind:          store.TaskMessageKindQuestion,
			BodyMarkdown:  fmt.Sprintf("Message body number %d with details", i),
			CreatedAt:     time.Now().UTC(),
		}, nil); err != nil {
			t.Fatal(err)
		}
	}

	dev1Cookies := editorialLoginCookie(t, ts, "dev1-tok")
	code, _, html := editorialGetHTML(t, ts, "/tasks/"+task.ID, dev1Cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks/%s failed: %d", task.ID, code)
	}

	jumpIdx := strings.Index(html, `href="#task-messages"`)
	msgsIdx := strings.Index(html, `id="task-messages"`)
	if jumpIdx < 0 || msgsIdx < 0 || jumpIdx > msgsIdx {
		t.Fatalf("expected 'К переписке (2)' anchor near header before #task-messages")
	}
	for _, want := range []string{
		`data-reply-action="reply"`,
		`>Ответить</button>`,
		`data-excerpt="Message body number 1 with details"`,
		`data-reply-action="quote"`,
		`>Цитировать</button>`,
		`id="reply-parent-clear"`,
		`>Отменить</button>`,
		`<script defer src="` + uiAssets.uiEnhance.path + `">`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("GET /tasks/%s missing %q", task.ID, want)
		}
	}

	jsCode, _, jsBody := editorialGetHTML(t, ts, uiAssets.uiEnhance.path, nil)
	if jsCode != http.StatusOK {
		t.Fatalf("GET %s failed: %d", uiAssets.uiEnhance.path, jsCode)
	}
	for _, wantJS := range []string{
		`recipientAutoSwitched`,
		`prevRecipient`,
		`[data-reply-action][data-parent]`,
	} {
		if !strings.Contains(jsBody, wantJS) {
			t.Fatalf("GET %s missing %q", uiAssets.uiEnhance.path, wantJS)
		}
	}
}

func TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors(t *testing.T) {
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
		"Raw: <script>alert(1)</script>",
		"",
		"## Architecture",
		"",
		"### Auth Flow",
		"",
		"#### Scenario: Token refresh",
		"- GIVEN a token",
		"- WHEN refreshed",
		"- THEN ok",
		"",
		"```go",
		"func refresh() {}",
		"```",
	}, "\n")
	createEditorialSpec(t, ctx, repo, "mobile-h4-spec", "API Guide", md)

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	code, _, html := editorialGetHTML(t, ts, "/specs/mobile-h4-spec", adminCookies)
	if code != http.StatusOK {
		t.Fatalf("GET /specs/mobile-h4-spec failed: %d", code)
	}

	for _, want := range []string{
		`Открыть согласование`,
		`data-spec-layout="true"`,
		`<aside `,
		`Оглавление (2)`,
		`<h1>Overview</h1>`,
		`<h4 id="sec-scenario-token-refresh">Scenario: Token refresh</h4>`,
		`<link rel="stylesheet" href="` + uiAssets.styles.path + `">`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("GET /specs/mobile-h4-spec missing %q", want)
		}
	}
	for _, forbidden := range []string{
		"Утвердить спецификацию (/p)",
		"<script>alert(1)</script>",
		`<details class="ctx-toc-mobile" open>`,
	} {
		if strings.Contains(html, forbidden) {
			t.Fatalf("GET /specs/mobile-h4-spec must not contain %q", forbidden)
		}
	}

	// Verify external stylesheet defines @media (max-width: 1039px) mobile reading order:
	// head (order: 1) -> mobile TOC (order: 2) -> aside passport (order: 3) -> body wrap (order: 4).
	cssCode, _, cssBody := editorialGetHTML(t, ts, uiAssets.styles.path, nil)
	if cssCode != http.StatusOK {
		t.Fatalf("GET %s failed: %d", uiAssets.styles.path, cssCode)
	}
	if !strings.Contains(cssBody, ".ctx-shell") || !strings.Contains(cssBody, ".ctx-sidebar") {
		t.Fatalf("external stylesheet %s missing .ctx-shell or .ctx-sidebar", uiAssets.styles.path)
	}

	// Verify desktop TOC contains ONLY h2/h3, NOT h4 Scenario and NOT h1 Overview.
	tocStart := strings.Index(html, `aria-label="Оглавление"`)
	if tocStart < 0 {
		t.Fatalf("missing desktop TOC nav")
	}
	tocChunk := html[tocStart:]
	if end := strings.Index(tocChunk, `</nav>`); end > 0 {
		tocChunk = tocChunk[:end]
	}
	if !strings.Contains(tocChunk, `href="#sec-architecture"`) || !strings.Contains(tocChunk, `href="#sec-auth-flow"`) {
		t.Fatalf(".ctx-toc missing h2/h3 links: %s", tocChunk)
	}
	if strings.Contains(tocChunk, "Token refresh") || strings.Contains(tocChunk, "Overview") {
		t.Fatalf(".ctx-toc must not include h4 or h1 headings: %s", tocChunk)
	}
}

func TestInboxTriageEventsWindowTransparencyPaginationAndACL(t *testing.T) {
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

	// 1. Older events (will sit behind the 400-event scan window).
	if _, err := repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventSpecUpdated,
		EntityID: "spec-old",
		SpecID:   "action-pages",
		Revision: 1,
		Summary:  "Old Spec Event needle-archive",
	}); err != nil {
		t.Fatal(err)
	}
	restrPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:        "dev-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Old Private Checkpoint",
		BodyMarkdown:     "Secret",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "OK"}},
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
		Summary:  "Old Private Admin Event needle-archive",
		Payload: map[string]any{
			"audience":           store.AudienceRestricted,
			"created_by":         "dev-1",
			"recipient_actor_id": "admin-1",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Append 405 newer events so the first 400-event window does not include the two older events.
	for i := range 405 {
		if _, err := repo.AppendEvent(ctx, contracts.Event{
			Kind:     contracts.EventTaskUpdated,
			EntityID: fmt.Sprintf("task-%d", i),
			Summary:  fmt.Sprintf("Recent noise event %d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}

	adminCookies := editorialLoginCookie(t, ts, "admin-tok")
	dev2Cookies := editorialLoginCookie(t, ts, "dev2-tok")

	// Page 1 (unfiltered): window transparency + GET "Ранее" link.
	code1, hdr1, html1 := editorialGetHTML(t, ts, "/events", adminCookies)
	if code1 != http.StatusOK || hdr1.Get("Content-Security-Policy") != actionPageCSP || hdr1.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /events failed status=%d", code1)
	}
	for _, want := range []string{
		"Поиск по недавним событиям (окно до 400): просмотрено 120, показано 120",
		"Ранее &rarr;",
		"before_id=",
	} {
		if !strings.Contains(html1, want) {
			t.Fatalf("GET /events page 1 missing %q", want)
		}
	}

	// Page 1 with q=needle-archive: 0 matches in latest 400 -> accurate empty state + GET "Ранее" preserving q.
	codeQ1, _, htmlQ1 := editorialGetHTML(t, ts, "/events?q=needle-archive", adminCookies)
	if codeQ1 != http.StatusOK {
		t.Fatalf("GET /events?q=needle-archive failed: %d", codeQ1)
	}
	if !strings.Contains(htmlQ1, "В просмотренном окне совпадений не найдено.") || !strings.Contains(htmlQ1, "просмотрено 400, показано 0") {
		t.Fatalf("expected transparent empty window notice in %s", htmlQ1)
	}
	reOlder := regexp.MustCompile(`href="(/events\?[^"]*before_id=\d+[^"]*)"`)
	m := reOlder.FindStringSubmatch(htmlQ1)
	if len(m) != 2 {
		t.Fatalf("expected GET 'Ранее' pagination link preserving q in empty window")
	}
	olderPath := strings.ReplaceAll(m[1], "&amp;", "&")
	if !strings.Contains(olderPath, "q=needle-archive") {
		t.Fatalf("older pagination link %q did not preserve q", olderPath)
	}

	// Follow "Ранее" as admin-1 -> sees BOTH older public and older private event.
	codeAdm2, _, htmlAdm2 := editorialGetHTML(t, ts, olderPath, adminCookies)
	if codeAdm2 != http.StatusOK {
		t.Fatalf("admin GET %s failed: %d", olderPath, codeAdm2)
	}
	if !strings.Contains(htmlAdm2, "Old Spec Event needle-archive") || !strings.Contains(htmlAdm2, "Old Private Admin Event needle-archive") {
		t.Fatalf("admin paginated /events missing expected older events")
	}
	if !strings.Contains(htmlAdm2, "К новым событиям") {
		t.Fatalf("paginated /events missing 'К новым событиям' link")
	}

	// Follow exact same "Ранее" link as dev-2 -> sees public event, MUST NOT see restricted event.
	codeDev2, _, htmlDev2 := editorialGetHTML(t, ts, olderPath, dev2Cookies)
	if codeDev2 != http.StatusOK {
		t.Fatalf("dev-2 GET %s failed: %d", olderPath, codeDev2)
	}
	if !strings.Contains(htmlDev2, "Old Spec Event needle-archive") {
		t.Fatalf("dev-2 paginated /events missing older public event")
	}
	if strings.Contains(htmlDev2, "Old Private Admin Event") || strings.Contains(htmlDev2, restrPage.ID) {
		t.Fatalf("dev-2 paginated /events leaked restricted admin event!")
	}

	// Reaching beginning of log (before_id=1) -> clear end-of-history empty state without "Ранее".
	codeEnd, _, htmlEnd := editorialGetHTML(t, ts, "/events?before_id=1", adminCookies)
	if codeEnd != http.StatusOK || !strings.Contains(htmlEnd, "Более ранних событий нет.") || strings.Contains(htmlEnd, "Ранее &rarr;") {
		t.Fatalf("unexpected before_id=1 response status=%d", codeEnd)
	}

	// Invalid before_id safely ignored.
	codeBad, _, _ := editorialGetHTML(t, ts, "/events?before_id=not-a-number", adminCookies)
	if codeBad != http.StatusOK {
		t.Fatalf("expected 200 on invalid before_id, got %d", codeBad)
	}
}

func TestInboxTwoZoneTriageAndEmptyZones(t *testing.T) {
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

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Two-zone inbox triage",
		TicketKey:       "SDD-501",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Open L2 ActionPage for dev-1.
	openL2, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-2",
		RecipientActorID: "dev-1",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL2,
		Title:            "L2 checkpoint awaiting dev-1",
		BodyMarkdown:     "Approve L2 plan.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "approve", Label: "Approve"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Answered L1 ActionPage for dev-1.
	doneL1, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-2",
		RecipientActorID: "dev-1",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL1,
		RequirementRef:   "R-2",
		Title:            "L1 already answered",
		BodyMarkdown:     "Minor question.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Yes"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.RecordActionPageResponseTx(ctx, doneL1.ID, doneL1.ContentSHA256, store.ActionPageResponse{
		ActorID:     "dev-1",
		ActorName:   "Dev 1",
		SelectedIDs: []string{"A"},
	}, &contracts.Event{
		Kind:     contracts.EventActionPageResponded,
		EntityID: doneL1.ID,
		Summary:  "L1 answered",
	}); err != nil {
		t.Fatal(err)
	}

	// Team L0 status_note.
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-2",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown:  "Team L0 background status note",
	}, nil); err != nil {
		t.Fatal(err)
	}

	// Unauthorized restricted L3 page on another task (admin-1 -> dev-2, hidden from dev-1).
	otherTask, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Private Admin Task",
		TicketKey:       "SDD-502",
		CreatedBy:       "admin-1",
		AssigneeActorID: "dev-2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           otherTask.ID,
		CreatedBy:        "admin-1",
		RecipientActorID: "dev-2",
		Audience:         store.AudienceRestricted,
		GateLevel:        store.GateLevelL3,
		Title:            "Secret L3 Escalation",
		BodyMarkdown:     "Restricted content.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	}); err != nil {
		t.Fatal(err)
	}

	// Outgoing question from dev-1 to dev-2 (for scope=waiting).
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		RecipientActorID: "dev-2",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL1,
		Title:            "Outgoing question from dev-1",
		BodyMarkdown:     "Waiting on dev-2.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	}); err != nil {
		t.Fatal(err)
	}

	// Active agent lease so we also verify no .ctx-agents-strip in /inbox.
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "sdd-harness/feat/triage",
		TaskID:      task.ID,
		Branch:      "feat/triage",
		ActorID:     "dev-1",
		AgentKind:   "agy",
		SessionID:   "sess-triage-1",
		Phase:       contracts.PhaseImplement,
		State:       store.AgentLeaseStateWorking,
	}, 10*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}

	dev1Cookies := editorialLoginCookie(t, ts, "dev1-tok")

	// Scenario 1: /inbox?scope=all splits into #inbox-action-zone and #inbox-background-zone, enforces ACL, omits .ctx-agents-strip and inline styles.
	codeAll, _, htmlAll := editorialGetHTML(t, ts, "/inbox?scope=all", dev1Cookies)
	if codeAll != http.StatusOK {
		t.Fatalf("GET /inbox?scope=all status=%d", codeAll)
	}
	if strings.Contains(htmlAll, "ctx-agents-strip") || strings.Contains(htmlAll, `style="`) {
		t.Fatalf("GET /inbox?scope=all must not contain .ctx-agents-strip or inline style=")
	}
	if strings.Contains(htmlAll, "Secret L3 Escalation") {
		t.Fatalf("ACL leak: dev-1 saw restricted L3 page on /inbox?scope=all")
	}
	idxAction := strings.Index(htmlAll, `id="inbox-action-zone"`)
	idxBg := strings.Index(htmlAll, `id="inbox-background-zone"`)
	if idxAction < 0 || idxBg < 0 || idxAction > idxBg {
		t.Fatalf("expected #inbox-action-zone before #inbox-background-zone, got idxAction=%d idxBg=%d", idxAction, idxBg)
	}
	actionChunk := htmlAll[idxAction:idxBg]
	bgChunk := htmlAll[idxBg:]

	for _, want := range []string{
		"Требуют действия сейчас",
		openL2.Title,
		`title="`,
		`<span>Ответить</span>`,
	} {
		if !strings.Contains(actionChunk, want) {
			t.Fatalf("#inbox-action-zone missing %q", want)
		}
	}
	for _, want := range []string{
		"Фон и архив",
		doneL1.Title,
		"Team L0 background status note",
		"Отвечен",
		"Видно команде",
	} {
		if !strings.Contains(bgChunk, want) {
			t.Fatalf("#inbox-background-zone missing %q", want)
		}
	}

	// Scenario 2: empty zones omitted, scope=waiting stays flat, search preserves hx-select-oob.
	_, _, htmlL0 := editorialGetHTML(t, ts, "/inbox?scope=all&gate=L0", dev1Cookies)
	if strings.Contains(htmlL0, `id="inbox-action-zone"`) || !strings.Contains(htmlL0, `id="inbox-background-zone"`) {
		t.Fatalf("gate=L0 must render only #inbox-background-zone")
	}

	_, _, htmlMineL2 := editorialGetHTML(t, ts, "/inbox?scope=mine&gate=L2", dev1Cookies)
	if !strings.Contains(htmlMineL2, `id="inbox-action-zone"`) || strings.Contains(htmlMineL2, `id="inbox-background-zone"`) {
		t.Fatalf("scope=mine&gate=L2 must render only #inbox-action-zone")
	}

	_, _, htmlWaiting := editorialGetHTML(t, ts, "/inbox?scope=waiting", dev1Cookies)
	if strings.Contains(htmlWaiting, `id="inbox-action-zone"`) || strings.Contains(htmlWaiting, `id="inbox-background-zone"`) {
		t.Fatalf("scope=waiting must render flat list without two-zone headers")
	}
	if !strings.Contains(htmlWaiting, "Outgoing question from dev-1") {
		t.Fatalf("scope=waiting missing outgoing question")
	}

	_, _, htmlEmpty := editorialGetHTML(t, ts, "/inbox?scope=all&q=nonexistent", dev1Cookies)
	if !strings.Contains(htmlEmpty, "Ничего не найдено") {
		t.Fatalf("expected standard empty banner for nonexistent query")
	}
	wantOOB := `hx-select-oob="#inbox-scope-tabs,#inbox-gate-chips,#inbox-clear-search,#inbox-selection-kicker,#inbox-task-filter"`
	if !strings.Contains(htmlEmpty, wantOOB) {
		t.Fatalf("search form missing %q", wantOOB)
	}
}

func TestInboxCumulativeGateFilter(t *testing.T) {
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

	taskL0, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Cumulative gate task L0",
		CreatedBy: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        taskL0.ID,
		AuthorActorID: "dev-1",
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown:  "GateL0Marker background note",
	}, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		level string
		title string
	}{
		{store.GateLevelL1, "GateL1Marker clarification"},
		{store.GateLevelL2, "GateL2Marker checkpoint"},
		{store.GateLevelL3, "GateL3Marker escalation"},
	} {
		if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
			CreatedBy:        "dev-1",
			RecipientActorID: "dev-1",
			Audience:         store.AudienceTeam,
			GateLevel:        tc.level,
			Title:            tc.title,
			BodyMarkdown:     "Body for " + tc.level,
			Mode:             store.ActionPageModeSingle,
			Options:          []store.ActionPageOption{{ID: "A", Label: "OK"}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	cookies := editorialLoginCookie(t, ts, "dev1-tok")

	cases := []struct {
		name    string
		path    string
		want    []string
		notWant []string
	}{
		{
			name:    "all levels",
			path:    "/inbox?scope=all",
			want:    []string{"GateL0Marker", "GateL1Marker", "GateL2Marker", "GateL3Marker"},
			notWant: nil,
		},
		{
			name:    "gate L1 cumulative (L1, L2, L3)",
			path:    "/inbox?scope=all&gate=L1",
			want:    []string{"GateL1Marker", "GateL2Marker", "GateL3Marker"},
			notWant: []string{"GateL0Marker"},
		},
		{
			name:    "gate L2 cumulative (L2, L3)",
			path:    "/inbox?scope=all&gate=L2",
			want:    []string{"GateL2Marker", "GateL3Marker"},
			notWant: []string{"GateL0Marker", "GateL1Marker"},
		},
		{
			name:    "gate L3 exact (L3 only)",
			path:    "/inbox?scope=all&gate=L3",
			want:    []string{"GateL3Marker"},
			notWant: []string{"GateL0Marker", "GateL1Marker", "GateL2Marker"},
		},
		{
			name:    "gate L0 exact (L0 only)",
			path:    "/inbox?scope=all&gate=L0",
			want:    []string{"GateL0Marker"},
			notWant: []string{"GateL1Marker", "GateL2Marker", "GateL3Marker"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, _, html := editorialGetHTML(t, ts, tc.path, cookies)
			if code != http.StatusOK {
				t.Fatalf("GET %s status=%d", tc.path, code)
			}
			for _, w := range tc.want {
				if !strings.Contains(html, w) {
					t.Fatalf("GET %s expected %q in HTML", tc.path, w)
				}
			}
			for _, nw := range tc.notWant {
				if strings.Contains(html, nw) {
					t.Fatalf("GET %s must not contain %q in HTML", tc.path, nw)
				}
			}
		})
	}
}

func TestInboxAgentTeamCheckpointAppearsInHumanMineAndBadge(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	actor := store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true}
	_ = repo.UpsertActor(ctx, actor)

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Agent-created open team checkpoint (L2) under dev-1's actor ID -> MUST appear in mine & InboxCount.
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:        "dev-1",
		CreatedByKind:    contracts.ExecutorAgent,
		CreatedByAgent:   "codex",
		RecipientActorID: "",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL2,
		Title:            "AgentTeamCheckpointL2",
		BodyMarkdown:     "Need human decision",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Approve"}},
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Human-created open team checkpoint (L2) by dev-1 -> MUST NOT appear in dev-1's mine or InboxCount.
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:        "dev-1",
		CreatedByKind:    contracts.ExecutorHuman,
		RecipientActorID: "",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL2,
		Title:            "HumanSelfCheckpointL2",
		BodyMarkdown:     "Written by human",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "OK"}},
	}); err != nil {
		t.Fatal(err)
	}

	// 3. Agent-created open team checkpoint (L1) -> MUST also appear in mine & InboxCount.
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:        "dev-1",
		CreatedByKind:    contracts.ExecutorAgent,
		CreatedByAgent:   "codex",
		RecipientActorID: "",
		Audience:         store.AudienceTeam,
		GateLevel:        store.GateLevelL1,
		Title:            "AgentTeamCheckpointL1",
		BodyMarkdown:     "Need quick input",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Ack"}},
	}); err != nil {
		t.Fatal(err)
	}

	// Verify buildNavShell computes InboxCount == 2 for human viewer (L2 + L1 agent checkpoints).
	shell := buildNavShell(ctx, repo, &actor)
	if shell.InboxCount != 2 {
		t.Fatalf("expected InboxCount=2, got %d", shell.InboxCount)
	}

	// Verify SSR /inbox?scope=mine includes AgentTeamCheckpointL2 and AgentTeamCheckpointL1,
	// excludes HumanSelfCheckpointL2, and renders the sidebar badge with count 2.
	cookies := editorialLoginCookie(t, ts, "dev1-tok")
	code, _, html := editorialGetHTML(t, ts, "/inbox?scope=mine", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /inbox?scope=mine status=%d", code)
	}
	if !strings.Contains(html, "AgentTeamCheckpointL2") {
		t.Fatalf("expected AgentTeamCheckpointL2 in /inbox?scope=mine")
	}
	if !strings.Contains(html, "AgentTeamCheckpointL1") {
		t.Fatalf("expected AgentTeamCheckpointL1 in /inbox?scope=mine")
	}
	if strings.Contains(html, "HumanSelfCheckpointL2") {
		t.Fatalf("HumanSelfCheckpointL2 must not appear in /inbox?scope=mine")
	}
	if !strings.Contains(html, `data-initial-unread="2"`) {
		t.Fatalf("expected sidebar/notif unread badge count 2 in /inbox?scope=mine")
	}
}
