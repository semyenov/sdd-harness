package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func getTasksWithHeaders(t *testing.T, ts *httptest.Server, path string, cookies []*http.Cookie, headers map[string]string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, resp.Header, string(raw)
}

func extractTasksListWrap(t *testing.T, html string) string {
	t.Helper()
	const startMarker = `<div id="tasks-list-wrap">`
	start := strings.Index(html, startMarker)
	if start < 0 {
		t.Fatalf("missing %s in HTML", startMarker)
	}
	rest := html[start:]
	// Find the matching closing </div> for #tasks-list-wrap by tracking div nesting depth.
	depth := 0
	pos := 0
	for pos < len(rest) {
		nextOpen := strings.Index(rest[pos:], "<div")
		nextClose := strings.Index(rest[pos:], "</div>")
		if nextClose < 0 {
			t.Fatalf("unclosed #tasks-list-wrap in HTML")
		}
		if nextOpen >= 0 && nextOpen < nextClose {
			depth++
			pos += nextOpen + 4
			continue
		}
		depth--
		pos += nextClose + len("</div>")
		if depth == 0 {
			return rest[:pos]
		}
	}
	t.Fatalf("failed to extract #tasks-list-wrap")
	return ""
}

func TestTasksSearchBeyond200AndACLScopedCounts(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev One", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead Architect", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "special-owner", Name: "Zoya Petrova", Role: contracts.RoleMember, TokenHash: store.HashToken("zoya-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("scanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// Create target task first so it becomes the oldest task (beyond the first 200 after 210 newer tasks are added).
	targetTask, err := repo.CreateTask(ctx, store.CreateTaskInput{
		TicketKey:       "DEEP-999",
		ChangeSlug:      "deep-archived-change",
		Title:           "Needle Beyond Two Hundred",
		Description:     "Unique payload deep_marker_xyz for pre-pagination search",
		Status:          contracts.TaskStatusDone,
		AssigneeActorID: "special-owner",
		CreatedBy:       "admin-1",
	})
	if err != nil {
		t.Fatalf("create target task: %v", err)
	}

	// Attach one visible open team page, one restricted open page for admin-1, one team message, and one restricted message.
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		Kind:         store.ActionPageKindQuestion,
		GateLevel:    store.GateLevelL1,
		TaskID:       targetTask.ID,
		CreatedBy:    "admin-1",
		Audience:     store.AudienceTeam,
		Title:        "Visible Team Gate",
		BodyMarkdown: "Public team question",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	}); err != nil {
		t.Fatalf("create team action page: %v", err)
	}
	if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		Kind:             store.ActionPageKindQuestion,
		GateLevel:        store.GateLevelL2,
		TaskID:           targetTask.ID,
		CreatedBy:        "admin-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Restricted Admin Gate",
		BodyMarkdown:     "Private admin question",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "ok", Label: "OK"}},
	}); err != nil {
		t.Fatalf("create restricted action page: %v", err)
	}
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        targetTask.ID,
		AuthorActorID: "admin-1",
		AuthorKind:    store.TaskMessageAuthorHuman,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown:  "Team visible comment",
	}, nil); err != nil {
		t.Fatalf("create team message: %v", err)
	}
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           targetTask.ID,
		AuthorActorID:    "admin-1",
		AuthorKind:       store.TaskMessageAuthorHuman,
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Kind:             store.TaskMessageKindStatusNote,
		BodyMarkdown:     "Restricted admin comment",
	}, nil); err != nil {
		t.Fatalf("create restricted message: %v", err)
	}

	// Wait a tiny tick so newer filler tasks have strictly newer UpdatedAt timestamps.
	time.Sleep(2 * time.Millisecond)

	// Create 210 newer tasks (some with pages) so targetTask is guaranteed to be beyond position 200.
	for i := 0; i < 210; i++ {
		filler, err := repo.CreateTask(ctx, store.CreateTaskInput{
			TicketKey:   fmt.Sprintf("FILL-%03d", i+1),
			Title:       fmt.Sprintf("Filler Task %03d", i+1),
			Description: "Regular filler work item",
			Status:      contracts.TaskStatusInProgress,
			CreatedBy:   "dev-1",
		})
		if err != nil {
			t.Fatalf("create filler task %d: %v", i, err)
		}
		if i < 205 {
			// Also create >200 newer action pages so unscoped global ListActionPages(Limit: 200) would miss targetTask's pages.
			if _, _, err := repo.CreateActionPage(ctx, store.ActionPage{
				Kind:         store.ActionPageKindQuestion,
				GateLevel:    store.GateLevelL1,
				TaskID:       filler.ID,
				CreatedBy:    "dev-1",
				Audience:     store.AudienceTeam,
				Title:        fmt.Sprintf("Filler Page %03d", i+1),
				BodyMarkdown: "Filler body",
				Mode:         store.ActionPageModeSingle,
				Options:      []store.ActionPageOption{{ID: "ok", Label: "OK"}},
			}); err != nil {
				t.Fatalf("create filler page %d: %v", i, err)
			}
		}
	}

	devCookies := editorialLoginCookie(t, ts, "dev1-tok")
	adminCookies := editorialLoginCookie(t, ts, "admin-tok")

	// 1. Unfiltered GET /tasks returns the first 200 tasks and does not include targetTask (which is at position 211).
	code, _, unfilteredHTML := editorialGetHTML(t, ts, "/tasks", devCookies)
	if code != http.StatusOK {
		t.Fatalf("GET /tasks status=%d", code)
	}
	if strings.Contains(unfilteredHTML, "Needle Beyond Two Hundred") {
		t.Fatalf("expected unfiltered first 200 tasks to omit task #211")
	}

	// 2. Search by ticket key, participant name, and combined with status=done finds targetTask beyond 200.
	for _, path := range []string{
		"/tasks?q=DEEP-999",
		"/tasks?q=Zoya+Petrova",
		"/tasks?status=done&q=deep_marker_xyz",
		"/tasks?status=done&q=deep-archived-change",
	} {
		code, _, body := editorialGetHTML(t, ts, path, devCookies)
		if code != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, code)
		}
		if !strings.Contains(body, "Needle Beyond Two Hundred") || !strings.Contains(body, "DEEP-999") {
			t.Fatalf("GET %s did not find task beyond 200 records", path)
		}
		if strings.Contains(body, "Filler Task") {
			t.Fatalf("GET %s leaked non-matching filler task", path)
		}
		// Non-admin dev-1 must see only ACL-accessible counts (1 open, 1 total page, 1 message).
		for _, want := range []string{
			"Открытых страниц: 1",
			"Страниц: 1",
			"Сообщений: 1",
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s missing ACL-scoped count %q", path, want)
			}
		}
	}

	// 3. Admin viewer sees both team and restricted pages/messages (2 open, 2 total, 2 messages).
	code, _, adminBody := editorialGetHTML(t, ts, "/tasks?q=DEEP-999", adminCookies)
	if code != http.StatusOK {
		t.Fatalf("admin GET /tasks?q=DEEP-999 status=%d", code)
	}
	for _, want := range []string{
		"Открытых страниц: 2",
		"Страниц: 2",
		"Сообщений: 2",
	} {
		if !strings.Contains(adminBody, want) {
			t.Fatalf("admin GET /tasks?q=DEEP-999 missing %q", want)
		}
	}

	// 4. Store-level Statuses, Offset/Limit, and literal wildcard escaping.
	doneGroup, err := repo.ListTasks(ctx, store.TaskFilter{
		Statuses: []contracts.TaskStatus{contracts.TaskStatusDone, contracts.TaskStatusArchived},
		Limit:    10,
	})
	if err != nil {
		t.Fatalf("ListTasks done group: %v", err)
	}
	if len(doneGroup) != 1 || doneGroup[0].ID != targetTask.ID {
		t.Fatalf("expected 1 done task, got %d", len(doneGroup))
	}

	paged, err := repo.ListTasks(ctx, store.TaskFilter{
		Statuses: []contracts.TaskStatus{contracts.TaskStatusInProgress},
		Offset:   205,
		Limit:    10,
	})
	if err != nil {
		t.Fatalf("ListTasks offset: %v", err)
	}
	if len(paged) != 5 {
		t.Fatalf("expected 5 remaining in_progress tasks after offset 205, got %d", len(paged))
	}

	wildcardOnly, err := repo.ListTasks(ctx, store.TaskFilter{Query: "%"})
	if err != nil {
		t.Fatalf("ListTasks wildcard: %v", err)
	}
	if len(wildcardOnly) != 0 {
		t.Fatalf("expected 0 tasks matching literal '%%', got %d", len(wildcardOnly))
	}
}

