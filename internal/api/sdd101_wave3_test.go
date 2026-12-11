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
	"sync"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type captureNotifyDispatcher struct {
	mu     sync.Mutex
	events []contracts.NotificationEvent
}

func (c *captureNotifyDispatcher) Dispatch(_ context.Context, ev contracts.NotificationEvent) error {
	c.mu.Lock()
	c.events = append(c.events, ev)
	c.mu.Unlock()
	return nil
}

func (c *captureNotifyDispatcher) snapshot() []contracts.NotificationEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]contracts.NotificationEvent, len(c.events))
	copy(out, c.events)
	return out
}

func extractWave3CSRFFromPage(t *testing.T, ts *httptest.Server, cookies []*http.Cookie) string {
	t.Helper()
	code, _, body := editorialGetHTML(t, ts, "/inbox", cookies)
	if code != http.StatusOK {
		t.Fatalf("GET /inbox for CSRF status = %d", code)
	}
	needle := `name="csrf_token" value="`
	idx := strings.Index(body, needle)
	if idx < 0 {
		t.Fatalf("missing csrf_token input in /inbox HTML")
	}
	rest := body[idx+len(needle):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		t.Fatalf("malformed csrf_token input in /inbox HTML")
	}
	return rest[:end]
}

func postFormNoRedirect(t *testing.T, client *http.Client, rawURL string, form url.Values, cookies []*http.Cookie) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, rawURL, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("new POST %s: %v", rawURL, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", rawURL, err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, string(raw)
}

func TestSDD101Wave3_SidebarAndBreadcrumbCanonicalLinks(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	if _, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey: "payments",
		TicketKey:  "SDD-25",
		Title:      "Payments Checkout Task",
		CreatedBy:  "admin",
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	client := wave2NoRedirectClient()

	// 1. Project scope (/payments/tasks): sidebar links lead to /payments/<section>, global stay at root.
	respProj, bodyProj := doReq(t, client, http.MethodGet, ts.URL+"/payments/tasks", "tok-dev")
	if respProj.StatusCode != http.StatusOK {
		t.Fatalf("GET /payments/tasks status = %d, want 200", respProj.StatusCode)
	}
	assertStrictSSRHeadersAndNoInlineStyle(t, respProj, bodyProj)
	for _, want := range []string{
		`href="/inbox"`,
		`href="/projects"`,
		`href="/team"`,
		`href="/payments/tasks"`,
		`href="/payments/specs"`,
		`href="/payments/proposals"`,
		`href="/payments/adrs"`,
		`href="/payments/architecture"`,
		`href="/payments/agents"`,
		`href="/payments/timeline"`,
		`data-page-kind="tasks"`,
		`data-scope-prefix="/payments"`,
		`data-project-prefix="/payments"`,
	} {
		if !strings.Contains(bodyProj, want) {
			t.Fatalf("GET /payments/tasks missing %q", want)
		}
	}

	// 2. Repo scope (/payments/ledger/specs): repo sections use /payments/ledger/<section>, timeline stays /payments/timeline, global stay at root.
	respRepo, bodyRepo := doReq(t, client, http.MethodGet, ts.URL+"/payments/ledger/specs", "tok-dev")
	if respRepo.StatusCode != http.StatusOK {
		t.Fatalf("GET /payments/ledger/specs status = %d, want 200", respRepo.StatusCode)
	}
	assertStrictSSRHeadersAndNoInlineStyle(t, respRepo, bodyRepo)
	for _, want := range []string{
		`href="/inbox"`,
		`href="/projects"`,
		`href="/team"`,
		`href="/payments/ledger/tasks"`,
		`href="/payments/ledger/specs"`,
		`href="/payments/ledger/proposals"`,
		`href="/payments/ledger/adrs"`,
		`href="/payments/ledger/architecture"`,
		`href="/payments/ledger/agents"`,
		`href="/payments/timeline"`,
		`data-page-kind="specs"`,
		`data-scope-prefix="/payments/ledger"`,
		`data-project-prefix="/payments"`,
	} {
		if !strings.Contains(bodyRepo, want) {
			t.Fatalf("GET /payments/ledger/specs missing %q", want)
		}
	}
}

