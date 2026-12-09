package api

import (
	"context"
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

func TestAgentsPageHelpers(t *testing.T) {
	t.Run("parseTaskProgress", func(t *testing.T) {
		cases := []struct {
			in    string
			done  int
			total int
			ok    bool
		}{
			{"2/5", 2, 5, true},
			{"0/4", 0, 4, true},
			{"5/5", 5, 5, true},
			{"", 0, 0, false},
			{"invalid", 0, 0, false},
			{"6/5", 0, 0, false},
			{"-1/5", 0, 0, false},
			{"1/0", 0, 0, false},
			{"1/2/3", 0, 0, false},
		}
		for _, tc := range cases {
			d, tot, ok := parseTaskProgress(tc.in)
			if d != tc.done || tot != tc.total || ok != tc.ok {
				t.Errorf("parseTaskProgress(%q) = (%d, %d, %v), want (%d, %d, %v)", tc.in, d, tot, ok, tc.done, tc.total, tc.ok)
			}
		}
	})

	t.Run("normalizeAgentsFilter", func(t *testing.T) {
		if got := normalizeAgentsFilter("waiting"); got != "waiting" {
			t.Fatalf("got %q, want waiting", got)
		}
		if got := normalizeAgentsFilter("working"); got != "working" {
			t.Fatalf("got %q, want working", got)
		}
		if got := normalizeAgentsFilter("conflicts"); got != "conflicts" {
			t.Fatalf("got %q, want conflicts", got)
		}
		if got := normalizeAgentsFilter("unknown"); got != "all" {
			t.Fatalf("got %q, want all", got)
		}
		if got := normalizeAgentsFilter(""); got != "all" {
			t.Fatalf("got %q, want all", got)
		}
	})

	t.Run("safeAgentsReturnPath", func(t *testing.T) {
		if got := safeAgentsReturnPath("/agents"); got != "/agents" {
			t.Fatalf("got %q, want /agents", got)
		}
		if got := safeAgentsReturnPath("/agents?filter=waiting"); got != "/agents?filter=waiting" {
			t.Fatalf("got %q, want /agents?filter=waiting", got)
		}
		if got := safeAgentsReturnPath("/agents?filter=bogus"); got != "/agents" {
			t.Fatalf("got %q, want /agents", got)
		}
		if got := safeAgentsReturnPath("https://evil.example/agents"); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
		if got := safeAgentsReturnPath("//evil.example/agents"); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})

	t.Run("summarizeAgentsNavStateFromLeases", func(t *testing.T) {
		if cnt, st := summarizeAgentsNavStateFromLeases(nil); cnt != 0 || st != "" {
			t.Fatalf("empty leases: got (%d, %q), want (0, \"\")", cnt, st)
		}
		working := []store.AgentLease{{WorktreeKey: "w1", State: store.AgentLeaseStateWorking}}
		if cnt, st := summarizeAgentsNavStateFromLeases(working); cnt != 1 || st != "working" {
			t.Fatalf("working leases: got (%d, %q), want (1, working)", cnt, st)
		}
		waiting := []store.AgentLease{
			{WorktreeKey: "w1", State: store.AgentLeaseStateWorking},
			{WorktreeKey: "w2", State: store.AgentLeaseStateWaitingHuman},
		}
		if cnt, st := summarizeAgentsNavStateFromLeases(waiting); cnt != 2 || st != "warn" {
			t.Fatalf("waiting leases: got (%d, %q), want (2, warn)", cnt, st)
		}
		conflict := []store.AgentLease{
			{WorktreeKey: "w1", State: store.AgentLeaseStateWorking, ConflictSummary: "overlap in inbox.html"},
			{WorktreeKey: "w2", State: store.AgentLeaseStateWaitingHuman},
		}
		if cnt, st := summarizeAgentsNavStateFromLeases(conflict); cnt != 2 || st != "danger" {
			t.Fatalf("conflict leases: got (%d, %q), want (2, danger)", cnt, st)
		}
	})

	t.Run("formatWaitingDuration", func(t *testing.T) {
		now := time.Now().UTC()
		if got := formatWaitingDuration(now.Add(-20*time.Second), now); got != "< 1 мин" {
			t.Fatalf("got %q, want < 1 мин", got)
		}
		if got := formatWaitingDuration(now.Add(-15*time.Minute), now); got != "15 мин" {
			t.Fatalf("got %q, want 15 мин", got)
		}
		if got := formatWaitingDuration(now.Add(-3*time.Hour), now); got != "3 ч" {
			t.Fatalf("got %q, want 3 ч", got)
		}
		if got := formatWaitingDuration(now.Add(-48*time.Hour), now); got != "2 дн" {
			t.Fatalf("got %q, want 2 дн", got)
		}
	})

	t.Run("summarizeAgentsNavStateNoACLOracle", func(t *testing.T) {
		// Working lease with raw WaitingPageID (e.g. closed or restricted page) must not trigger warn without State=waiting_human.
		leases := []store.AgentLease{{WorktreeKey: "w1", State: store.AgentLeaseStateWorking, WaitingPageID: "page-restricted"}}
		if cnt, st := summarizeAgentsNavStateFromLeases(leases); cnt != 1 || st != "working" {
			t.Fatalf("got (%d, %q), want (1, working)", cnt, st)
		}
	})
}

func TestAgentsPageAuthCardsFiltersAndStaleHeartbeat(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Операторский пульт агентов",
		TicketKey:       "SDD-77",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:        task.ID,
		AuthorActorID: "dev-1",
		AuthorKind:    store.TaskMessageAuthorAgent,
		Audience:      store.AudienceTeam,
		Kind:          store.TaskMessageKindStatusNote,
		BodyMarkdown:  "Реализую операторский пульт агентов",
	}, nil); err != nil {
		t.Fatal(err)
	}

	openPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		CreatedByKind:    contracts.ExecutorAgent,
		CreatedByAgent:   "agy",
		CreatedBySession: "sess-ag-1",
		Audience:         store.AudienceTeam,
		Title:            "Подтвердите дизайн /agents",
		BodyMarkdown:     "Нужно подтверждение.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Ок"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/agents-console",
		TaskID:          task.ID,
		RepoName:        "sdd-harness",
		Branch:          "feat/agents-console",
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "sess-ag-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWaitingHuman,
		WaitingPageID:   openPage.ID,
		ActivitySummary: "edit_file internal/api/agents_page.go",
		TaskProgress:    "2/5",
		ConflictSummary: "overlap in styles.css",
	}, 30*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}

	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/spec-work",
		RepoName:        "sdd-harness",
		Branch:          "feat/spec-work",
		ActorID:         "admin-1",
		AgentKind:       "codex",
		SessionID:       "sess-ag-2",
		Phase:           contracts.PhaseSpec,
		State:           store.AgentLeaseStateWorking,
		ActivitySummary: "read_file proposal.md",
	}, 30*time.Minute, false, true); err != nil {
		t.Fatal(err)
	}

	// 1. Неавторизованный GET /agents возвращает минимальную форму входа без утечек.
	resp, err := http.Get(ts.URL + "/agents")
	if err != nil {
		t.Fatal(err)
	}
	unauthRaw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unauth GET /agents status=%d, want 200", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); csp == "" {
		t.Fatalf("expected non-empty Content-Security-Policy")
	}
	unauthHTML := string(unauthRaw)
	for _, want := range []string{`id="login-form"`, "sdd_theme", `for="token-input"`} {
		if !strings.Contains(unauthHTML, want) {
			t.Fatalf("unauth GET /agents missing %q", want)
		}
	}
	for _, forbid := range []string{"data-count=", "data-agents-state=", "data-stream-epoch", "sdd-harness/feat/agents-console", "Реализую операторский пульт агентов", `style="`} {
		if strings.Contains(unauthHTML, forbid) {
			t.Fatalf("unauth GET /agents must not contain %q", forbid)
		}
	}

	dev1Cookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")
	getHTML := func(path string, cookie *http.Cookie) (string, http.Header) {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(cookie)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, r.StatusCode)
		}
		b, _ := io.ReadAll(r.Body)
		return string(b), r.Header
	}

	// 2. Авторизованный GET /agents (filter=all).
	allHTML, hdr := getHTML("/agents", dev1Cookie)
	if cc := hdr.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control: no-store on auth /agents, got %q", cc)
	}
	if csp := hdr.Get("Content-Security-Policy"); csp == "" {
		t.Fatalf("expected CSP on auth /agents")
	}
	for _, want := range []string{
		`id="agents-filter-tabs"`,
		`id="agents-list-wrap"`,
		`hx-target="#agents-list-wrap"`,
		`hx-select="#agents-list-wrap"`,
		`hx-select-oob="#agents-filter-tabs"`,
		`hx-push-url="true"`,
		`Все <span class="tg-tab-count">2</span>`,
		`Ждут ответа <span class="tg-tab-count">1</span>`,
		`В работе <span class="tg-tab-count">1</span>`,
		`Конфликты <span class="tg-tab-count">1</span>`,
		"Developer 1",
		"Агент · agy",
		"Реализация",
		`<progress class="tg-agent-progress-bar" value="2" max="5"`,
		"/t/" + task.ID,
		`data-copy-text="feat/agents-console"`,
		"edit_file internal/api/agents_page.go",
		"Реализую операторский пульт агентов",
		"overlap in styles.css",
		"is-conflict",
		"/p/" + openPage.ID,
		"Ответить &rarr;",
		"Тред задачи",
		`action="/leases/release"`,
		`name="return_to" value="/agents"`,
		"Lead Admin",
		"Агент · codex",
		"Спецификация",
	} {
		if !strings.Contains(allHTML, want) {
			t.Fatalf("GET /agents missing %q", want)
		}
	}
	for _, forbid := range []string{`<details`, `style="`, `(/p)`, `(/t)`} {
		if strings.Contains(allHTML, forbid) {
			t.Fatalf("GET /agents must not contain %q", forbid)
		}
	}

	// 3. Фильтры waiting / working / conflicts.
	waitHTML, _ := getHTML("/agents?filter=waiting", dev1Cookie)
	if !strings.Contains(waitHTML, "Developer 1") || strings.Contains(waitHTML, "Lead Admin") {
		t.Fatalf("filter=waiting must show only waiting agent")
	}
	workHTML, _ := getHTML("/agents?filter=working", dev1Cookie)
	if !strings.Contains(workHTML, "Lead Admin") || strings.Contains(workHTML, "feat/agents-console") {
		t.Fatalf("filter=working must show only working agent")
	}
	confHTML, _ := getHTML("/agents?filter=conflicts", dev1Cookie)
	if !strings.Contains(confHTML, "Developer 1") || strings.Contains(confHTML, "Lead Admin") {
		t.Fatalf("filter=conflicts must show only conflicting agent")
	}
}