func TestTasksTemplFullAndHTMXPartialParityAndXSS(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: `Dev <script>alert("a")</script>`, Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("scanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	_, err = repo.CreateTask(ctx, store.CreateTaskInput{
		TicketKey:       "XSS-1",
		Title:           `Fix <script>alert("xss")</script> in parser`,
		Description:     `Details with <img src=x onerror=alert(1)> payload`,
		Status:          contracts.TaskStatusInProgress,
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	cookies := editorialLoginCookie(t, ts, "dev1-tok")

	// 1. Full GET /tasks?status=active&q=XSS-1
	fullCode, fullHdr, fullHTML := getTasksWithHeaders(t, ts, "/tasks?status=active&q=XSS-1", cookies, nil)
	if fullCode != http.StatusOK {
		t.Fatalf("full GET /tasks status=%d", fullCode)
	}
	if fullHdr.Get("Content-Security-Policy") != actionPageCSP || fullHdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected headers csp=%q cc=%q", fullHdr.Get("Content-Security-Policy"), fullHdr.Get("Cache-Control"))
	}
	for _, want := range []string{
		`<!doctype html>`,
		`<title>Задачи — CTX</title>`,
		`<header class="tg-topbar-wrap">`,
		`id="tasks-region"`,
		`id="tasks-tabs"`,
		`id="tasks-clear-search"`,
		`id="tasks-list-wrap"`,
		`data-utc="`,
		`&lt;script&gt;alert(&#34;xss&#34;)&lt;/script&gt;`,
	} {
		if !strings.Contains(fullHTML, want) {
			t.Fatalf("full GET /tasks missing %q", want)
		}
	}
	for _, forbidden := range []string{
		`style="`,
		`<script>alert("xss")</script>`,
		`<img src=x onerror=alert(1)>`,
	} {
		if strings.Contains(fullHTML, forbidden) {
			t.Fatalf("full GET /tasks must not contain %q", forbidden)
		}
	}

	// 2. Partial HTMX request targeting #tasks-list-wrap (without HX-Boosted).
	partCode, partHdr, partHTML := getTasksWithHeaders(t, ts, "/tasks?status=active&q=XSS-1", cookies, map[string]string{
		"HX-Request": "true",
		"HX-Target":  "tasks-list-wrap",
	})
	if partCode != http.StatusOK {
		t.Fatalf("partial HTMX GET /tasks status=%d", partCode)
	}
	if partHdr.Get("Content-Security-Policy") != actionPageCSP || partHdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("partial unexpected headers csp=%q cc=%q", partHdr.Get("Content-Security-Policy"), partHdr.Get("Cache-Control"))
	}
	for _, forbidden := range []string{
		`<!doctype html>`,
		`<header class="tg-topbar-wrap">`,
		`id="tg-cmdk"`,
		`style="`,
	} {
		if strings.Contains(partHTML, forbidden) {
			t.Fatalf("partial HTMX response must not contain %q", forbidden)
		}
	}
	for _, want := range []string{
		`id="tasks-list-wrap"`,
		`id="tasks-tabs"`,
		`id="tasks-clear-search"`,
		`Сбросить`,
	} {
		if !strings.Contains(partHTML, want) {
			t.Fatalf("partial HTMX response missing %q", want)
		}
	}

	fullListBlock := extractTasksListWrap(t, fullHTML)
	partListBlock := extractTasksListWrap(t, partHTML)
	if fullListBlock != partListBlock {
		t.Fatalf("tasks list HTML mismatch between full GET and HTMX partial:\n--- full ---\n%s\n--- partial ---\n%s", fullListBlock, partListBlock)
	}

	// 3. Boosted HTMX request still returns full document shell.
	boostCode, _, boostHTML := getTasksWithHeaders(t, ts, "/tasks?status=active&q=XSS-1", cookies, map[string]string{
		"HX-Request": "true",
		"HX-Boosted": "true",
		"HX-Target":  "tasks-list-wrap",
	})
	if boostCode != http.StatusOK {
		t.Fatalf("boosted GET /tasks status=%d", boostCode)
	}
	if !strings.Contains(boostHTML, `<!doctype html>`) || !strings.Contains(boostHTML, `<header class="tg-topbar-wrap">`) {
		t.Fatalf("boosted HTMX request must return full page")
	}
}