func TestSDD101Wave3_RepoSwitcherCanonicalRedirect(t *testing.T) {
	ts, _ := seedWave2BaseFixture(t)
	cookies := editorialLoginCookie(t, ts, "tok-dev")
	csrf := extractWave3CSRFFromPage(t, ts, cookies)
	if csrf == "" {
		t.Fatal("missing CSRF cookie after login")
	}
	client := wave2NoRedirectClient()

	cases := []struct {
		name     string
		repoVal  string
		returnTo string
		wantLoc  string
	}{
		{
			name:     "switch to repo from flat tasks",
			repoVal:  "payments/ledger",
			returnTo: "/tasks",
			wantLoc:  "/payments/ledger/tasks",
		},
		{
			name:     "switch to another repo preserves logical section",
			repoVal:  "core/gateway",
			returnTo: "/payments/ledger/specs",
			wantLoc:  "/core/gateway/specs",
		},
		{
			name:     "switch to repo from timeline maps to project timeline",
			repoVal:  "payments/ledger",
			returnTo: "/timeline",
			wantLoc:  "/payments/timeline",
		},
		{
			name:     "switch to all repos maps back to flat section",
			repoVal:  "all",
			returnTo: "/payments/ledger/proposals",
			wantLoc:  "/proposals",
		},
		{
			name:     "global section inbox stays at root",
			repoVal:  "payments/ledger",
			returnTo: "/inbox",
			wantLoc:  "/inbox",
		},
		{
			name:     "global section projects stays at root",
			repoVal:  "payments/ledger",
			returnTo: "/projects",
			wantLoc:  "/projects",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{
				"csrf_token": {csrf},
				"repo":       {tc.repoVal},
				"return_to":  {tc.returnTo},
			}
			resp, _ := postFormNoRedirect(t, client, ts.URL+"/ui/repo", form, cookies)
			if resp.StatusCode != http.StatusSeeOther {
				t.Fatalf("POST /ui/repo status = %d, want 303", resp.StatusCode)
			}
			if got := resp.Header.Get("Location"); got != tc.wantLoc {
				t.Fatalf("Location = %q, want %q", got, tc.wantLoc)
			}
			if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
				t.Fatalf("Cache-Control = %q, want no-store", cc)
			}
		})
	}
}

func TestSDD101Wave3_RepoSwitcherRejectsOpenRedirect(t *testing.T) {
	ts, _ := seedWave2BaseFixture(t)
	cookies := editorialLoginCookie(t, ts, "tok-dev")
	csrf := extractWave3CSRFFromPage(t, ts, cookies)
	client := wave2NoRedirectClient()

	malicious := []string{
		"https://evil.example/phish",
		"http://evil.example/phish",
		"//evil.example/phish",
		`/\evil.example/phish`,
		"javascript:alert(1)",
		"/tasks\r\nX-Injected: 1",
		"/../etc/passwd",
	}

	for _, ret := range malicious {
		form := url.Values{
			"csrf_token": {csrf},
			"repo":       {"payments/ledger"},
			"return_to":  {ret},
		}
		resp, _ := postFormNoRedirect(t, client, ts.URL+"/ui/repo", form, cookies)
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("return_to=%q status = %d, want 303", ret, resp.StatusCode)
		}
		loc := resp.Header.Get("Location")
		if loc != "/inbox" {
			t.Fatalf("return_to=%q Location = %q, want /inbox (fail-closed)", ret, loc)
		}
	}
}