func TestAgentsPageACLAndReleaseReturnTo(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Developer 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Приватная задача",
		TicketKey:       "SDD-88",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	restrPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		TaskID:           task.ID,
		CreatedBy:        "dev-1",
		CreatedByKind:    contracts.ExecutorAgent,
		CreatedByAgent:   "agy",
		CreatedBySession: "sess-acl-1",
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Title:            "Приватный запрос",
		BodyMarkdown:     "Только для dev-1 и admin-1.",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "OK"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.PostTaskMessage(ctx, store.TaskMessage{
		TaskID:           task.ID,
		AuthorActorID:    "dev-1",
		AuthorKind:       store.TaskMessageAuthorAgent,
		RecipientActorID: "admin-1",
		Audience:         store.AudienceRestricted,
		Kind:             store.TaskMessageKindStatusNote,
		BodyMarkdown:     "Приватный статус dev-1",
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:   "sdd-harness/feat/private-work",
		TaskID:        task.ID,
		Branch:        "feat/private-work",
		ActorID:       "dev-1",
		AgentKind:     "agy",
		SessionID:     "sess-acl-1",
		Phase:         contracts.PhaseImplement,
		State:         store.AgentLeaseStateWaitingHuman,
		WaitingPageID: restrPage.ID,
	}, 10*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}

	dev1Cookie, dev1CSRF := loginCookieSession(t, ts.URL, "dev1-tok")
	dev2Cookie, _ := loginCookieSession(t, ts.URL, "dev2-tok")

	req2, _ := http.NewRequest(http.MethodGet, ts.URL+"/agents", nil)
	req2.AddCookie(dev2Cookie)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	raw2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	html2 := string(raw2)
	if !strings.Contains(html2, "feat/private-work") {
		t.Fatalf("dev-2 should see lease card on /agents")
	}
	for _, forbid := range []string{"/p/" + restrPage.ID, "Приватный статус dev-1", "Освободить"} {
		if strings.Contains(html2, forbid) {
			t.Fatalf("dev-2 must NOT see %q on /agents", forbid)
		}
	}

	// dev-1 освобождает lease через POST /leases/release с return_to=/agents.
	form := url.Values{}
	form.Set("csrf_token", dev1CSRF)
	form.Set("worktree_key", "sdd-harness/feat/private-work")
	form.Set("return_to", "/agents")
	noRedirectClient := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	reqRel, _ := http.NewRequest(http.MethodPost, ts.URL+"/leases/release", strings.NewReader(form.Encode()))
	reqRel.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqRel.AddCookie(dev1Cookie)
	respRel, err := noRedirectClient.Do(reqRel)
	if err != nil {
		t.Fatal(err)
	}
	respRel.Body.Close()
	if respRel.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /leases/release status=%d, want 303", respRel.StatusCode)
	}
	if loc := respRel.Header.Get("Location"); loc != "/agents" {
		t.Fatalf("POST /leases/release Location=%q, want /agents", loc)
	}
}