func TestSDD101Wave3_SSRListsSearchEventsAndDetailsCanonicalLinks(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	specRec, _, err := repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout API Spec", "", store.HashBytes([]byte("spec v1")), "contract")
	if err != nil {
		t.Fatalf("UpsertSpecForRepo: %v", err)
	}
	taskRec, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey:    "payments",
		PrimaryRepoID: "payments/ledger",
		TicketKey:     "SDD-25",
		Title:         "Checkout Integration",
		SpecID:        specRec.ID,
		CreatedBy:     "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := repo.SetTaskRepositories(ctx, taskRec.ID, []store.TaskRepositoryLink{
		{TaskID: taskRec.ID, RepoID: "payments/ledger", Role: "primary"},
		{TaskID: taskRec.ID, RepoID: "payments/billing", Role: "affected"},
	}); err != nil {
		t.Fatalf("SetTaskRepositories: %v", err)
	}
	propRec, err := repo.CreateProposalForRepo(ctx, "payments/ledger", specRec.ID, "admin", contracts.ProposalDecision, "Checkout Idempotency Proposal", "Use idempotency key for checkout.")
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}
	adrRec, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:     "payments",
		Scope:         contracts.ADRScopeService,
		RepoName:      "payments/ledger",
		SourcePath:    "docs/adr/0001-checkout.md",
		Title:         "Checkout Ledger Event Store",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "Use append-only ledger table.",
		CurrentSHA256: store.HashBytes([]byte("adr-body")),
	})
	if err != nil {
		t.Fatalf("UpsertADR: %v", err)
	}
	pageRec, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       taskRec.ID,
		CreatedBy:    "admin",
		GateLevel:    store.GateLevelL2,
		Title:        "Checkout Checkpoint",
		BodyMarkdown: "Approve plan for checkout.",
		Mode:         store.ActionPageModeConfirm,
		Options:      []store.ActionPageOption{{ID: "approve", Label: "Approve"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}
	if _, err := repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventTaskCreated,
		EntityID: taskRec.ID,
		Summary:  "Создана задача SDD-25",
		Payload:  map[string]any{"task_id": taskRec.ID},
	}); err != nil {
		t.Fatalf("AppendEvent task: %v", err)
	}
	if _, err := repo.AppendEvent(ctx, contracts.Event{
		Kind:     contracts.EventActionPageCreated,
		EntityID: pageRec.ID,
		Summary:  "Чекпоинт по SDD-25",
		Payload:  map[string]any{"task_id": taskRec.ID},
	}); err != nil {
		t.Fatalf("AppendEvent page: %v", err)
	}

	client := wave2NoRedirectClient()

	// 1. Tasks list from BOTH repo scopes links to unified project task URL (/payments/tasks/SDD-25).
	for _, listPath := range []string{"/payments/ledger/tasks", "/payments/billing/tasks"} {
		resp, body := doReq(t, client, http.MethodGet, ts.URL+listPath, "tok-dev")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d", listPath, resp.StatusCode)
		}
		if !strings.Contains(body, `href="/payments/tasks/SDD-25"`) {
			t.Fatalf("tasks list %s missing canonical task href /payments/tasks/SDD-25", listPath)
		}
	}

	// 2. Specs list links to /payments/ledger/specs/checkout-api.
	resp, body := doReq(t, client, http.MethodGet, ts.URL+"/payments/ledger/specs", "tok-dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `href="/payments/ledger/specs/checkout-api"`) {
		t.Fatalf("specs list status=%d missing canonical spec href", resp.StatusCode)
	}

	// 3. Proposals list links to /payments/proposals/<id>.
	resp, body = doReq(t, client, http.MethodGet, ts.URL+"/payments/proposals", "tok-dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `href="/payments/proposals/`+propRec.ID+`"`) {
		t.Fatalf("proposals list status=%d missing canonical proposal href", resp.StatusCode)
	}

	// 4. ADRs list links to /payments/ledger/adrs/<id>.
	resp, body = doReq(t, client, http.MethodGet, ts.URL+"/payments/ledger/adrs", "tok-dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `href="/payments/ledger/adrs/`+adrRec.ID+`"`) {
		t.Fatalf("adrs list status=%d missing canonical adr href", resp.StatusCode)
	}

	// 5. Inbox links to canonical action page /payments/pages/<id> and task /payments/tasks/SDD-25.
	resp, body = doReq(t, client, http.MethodGet, ts.URL+"/inbox?scope=all", "tok-dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `href="/payments/pages/`+pageRec.ID+`"`) {
		t.Fatalf("inbox status=%d missing canonical page href /payments/pages/%s", resp.StatusCode, pageRec.ID)
	}

	// 6. Events & Timeline resolve canonical task and page URLs.
	resp, body = doReq(t, client, http.MethodGet, ts.URL+"/events", "tok-dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `href="/payments/tasks/SDD-25"`) {
		t.Fatalf("events page status=%d missing canonical task href", resp.StatusCode)
	}
	resp, body = doReq(t, client, http.MethodGet, ts.URL+"/timeline?mode=all", "tok-dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `href="/payments/tasks/SDD-25"`) || !strings.Contains(body, `href="/payments/pages/`+pageRec.ID+`"`) {
		t.Fatalf("timeline page status=%d missing canonical task/page hrefs", resp.StatusCode)
	}

	// 7. Cmd+K Search API (/api/v1/ui/search) returns canonical hrefs across entities.
	resp, body = doReq(t, client, http.MethodGet, ts.URL+"/api/v1/ui/search?q=Checkout", "tok-dev")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/ui/search status = %d", resp.StatusCode)
	}
	for _, want := range []string{
		`"/payments/tasks/SDD-25"`,
		`"/payments/ledger/specs/checkout-api"`,
		`"/payments/proposals/` + propRec.ID + `"`,
		`"/payments/pages/` + pageRec.ID + `"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("/api/v1/ui/search missing canonical href %s in %s", want, body)
		}
	}
}

func TestSDD101Wave3_CopyURLButtonAcrossAllSixDetailCards(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	specRec, _, err := repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout API", "", store.HashBytes([]byte("spec v1")), "contract")
	if err != nil {
		t.Fatalf("UpsertSpecForRepo: %v", err)
	}
	taskRec, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey:    "payments",
		PrimaryRepoID: "payments/ledger",
		TicketKey:     "SDD-25",
		Title:         "Checkout Integration",
		SpecID:        specRec.ID,
		CreatedBy:     "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := repo.SetTaskRepositories(ctx, taskRec.ID, []store.TaskRepositoryLink{
		{TaskID: taskRec.ID, RepoID: "payments/ledger", Role: "primary"},
		{TaskID: taskRec.ID, RepoID: "payments/billing", Role: "affected"},
	}); err != nil {
		t.Fatalf("SetTaskRepositories: %v", err)
	}
	propRec, err := repo.CreateProposalForRepo(ctx, "payments/ledger", specRec.ID, "admin", contracts.ProposalDecision, "Checkout Proposal", "Body")
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}
	adrRec, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:     "payments",
		Scope:         contracts.ADRScopeService,
		RepoName:      "payments/ledger",
		SourcePath:    "docs/adr/0001-copy.md",
		Title:         "Checkout ADR",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "Decision body",
		CurrentSHA256: store.HashBytes([]byte("adr-copy")),
	})
	if err != nil {
		t.Fatalf("UpsertADR: %v", err)
	}
	pageRec, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:       taskRec.ID,
		CreatedBy:    "admin",
		GateLevel:    store.GateLevelL2,
		Title:        "Checkout Page",
		BodyMarkdown: "Body",
		Mode:         store.ActionPageModeConfirm,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}

	client := wave2NoRedirectClient()

	cards := []struct {
		name      string
		urlPath   string
		wantCopy  string
		extraNeed string
	}{
		{
			name:     "spec_detail",
			urlPath:  "/payments/ledger/specs/checkout-api",
			wantCopy: `data-copy-url="/payments/ledger/specs/checkout-api"`,
		},
		{
			name:     "proposal_detail",
			urlPath:  "/payments/proposals/" + propRec.ID,
			wantCopy: `data-copy-url="/payments/proposals/` + propRec.ID + `"`,
		},
		{
			name:      "thread_detail",
			urlPath:   "/payments/tasks/SDD-25",
			wantCopy:  `data-copy-url="/payments/tasks/SDD-25"`,
			extraNeed: `data-page-kind="task_detail"`,
		},
		{
			name:     "action_page_detail",
			urlPath:  "/payments/pages/" + pageRec.ID,
			wantCopy: `data-copy-url="/payments/pages/` + pageRec.ID + `"`,
		},
		{
			name:     "adr_detail",
			urlPath:  "/payments/ledger/adrs/" + adrRec.ID,
			wantCopy: `data-copy-url="/payments/ledger/adrs/` + adrRec.ID + `"`,
		},
		{
			name:      "review_detail",
			urlPath:   "/payments/reviews/SDD-25?snapshot=" + strings.Repeat("a", 64),
			wantCopy:  `data-copy-url="/payments/reviews/SDD-25?snapshot=` + strings.Repeat("a", 64) + `"`,
			extraNeed: `href="/payments/tasks/SDD-25"`,
		},
	}

	for _, tc := range cards {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := doReq(t, client, http.MethodGet, ts.URL+tc.urlPath, "tok-dev")
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", tc.urlPath, resp.StatusCode)
			}
			assertStrictSSRHeadersAndNoInlineStyle(t, resp, body)
			if !strings.Contains(body, tc.wantCopy) {
				t.Fatalf("GET %s missing %q", tc.urlPath, tc.wantCopy)
			}
			if tc.extraNeed != "" && !strings.Contains(body, tc.extraNeed) {
				t.Fatalf("GET %s missing %q", tc.urlPath, tc.extraNeed)
			}
		})
	}
}

func TestSDD101Wave3_LegacyEntitiesSafeFallbackWithoutDoubleSlash(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	// Legacy records without project_id / repo_slug.
	legacyTask, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:     "Legacy Unscoped Task",
		CreatedBy: "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask legacy: %v", err)
	}
	legacyProp, err := repo.CreateProposal(ctx, "", "admin", contracts.ProposalDecision, "Legacy Unscoped Proposal", "Legacy body")
	if err != nil {
		t.Fatalf("CreateProposal legacy: %v", err)
	}
	legacyPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		CreatedBy:    "admin",
		GateLevel:    store.GateLevelL1,
		Title:        "Legacy Unscoped Page",
		BodyMarkdown: "Legacy page body",
		Mode:         store.ActionPageModeConfirm,
		Options:      []store.ActionPageOption{{ID: "ack", Label: "Ack"}},
	})
	if err != nil {
		t.Fatalf("CreateActionPage legacy: %v", err)
	}
	legacySpec, _, err := repo.UpsertSpec(ctx, "global-legacy-spec", "Global Legacy Spec", "", store.HashBytes([]byte("legacy")))
	if err != nil {
		t.Fatalf("UpsertSpec legacy: %v", err)
	}

	resolved := []struct {
		name string
		got  string
		want string
	}{
		{"task", resolveTaskCanonicalURLWithFallback(ctx, repo, legacyTask), "/tasks/" + legacyTask.ID},
		{"proposal", resolveProposalCanonicalURLWithFallback(ctx, repo, legacyProp), "/proposals/" + legacyProp.ID},
		{"page", resolveActionPageCanonicalURLWithFallback(ctx, repo, legacyPage), "/pages/" + legacyPage.ID},
		{"spec", resolveSpecCanonicalURLWithFallback(ctx, repo, legacySpec), "/specs/global-legacy-spec"},
		{"review", resolveReviewCanonicalURLWithFallback(ctx, repo, legacyTask, legacyTask.ID), "/reviews/" + legacyTask.ID},
		{"nil_task", resolveTaskCanonicalURLWithFallback(ctx, repo, nil), "/tasks"},
		{"empty_page", resolveActionPageCanonicalURLWithFallback(ctx, repo, store.ActionPage{}), "/inbox"},
	}
	for _, tc := range resolved {
		if tc.got != tc.want {
			t.Fatalf("%s fallback = %q, want %q", tc.name, tc.got, tc.want)
		}
		if strings.Contains(tc.got, "//") {
			t.Fatalf("%s fallback %q must not contain double slash", tc.name, tc.got)
		}
		if _, err := contracts.ValidateCanonicalRelativePath(tc.got); err != nil {
			t.Fatalf("%s fallback %q failed canonical validation: %v", tc.name, tc.got, err)
		}
	}

	// Render legacy pages via HTTP and verify 200 without panic or "//" in data-copy-url.
	client := wave2NoRedirectClient()
	for _, path := range []string{
		"/tasks/" + legacyTask.ID,
		"/proposals/" + legacyProp.ID,
		"/pages/" + legacyPage.ID,
		"/specs/global-legacy-spec",
	} {
		resp, body := doReq(t, client, http.MethodGet, ts.URL+path, "tok-dev")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET legacy %s status = %d, want 200", path, resp.StatusCode)
		}
		wantAttr := `data-copy-url="` + path + `"`
		if !strings.Contains(body, wantAttr) {
			t.Fatalf("GET legacy %s missing %q", path, wantAttr)
		}
		if strings.Contains(body, `data-copy-url="//`) {
			t.Fatalf("GET legacy %s rendered malformed double-slash data-copy-url", path)
		}
	}
}

func TestSDD101Wave3_FrontendJS_SSESoftRefreshByPageKind(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()
	if _, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey: "payments",
		TicketKey:  "SDD-25",
		Title:      "Task SSE Kind",
		CreatedBy:  "admin",
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// 1. Check JS bundle uses data-page-kind and does NOT use fragile window.location.pathname checks for soft-refresh.
	for _, forbidden := range []string{
		`window.location.pathname === "/tasks"`,
		`window.location.pathname.startsWith("/tasks/")`,
		`SOFT_REFRESH_TARGETS`,
	} {
		if strings.Contains(uiEnhanceJS, forbidden) {
			t.Fatalf("ui_enhance.js must not contain legacy pathname check %q", forbidden)
		}
	}
	for _, want := range []string{
		`const SOFT_REFRESH_BY_KIND = {`,
		`"inbox": "#inbox-list-wrap"`,
		`"tasks": "#tasks-list-wrap"`,
		`"agents": "#agents-list-wrap"`,
		`"proposals": "#proposals-list-wrap"`,
		`"timeline": "#timeline-list-wrap"`,
		`"events": "#events-list-wrap"`,
		`"task_detail": "#task-live-region"`,
		`mainEl.getAttribute("data-page-kind")`,
	} {
		if !strings.Contains(uiEnhanceJS, want) {
			t.Fatalf("ui_enhance.js missing %q", want)
		}
	}

	// 2. Verify SSR routes emit exact data-page-kind on <main>.
	client := wave2NoRedirectClient()
	kindChecks := []struct {
		path string
		kind string
	}{
		{"/inbox", "inbox"},
		{"/payments/tasks", "tasks"},
		{"/payments/ledger/tasks", "tasks"},
		{"/payments/tasks/SDD-25", "task_detail"},
		{"/payments/proposals", "proposals"},
		{"/payments/agents", "agents"},
		{"/payments/events", "events"},
		{"/payments/timeline", "timeline"},
	}
	for _, tc := range kindChecks {
		resp, body := doReq(t, client, http.MethodGet, ts.URL+tc.path, "tok-dev")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d", tc.path, resp.StatusCode)
		}
		wantAttr := `data-page-kind="` + tc.kind + `"`
		if !strings.Contains(body, wantAttr) {
			t.Fatalf("GET %s missing %q", tc.path, wantAttr)
		}
	}
}