type staleHeartbeatRepo struct {
	store.Repository
	overrideKey string
	overrideAt  time.Time
}

func (r *staleHeartbeatRepo) ListAgentLeases(ctx context.Context, filter store.AgentLeaseFilter) ([]store.AgentLease, error) {
	leases, err := r.Repository.ListAgentLeases(ctx, filter)
	if err != nil {
		return nil, err
	}
	for i := range leases {
		if leases[i].WorktreeKey == r.overrideKey {
			leases[i].HeartbeatAt = r.overrideAt
		}
	}
	return leases, nil
}

func TestAgentsPageStaleHeartbeatRender(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	_ = mem.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	if _, err := mem.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "sdd-harness/feat/stale-agent",
		Branch:      "feat/stale-agent",
		ActorID:     "dev-1",
		AgentKind:   "agy",
		SessionID:   "sess-stale-1",
		Phase:       contracts.PhaseImplement,
		State:       store.AgentLeaseStateWorking,
	}, 30*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}

	staleAt := time.Now().UTC().Add(-8 * time.Minute)
	wrapped := &staleHeartbeatRepo{
		Repository:  mem,
		overrideKey: "sdd-harness/feat/stale-agent",
		overrideAt:  staleAt,
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: wrapped, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	dev1Cookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/agents", nil)
	req.AddCookie(dev1Cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	html := string(raw)
	for _, want := range []string{
		"is-stale",
		`title="` + staleAt.UTC().Format("15:04:05 UTC") + `"`,
		"нет сигнала &gt; 5 мин",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("GET /agents stale heartbeat missing %q", want)
		}
	}
}