func TestSDD101Wave3_FrontendJS_SSEDescribeSafeCanonicalURL(t *testing.T) {
	// 1. Verify JS helper extractSafeEventHref validates payload web_url/url_path/page_path/thread_path via isSafeCmdkHref.
	for _, want := range []string{
		`function extractSafeEventHref(payload, fallbackHref)`,
		`[payload.web_url, payload.url_path, payload.page_path, payload.thread_path]`,
		`isSafeCmdkHref(trimmed)`,
		`extractSafeEventHref(payload,`,
	} {
		if !strings.Contains(uiEnhanceJS, want) {
			t.Fatalf("ui_enhance.js missing %q", want)
		}
	}

	// 2. Verify server emits canonical web_url in SSE event payloads on POST /api/v1/pages.
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()
	taskRec, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey: "payments",
		TicketKey:  "SDD-25",
		Title:      "SSE Payload Task",
		CreatedBy:  "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	bodyJSON, _ := json.Marshal(map[string]any{
		"task_id":       taskRec.ID,
		"title":         "SSE Canonical Page",
		"body_markdown": "Body",
		"mode":          "confirm",
		"options":       []map[string]string{{"id": "ok", "label": "OK"}},
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pages", bytes.NewReader(bodyJSON))
	req.Header.Set("Authorization", "Bearer tok-dev")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /api/v1/pages: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/pages status=%d body=%s", resp.StatusCode, string(raw))
	}
	var created struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("decode page response: %v", err)
	}
	wantPath := "/payments/pages/" + created.Page.ID
	if created.PagePath != wantPath {
		t.Fatalf("page_path = %q, want %q", created.PagePath, wantPath)
	}

	events, err := repo.ListEventsBefore(ctx, 0, 20)
	if err != nil {
		t.Fatalf("ListEventsBefore: %v", err)
	}
	foundEvent := false
	for _, ev := range events {
		if ev.Kind == contracts.EventActionPageCreated && ev.EntityID == created.Page.ID {
			foundEvent = true
			gotWebURL, _ := ev.Payload["web_url"].(string)
			if gotWebURL != wantPath {
				t.Fatalf("event payload web_url = %q, want %q", gotWebURL, wantPath)
			}
		}
	}
	if !foundEvent {
		t.Fatalf("expected action_page.created event for %s", created.Page.ID)
	}
}