func TestNavAgentsIndicatorStatePriority(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Lead Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("admin-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	dev1Cookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")
	getInbox := func() string {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/inbox", nil)
		req.AddCookie(dev1Cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}

	// Step 1: 0 active agents -> no data-count and no data-agents-state on #tg-nav-agents.
	h1 := getInbox()
	if !strings.Contains(h1, `<a id="tg-nav-agents" href="/agents">Агенты</a>`) {
		t.Fatalf("step 1: expected clean #tg-nav-agents without data-count/data-agents-state")
	}

	// Step 2: 1 working agent -> data-count="1" data-agents-state="working".
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "sdd-harness/wt-1",
		ActorID:     "dev-1",
		AgentKind:   "agy",
		SessionID:   "s1",
		Phase:       contracts.PhaseImplement,
		State:       store.AgentLeaseStateWorking,
	}, 10*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}
	h2 := getInbox()
	if !strings.Contains(h2, `<a id="tg-nav-agents" href="/agents" data-count="1" data-agents-state="working">Агенты</a>`) {
		t.Fatalf("step 2: expected working state on #tg-nav-agents")
	}

	// Step 3: add waiting_human agent -> data-count="2" data-agents-state="warn".
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "sdd-harness/wt-2",
		ActorID:     "admin-1",
		AgentKind:   "codex",
		SessionID:   "s2",
		Phase:       contracts.PhaseSpec,
		State:       store.AgentLeaseStateWaitingHuman,
	}, 10*time.Minute, false, true); err != nil {
		t.Fatal(err)
	}
	h3 := getInbox()
	if !strings.Contains(h3, `<a id="tg-nav-agents" href="/agents" data-count="2" data-agents-state="warn">Агенты</a>`) {
		t.Fatalf("step 3: expected warn state on #tg-nav-agents")
	}

	// Step 4: add conflict_summary -> data-count="2" data-agents-state="danger".
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/wt-1",
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "s1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWorking,
		ConflictSummary: "overlap in inbox.html",
	}, 10*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}
	h4 := getInbox()
	if !strings.Contains(h4, `<a id="tg-nav-agents" href="/agents" data-count="2" data-agents-state="danger">Агенты</a>`) {
		t.Fatalf("step 4: expected danger state on #tg-nav-agents")
	}
}

func TestAgentsNavigationAssetsAndSSESoftRefresh(t *testing.T) {
	for _, want := range []string{
		`a: "/agents"`,
		`title: "Агенты"`,
		`href: "/agents"`,
		`"/agents": "#agents-list-wrap"`,
		`case "agent_lease.updated":`,
		`case "action_page.created":`,
		`case "action_page.responded":`,
		`silent: true`,
		`"tg-nav-agents"`,
		`"data-agents-state"`,
		`getElementById("agents-filter-tabs")`,
		`document.importNode`,
		`replaceChildren`,
	} {
		if !strings.Contains(uiEnhanceJS, want) {
			t.Fatalf("ui_enhance.js missing %q", want)
		}
	}
	if strings.Contains(uiEnhanceJS, "innerHTML") {
		t.Fatalf("ui_enhance.js must not use innerHTML")
	}

	footer := hubUIFooterHTML()
	if !strings.Contains(footer, `<span class="tg-kbd">a</span>`) {
		t.Fatalf("hubUIFooterHTML missing shortcut key 'a'")
	}

	for _, cssRule := range []string{
		`#tg-nav-agents[data-agents-state="working"]`,
		`#tg-nav-agents[data-agents-state="warn"]`,
		`#tg-nav-agents[data-agents-state="danger"]`,
		`.tg-agent-card`,
		`.tg-agent-progress-bar`,
		`.tg-inbox-zone`,
		`.tg-mail-item.tg-mail-item-muted`,
	} {
		if !strings.Contains(telegraphBaseCSS, cssRule) {
			t.Fatalf("styles.css missing %q", cssRule)
		}
	}
	if strings.Contains(telegraphBaseCSS, "var(--warn)") {
		t.Fatalf("styles.css must not reference undefined var(--warn); use var(--warn-dot) or var(--warn-text)")
	}
}

func TestAgentsPageEmptyStatesFilterFallbackAndReleaseReturnToEdgeCases(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	dev1Cookie, dev1CSRF := loginCookieSession(t, ts.URL, "dev1-tok")
	getAgents := func(path string) string {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(dev1Cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, resp.StatusCode)
		}
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}

	// (a) 0 active agents -> empty state on /agents and clean #tg-nav-agents without data-count / data-agents-state.
	emptyHTML := getAgents("/agents")
	if !strings.Contains(emptyHTML, "Сейчас нет активных агентов") {
		t.Fatalf("expected empty state title when 0 active agents")
	}
	if !strings.Contains(emptyHTML, `<a id="tg-nav-agents" href="/agents" class="active">Агенты</a>`) {
		t.Fatalf("expected #tg-nav-agents without data-count/data-agents-state when 0 active agents")
	}

	// Add 1 working lease without conflicts.
	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "sdd-harness/feat/clean-wt",
		Branch:      "feat/clean-wt",
		ActorID:     "dev-1",
		AgentKind:   "agy",
		SessionID:   "sess-clean-1",
		Phase:       contracts.PhaseImplement,
		State:       store.AgentLeaseStateWorking,
	}, 10*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}

	// (b) Unknown filter (?filter=foo) safely falls back to all; empty ?filter=conflicts shows conflict-free empty state.
	fooHTML := getAgents("/agents?filter=foo")
	if !strings.Contains(fooHTML, "feat/clean-wt") {
		t.Fatalf("?filter=foo should fall back to all and show active lease")
	}
	emptyConfHTML := getAgents("/agents?filter=conflicts")
	if !strings.Contains(emptyConfHTML, "Конфликтов файлов не обнаружено") || strings.Contains(emptyConfHTML, "feat/clean-wt") {
		t.Fatalf("?filter=conflicts with no conflicts should render empty state")
	}

	// (c) POST /leases/release with return_to=/agents?filter=waiting preserves filter; invalid external URL falls back to /inbox.
	noRedirectClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	postRelease := func(worktreeKey, returnTo string) string {
		form := url.Values{}
		form.Set("csrf_token", dev1CSRF)
		form.Set("worktree_key", worktreeKey)
		form.Set("return_to", returnTo)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/leases/release", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(dev1Cookie)
		resp, err := noRedirectClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("POST /leases/release return_to=%q status=%d, want 303", returnTo, resp.StatusCode)
		}
		return resp.Header.Get("Location")
	}

	if loc := postRelease("sdd-harness/feat/clean-wt", "/agents?filter=waiting"); loc != "/agents?filter=waiting" {
		t.Fatalf("return_to=/agents?filter=waiting -> Location=%q, want /agents?filter=waiting", loc)
	}

	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey: "sdd-harness/feat/evil-return",
		Branch:      "feat/evil-return",
		ActorID:     "dev-1",
		AgentKind:   "agy",
		SessionID:   "sess-clean-2",
		Phase:       contracts.PhaseImplement,
		State:       store.AgentLeaseStateWorking,
	}, 10*time.Minute, false, false); err != nil {
		t.Fatal(err)
	}
	if loc := postRelease("sdd-harness/feat/evil-return", "https://evil.com"); loc != "/inbox" {
		t.Fatalf("return_to=https://evil.com -> Location=%q, want /inbox", loc)
	}
}