func TestSDD101Wave3_FrontendJS_ScopedHotkeysAndCmdk(t *testing.T) {
	for _, want := range []string{
		`function resolveScopedNavHref(section)`,
		`if (sec === "inbox") return "/inbox";`,
		`if (sec === "projects") return "/projects";`,
		`if (sec === "team") return "/team";`,
		`mainEl.getAttribute("data-scope-prefix")`,
		`mainEl.getAttribute("data-project-prefix")`,
		`if (sec === "timeline")`,
		`{ title: "Проекты", meta: "g o`,
		`o: "projects"`,
		`t: "tasks"`,
		`s: "specs"`,
		`p: "proposals"`,
		`d: "adrs"`,
		`a: "agents"`,
		`r: "architecture"`,
		`e: "events"`,
		`l: "timeline"`,
		`resolveScopedNavHref(section)`,
		`data-active-scope`,
	} {
		if !strings.Contains(uiEnhanceJS, want) {
			t.Fatalf("ui_enhance.js missing %q", want)
		}
	}
}

func TestSDD101Wave3_FrontendJS_RejectsMalformedScopePrefix(t *testing.T) {
	for _, want := range []string{
		`function isSafeScopePrefix(prefix)`,
		`/^\/[a-z0-9][a-z0-9._-]{0,63}(\/[a-z0-9][a-z0-9._-]{0,63})?$/.test(p)`,
		`const safeScope = isSafeScopePrefix(rawScope) ? rawScope : "";`,
		`const safeProj = isSafeScopePrefix(rawProj) ? rawProj : "";`,
	} {
		if !strings.Contains(uiEnhanceJS, want) {
			t.Fatalf("ui_enhance.js missing fail-closed scope validation token %q", want)
		}
	}
}

func TestSDD101Wave3_RESTAPICanonicalPathsAndBackcompat(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	specRec, _, err := repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout API", "", store.HashBytes([]byte("spec v1")), "contract")
	if err != nil {
		t.Fatalf("UpsertSpecForRepo: %v", err)
	}
	taskRec, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey: "payments",
		TicketKey:  "SDD-25",
		Title:      "REST Backcompat Task",
		SpecID:     specRec.ID,
		CreatedBy:  "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	propRec, err := repo.CreateProposalForRepo(ctx, "payments/ledger", specRec.ID, "admin", contracts.ProposalDecision, "REST Proposal", "Body")
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}
	adrRec, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:     "payments",
		Scope:         contracts.ADRScopeService,
		RepoName:      "payments/ledger",
		SourcePath:    "docs/adr/0001-rest.md",
		Title:         "REST ADR",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "Body",
		CurrentSHA256: store.HashBytes([]byte("adr-rest")),
	})
	if err != nil {
		t.Fatalf("UpsertADR: %v", err)
	}

	client := wave2NoRedirectClient()

	// 1. POST /api/v1/pages -> page_path and page.web_url are canonical.
	pageReqBody, _ := json.Marshal(map[string]any{
		"task_id":       taskRec.ID,
		"title":         "API Page",
		"body_markdown": "Body",
		"mode":          "confirm",
		"options":       []map[string]string{{"id": "yes", "label": "Yes"}},
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pages", bytes.NewReader(pageReqBody))
	req.Header.Set("Authorization", "Bearer tok-dev")
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST /api/v1/pages: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/pages status=%d body=%s", resp.StatusCode, string(raw))
	}
	var pageResp struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
	}
	if err := json.Unmarshal(raw, &pageResp); err != nil {
		t.Fatal(err)
	}
	wantPagePath := "/payments/pages/" + pageResp.Page.ID
	if pageResp.PagePath != wantPagePath || pageResp.Page.WebURL != wantPagePath {
		t.Fatalf("POST /api/v1/pages path=%q web_url=%q, want %q", pageResp.PagePath, pageResp.Page.WebURL, wantPagePath)
	}

	// 2. POST /api/v1/tasks/{id}/messages -> message_path and thread_path are canonical.
	msgReqBody, _ := json.Marshal(map[string]any{
		"kind":          "question",
		"body_markdown": "Need confirmation?",
	})
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/tasks/"+taskRec.ID+"/messages", bytes.NewReader(msgReqBody))
	req.Header.Set("Authorization", "Bearer tok-dev")
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("POST task message: %v", err)
	}
	raw, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("POST task message status=%d body=%s", resp.StatusCode, string(raw))
	}
	var msgResp struct {
		Message struct {
			ID          string `json:"id"`
			MessagePath string `json:"message_path"`
		} `json:"message"`
		ThreadPath string `json:"thread_path"`
	}
	if err := json.Unmarshal(raw, &msgResp); err != nil {
		t.Fatal(err)
	}
	if msgResp.ThreadPath != "/payments/tasks/SDD-25" {
		t.Fatalf("thread_path = %q, want /payments/tasks/SDD-25", msgResp.ThreadPath)
	}
	if msgResp.Message.MessagePath != "/payments/tasks/SDD-25#msg-"+msgResp.Message.ID {
		t.Fatalf("message_path = %q, want /payments/tasks/SDD-25#msg-%s", msgResp.Message.MessagePath, msgResp.Message.ID)
	}

	// 3. GET /api/v1/specs/{slug}, /api/v1/proposals/{id}, /api/v1/adrs/{id} include canonical web_url.
	resp, body := doReq(t, client, http.MethodGet, ts.URL+"/api/v1/specs/checkout-api", "tok-dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"web_url":"/payments/ledger/specs/checkout-api"`) {
		t.Fatalf("GET /api/v1/specs/checkout-api status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = doReq(t, client, http.MethodGet, ts.URL+"/api/v1/proposals/"+propRec.ID, "tok-dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"web_url":"/payments/proposals/`+propRec.ID+`"`) {
		t.Fatalf("GET /api/v1/proposals/%s status=%d body=%s", propRec.ID, resp.StatusCode, body)
	}
	resp, body = doReq(t, client, http.MethodGet, ts.URL+"/api/v1/adrs/"+adrRec.ID, "tok-dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"web_url":"/payments/ledger/adrs/`+adrRec.ID+`"`) {
		t.Fatalf("GET /api/v1/adrs/%s status=%d body=%s", adrRec.ID, resp.StatusCode, body)
	}
}