func TestAgentsCardRedesignHierarchyCopyAndFooterACL(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()

	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Developer 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev1-tok"), Active: true})
	_ = repo.UpsertActor(ctx, store.Actor{ID: "dev-2", Name: "Developer 2", Role: contracts.RoleMember, TokenHash: store.HashToken("dev2-tok"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		Title:           "Исправление ReferenceError (`fix-cmdk-open-reference-error`)",
		TicketKey:       "SDD-139",
		CreatedBy:       "dev-1",
		AssigneeActorID: "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := repo.AcquireOrHeartbeatAgentLease(ctx, store.AgentLease{
		WorktreeKey:     "sdd-harness/feat/fix-cmdk-open-reference-error",
		RepoName:        "sdd-harness",
		Branch:          "feat/fix-cmdk-open-reference-error",
		ActorID:         "dev-1",
		AgentKind:       "agy",
		SessionID:       "sess-redesign-1",
		Phase:           contracts.PhaseImplement,
		State:           store.AgentLeaseStateWorking,
		TaskID:          task.ID,
		TaskProgress:    "2/3",
		ActivitySummary: "ctx agent task done (2/3)",
	}, 15*time.Minute, false, true); err != nil {
		t.Fatal(err)
	}

	dev1Cookie, _ := loginCookieSession(t, ts.URL, "dev1-tok")
	dev2Cookie, _ := loginCookieSession(t, ts.URL, "dev2-tok")

	getBody := func(path string, cookie *http.Cookie) string {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", path, resp.StatusCode)
		}
		raw, _ := io.ReadAll(resp.Body)
		return string(raw)
	}

	// Scenario 1 & 2 & 3 (owner view): clean task title, unified ucard header/body/footer, state pill, technical tray, ghost-danger release.
	ownerHTML := getBody("/agents", dev1Cookie)
	for _, want := range []string{
		`class="tg-ucard-head"`,
		`class="tg-state-pill accent"`,
		`class="tg-agent-task-title"`,
		`Исправление ReferenceError (fix-cmdk-open-reference-error)`,
		`<progress class="tg-agent-progress-bar" value="2" max="3"`,
		`class="tg-agent-row-meta"`,
		`class="tg-agent-branch-code"`,
		`class="tg-btn secondary tg-btn-xs tg-agent-copy-btn"`,
		`title="Копировать worktree_key"`,
		`class="tg-ucard-foot"`,
		`class="tg-ucard-foot-meta"`,
		`class="tg-ucard-foot-actions"`,
		`class="tg-ucard-action-danger"`,
		`Тред задачи`,
		`tg-btn-ghost-danger`,
		`Освободить`,
	} {
		if !strings.Contains(ownerHTML, want) {
			t.Fatalf("owner GET /agents missing %q", want)
		}
	}
	for _, forbid := range []string{"`fix-cmdk-open-reference-error`", `style="`} {
		if strings.Contains(ownerHTML, forbid) {
			t.Fatalf("owner GET /agents must not contain %q", forbid)
		}
	}

	// Scenario 2 (CSS): buttons use inline-flex with explicit icon gap, no directional border-left stripes.
	cssBody := getBody(uiAssets.styles.path, nil)
	if !strings.Contains(cssBody, "display: inline-flex;") || !strings.Contains(cssBody, "gap: 6px;") {
		t.Fatalf("styles.css missing inline-flex or icon gap on .tg-btn")
	}

	// Scenario 3 (non-owner ACL): primary navigation stays visible, danger release button is omitted.
	otherHTML := getBody("/agents", dev2Cookie)
	if !strings.Contains(otherHTML, `class="tg-ucard-foot-actions"`) || !strings.Contains(otherHTML, "Тред задачи") {
		t.Fatalf("non-owner GET /agents missing footer navigation")
	}
	if strings.Contains(otherHTML, `class="tg-ucard-action-danger"`) || strings.Contains(otherHTML, "Освободить") {
		t.Fatalf("non-owner GET /agents must not render release button")
	}
}