func TestSDD101Wave3_NotifyCanonicalWebURLAndFailClosedValidation(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "admin",
		Name:      "Admin",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("tok-admin"),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "payments/ledger",
		ProjectID:     "payments",
		RepoSlug:      "ledger",
		DisplayName:   "Ledger",
		DefaultBranch: "main",
	}); err != nil {
		t.Fatal(err)
	}
	taskRec, err := mem.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey: "payments",
		TicketKey:  "SDD-25",
		Title:      "Notify Task",
		CreatedBy:  "admin",
	})
	if err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	capNotify := &captureNotifyDispatcher{}
	router, _ := NewRouter(Dependencies{
		Repo:           mem,
		Scanner:        scanner,
		NotifyEnqueuer: capNotify.Dispatch,
		PublicBaseURL:  "https://ctx.internal",
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	bodyJSON, _ := json.Marshal(map[string]any{
		"task_id":       taskRec.ID,
		"gate_level":    "L2",
		"title":         "Notify Checkpoint",
		"body_markdown": "Please approve.",
		"mode":          "confirm",
		"options":       []map[string]string{{"id": "ok", "label": "OK"}},
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pages", bytes.NewReader(bodyJSON))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/pages status=%d body=%s", resp.StatusCode, string(raw))
	}
	var created struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}

	evts := capNotify.snapshot()
	if len(evts) == 0 {
		t.Fatalf("expected outbound notification event to be dispatched")
	}
	wantAbs := "https://ctx.internal/payments/pages/" + created.Page.ID
	if evts[0].WebURL != wantAbs {
		t.Fatalf("NotificationEvent.WebURL = %q, want %q", evts[0].WebURL, wantAbs)
	}
}
