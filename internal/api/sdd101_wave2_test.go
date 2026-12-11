package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func wave2NoRedirectClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func doReq(t *testing.T, client *http.Client, method, rawURL, token string, cookies ...*http.Cookie) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, rawURL, nil)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, rawURL, err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, rawURL, err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, string(raw)
}

func assertStrictSSRHeadersAndNoInlineStyle(t *testing.T, resp *http.Response, body string) {
	t.Helper()
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); csp == "" {
		t.Fatalf("missing Content-Security-Policy header")
	}
	if strings.Contains(body, `style="`) || strings.Contains(body, `style='`) {
		t.Fatalf("response HTML must not contain inline style attributes")
	}
}

func assertNoCtxRepoSetCookie(t *testing.T, resp *http.Response) {
	t.Helper()
	for _, c := range resp.Cookies() {
		if c.Name == RepoCookieName {
			t.Fatalf("unexpected Set-Cookie for %s: %+v", RepoCookieName, c)
		}
	}
}

func seedWave2BaseFixture(t *testing.T) (*httptest.Server, *store.MemoryStore) {
	t.Helper()
	ts, repo := setupWebAPITestServer(t, nil)
	ctx := context.Background()

	for _, r := range []store.RepositoryRecord{
		{RepoID: "payments/ledger", ProjectID: "payments", RepoSlug: "ledger", DisplayName: "Payments Ledger", Stack: "go", Kind: "service", DefaultBranch: "main"},
		{RepoID: "payments/billing", ProjectID: "payments", RepoSlug: "billing", DisplayName: "Payments Billing", Stack: "go", Kind: "service", DefaultBranch: "main"},
		{RepoID: "core/gateway", ProjectID: "core", RepoSlug: "gateway", DisplayName: "Core Gateway", Stack: "go", Kind: "service", DefaultBranch: "main"},
	} {
		if _, err := repo.UpsertRepository(ctx, r); err != nil {
			t.Fatalf("upsert repo %s: %v", r.RepoID, err)
		}
	}
	return ts, repo
}

func TestSDD101Wave2_ProjectsDirectoryAndProjectRoutes(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	if _, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey: "payments",
		TicketKey:  "SDD-25",
		Title:      "Payments Task",
		CreatedBy:  "admin",
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, _, err := repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout API", "", store.HashBytes([]byte("v1")), "contract"); err != nil {
		t.Fatalf("UpsertSpecForRepo: %v", err)
	}

	client := wave2NoRedirectClient()

	// /projects lists both projects independent of ctx_repo cookie.
	resp, body := doReq(t, client, http.MethodGet, ts.URL+"/projects", "tok-dev", &http.Cookie{Name: RepoCookieName, Value: "core/gateway"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /projects status = %d, want 200", resp.StatusCode)
	}
	assertStrictSSRHeadersAndNoInlineStyle(t, resp, body)
	assertNoCtxRepoSetCookie(t, resp)
	for _, want := range []string{`href="/payments"`, `href="/core"`, `href="/payments/ledger"`, `href="/core/gateway"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("GET /projects missing %q", want)
		}
	}

	// Project overview + all project-scoped sub-routes.
	projectRoutes := []string{
		"/payments",
		"/payments/tasks",
		"/payments/architecture",
		"/payments/specs",
		"/payments/adrs",
		"/payments/proposals",
		"/payments/agents",
		"/payments/events",
		"/payments/timeline",
	}
	for _, p := range projectRoutes {
		r, b := doReq(t, client, http.MethodGet, ts.URL+p, "tok-dev", &http.Cookie{Name: RepoCookieName, Value: "core/gateway"})
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", p, r.StatusCode)
		}
		assertStrictSSRHeadersAndNoInlineStyle(t, r, b)
		assertNoCtxRepoSetCookie(t, r)
	}

	// Repo overview + all repo-scoped list routes.
	repoRoutes := []string{
		"/payments/ledger",
		"/payments/ledger/architecture",
		"/payments/ledger/specs",
		"/payments/ledger/adrs",
		"/payments/ledger/tasks",
		"/payments/ledger/proposals",
		"/payments/ledger/agents",
		"/payments/ledger/events",
	}
	for _, p := range repoRoutes {
		r, b := doReq(t, client, http.MethodGet, ts.URL+p, "tok-dev", &http.Cookie{Name: RepoCookieName, Value: "core/gateway"})
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", p, r.StatusCode)
		}
		assertStrictSSRHeadersAndNoInlineStyle(t, r, b)
		assertNoCtxRepoSetCookie(t, r)
	}
}

func TestSDD101Wave2_TicketKeyAndUUIDCanonicalization(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey: "payments",
		TicketKey:  "SDD-25",
		Title:      "Canonical Ticket Task",
		CreatedBy:  "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	client := wave2NoRedirectClient()
	snap := strings.Repeat("a", 64)

	cases := []struct {
		path    string
		wantLoc string
	}{
		{"/payments/tasks/sdd-25?view=docs", "/payments/tasks/SDD-25?view=docs"},
		{"/payments/tasks/" + task.ID, "/payments/tasks/SDD-25"},
		{"/payments/reviews/sdd-25?snapshot=" + snap, "/payments/reviews/SDD-25?snapshot=" + snap},
		{"/payments/reviews/" + task.ID + "?snapshot=" + snap, "/payments/reviews/SDD-25?snapshot=" + snap},
	}
	for _, tc := range cases {
		resp, _ := doReq(t, client, http.MethodGet, ts.URL+tc.path, "tok-dev")
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("GET %s status = %d, want 302", tc.path, resp.StatusCode)
		}
		if got := resp.Header.Get("Location"); got != tc.wantLoc {
			t.Fatalf("GET %s Location = %q, want %q", tc.path, got, tc.wantLoc)
		}
		assertNoCtxRepoSetCookie(t, resp)
	}

	// Canonical task URL renders 200 OK.
	resp, body := doReq(t, client, http.MethodGet, ts.URL+"/payments/tasks/SDD-25", "tok-dev")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /payments/tasks/SDD-25 status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(body, "Canonical Ticket Task") {
		t.Fatalf("expected task title in canonical task page")
	}
}

func TestSDD101Wave2_SharedMultiRepoTaskUnifiedURL(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey:    "payments",
		PrimaryRepoID: "payments/ledger",
		TicketKey:     "SDD-88",
		Title:         "Shared Ledger and Billing Task",
		CreatedBy:     "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := repo.SetTaskRepositories(ctx, task.ID, []store.TaskRepositoryLink{
		{TaskID: task.ID, RepoID: "payments/ledger", Role: "primary"},
		{TaskID: task.ID, RepoID: "payments/billing", Role: "affected"},
	}); err != nil {
		t.Fatalf("SetTaskRepositories: %v", err)
	}

	client := wave2NoRedirectClient()
	for _, listPath := range []string{"/payments/ledger/tasks", "/payments/billing/tasks"} {
		resp, body := doReq(t, client, http.MethodGet, ts.URL+listPath, "tok-dev")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", listPath, resp.StatusCode)
		}
		if !strings.Contains(body, `href="/payments/tasks/SDD-88"`) {
			t.Fatalf("GET %s missing unified project task link /payments/tasks/SDD-88", listPath)
		}
	}

	resp, body := doReq(t, client, http.MethodGet, ts.URL+"/payments/tasks/SDD-88", "tok-dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Shared Ledger and Billing Task") {
		t.Fatalf("GET /payments/tasks/SDD-88 status=%d, expected task thread", resp.StatusCode)
	}
}

func TestSDD101Wave2_SameSlugAcrossReposDistinctURLs(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	mA, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "ledger-checkout",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Ledger Checkout Spec",
		BodyText:    "Content from Ledger repository",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial A: %v", err)
	}
	mB, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "billing-checkout",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Billing Checkout Spec",
		BodyText:    "Content from Billing repository",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial B: %v", err)
	}
	if _, _, err := repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Ledger Checkout Spec", mA.ID, store.HashBytes([]byte(mA.BodyText)), "contract"); err != nil {
		t.Fatalf("UpsertSpecForRepo A: %v", err)
	}
	if _, _, err := repo.UpsertSpecForRepo(ctx, "payments/billing", "checkout-api", "Billing Checkout Spec", mB.ID, store.HashBytes([]byte(mB.BodyText)), "contract"); err != nil {
		t.Fatalf("UpsertSpecForRepo B: %v", err)
	}

	client := wave2NoRedirectClient()
	rA, bA := doReq(t, client, http.MethodGet, ts.URL+"/payments/ledger/specs/checkout-api", "tok-dev")
	if rA.StatusCode != http.StatusOK || !strings.Contains(bA, "Content from Ledger repository") || !strings.Contains(bA, "payments/ledger") {
		t.Fatalf("ledger spec status=%d missing expected content/badge", rA.StatusCode)
	}
	rB, bB := doReq(t, client, http.MethodGet, ts.URL+"/payments/billing/specs/checkout-api", "tok-dev")
	if rB.StatusCode != http.StatusOK || !strings.Contains(bB, "Content from Billing repository") || !strings.Contains(bB, "payments/billing") {
		t.Fatalf("billing spec status=%d missing expected content/badge", rB.StatusCode)
	}
}

func TestSDD101Wave2_GlobalSpecAndRevisionDirectRender(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	m1, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "global-rules",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Platform Rules",
		BodyText:    "Global Rules V1 Snapshot",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial v1: %v", err)
	}
	if _, _, err := repo.UpsertSpec(ctx, "platform-rules", "Platform Rules", m1.ID, store.HashBytes([]byte(m1.BodyText))); err != nil {
		t.Fatalf("UpsertSpec v1: %v", err)
	}
	m2, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "global-rules",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Platform Rules",
		BodyText:    "Global Rules V2 Head",
	})
	if err != nil {
		t.Fatalf("UpsertMaterial v2: %v", err)
	}
	if _, _, err := repo.UpsertSpec(ctx, "platform-rules", "Platform Rules", m2.ID, store.HashBytes([]byte(m2.BodyText))); err != nil {
		t.Fatalf("UpsertSpec v2: %v", err)
	}

	client := wave2NoRedirectClient()
	respHead, bodyHead := doReq(t, client, http.MethodGet, ts.URL+"/specs/platform-rules", "tok-dev")
	if respHead.StatusCode != http.StatusOK || !strings.Contains(bodyHead, "Global Rules V2 Head") {
		t.Fatalf("GET /specs/platform-rules status=%d missing V2 head", respHead.StatusCode)
	}
	respRev, bodyRev := doReq(t, client, http.MethodGet, ts.URL+"/specs/platform-rules/revisions/1", "tok-dev")
	if respRev.StatusCode != http.StatusOK {
		t.Fatalf("GET /specs/platform-rules/revisions/1 status=%d, want 200", respRev.StatusCode)
	}
	if !strings.Contains(bodyRev, "Global Rules V1 Snapshot") || strings.Contains(bodyRev, "Global Rules V2 Head") {
		t.Fatalf("revision 1 did not render immutable V1 snapshot")
	}
	if !strings.Contains(bodyRev, `data-spec-revision-banner="true"`) || !strings.Contains(bodyRev, `href="/specs/platform-rules"`) {
		t.Fatalf("global revision 1 missing immutable banner or latest link")
	}
}

func TestSDD101Wave2_ReservedSegmentsDoNotHijackSystemRoutes(t *testing.T) {
	ts, _ := seedWave2BaseFixture(t)
	client := wave2NoRedirectClient()

	// /api/tasks -> 404 JSON (L1 reserved "api").
	respAPI, bodyAPI := doReq(t, client, http.MethodGet, ts.URL+"/api/tasks", "tok-dev")
	if respAPI.StatusCode != http.StatusNotFound || !strings.Contains(respAPI.Header.Get("Content-Type"), "json") {
		t.Fatalf("GET /api/tasks status=%d ct=%q body=%q, want 404 JSON", respAPI.StatusCode, respAPI.Header.Get("Content-Type"), bodyAPI)
	}

	for _, bad := range []string{
		"/inbox/tasks",
		"/payments/tasks/specs",
		"/payments/overview",
		"/BadCase/tasks",
		"/install.sh",
		"/downloads/ctx",
	} {
		r, _ := doReq(t, client, http.MethodGet, ts.URL+bad, "tok-dev")
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s status=%d, want 404", bad, r.StatusCode)
		}
	}

	// System routes remain intact.
	rHealth, _ := doReq(t, client, http.MethodGet, ts.URL+"/health", "")
	if rHealth.StatusCode != http.StatusOK {
		t.Fatalf("GET /health status=%d, want 200", rHealth.StatusCode)
	}
	rInbox, _ := doReq(t, client, http.MethodGet, ts.URL+"/inbox", "tok-dev")
	if rInbox.StatusCode != http.StatusOK {
		t.Fatalf("GET /inbox status=%d, want 200", rInbox.StatusCode)
	}
}

func TestSDD101Wave2_UnknownProjectRepoAndCrossProject404(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	payTask, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey: "payments",
		TicketKey:  "SDD-25",
		Title:      "Payments Only Task",
		CreatedBy:  "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	client := wave2NoRedirectClient()
	for _, p := range []string{
		"/unknown",
		"/unknown/repo/specs/x",
		"/payments/missing-repo/specs/x",
		"/core/tasks/SDD-25",
		"/core/tasks/" + payTask.ID,
		"/core/reviews/SDD-25",
	} {
		r, _ := doReq(t, client, http.MethodGet, ts.URL+p, "tok-dev")
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s status=%d, want 404", p, r.StatusCode)
		}
	}
}

func TestSDD101Wave2_SpecRevisionImmutableViewer(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	m1, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "checkout-spec",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Checkout API",
		BodyText:    "Snapshot V1 content",
	})
	sp, _, err := repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout API", m1.ID, store.HashBytes([]byte(m1.BodyText)), "contract")
	if err != nil {
		t.Fatalf("UpsertSpec v1: %v", err)
	}
	m2, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "checkout-spec",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Checkout API",
		BodyText:    "Snapshot V2 content",
	})
	if _, _, err := repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout API", m2.ID, store.HashBytes([]byte(m2.BodyText)), "contract"); err != nil {
		t.Fatalf("UpsertSpec v2: %v", err)
	}
	m3, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "checkout-spec",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Checkout API",
		BodyText:    "Head V3 content",
	})
	if _, _, err := repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout API", m3.ID, store.HashBytes([]byte(m3.BodyText)), "contract"); err != nil {
		t.Fatalf("UpsertSpec v3: %v", err)
	}

	// Authenticate via browser cookie session so CanOpenDecision would be true on head draft,
	// verifying it is disabled on historical revision 2.
	loginResp, err := http.Post(ts.URL+"/api/v1/auth/session", "application/json", bytes.NewBufferString(`{"token":"tok-dev"}`))
	if err != nil || loginResp.StatusCode != http.StatusOK {
		t.Fatalf("login failed: %v", err)
	}
	var sessCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == SessionCookieName {
			sessCookie = c
		}
	}
	_ = loginResp.Body.Close()

	client := wave2NoRedirectClient()
	resp, body := doReq(t, client, http.MethodGet, ts.URL+"/payments/ledger/specs/checkout-api/revisions/2", "", sessCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET revision 2 status=%d, want 200", resp.StatusCode)
	}
	assertStrictSSRHeadersAndNoInlineStyle(t, resp, body)
	if !strings.Contains(body, "Snapshot V2 content") || strings.Contains(body, "Head V3 content") {
		t.Fatalf("expected immutable V2 snapshot without V3 head content")
	}
	for _, want := range []string{
		`data-spec-repo-badge="true"`,
		"payments/ledger",
		`data-spec-revision-badge="true"`,
		"revisions/2",
		sp.ID,
		`data-spec-revision-banner="true"`,
		`data-spec-latest-link="true"`,
		`href="/payments/ledger/specs/checkout-api"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("revision 2 HTML missing %q", want)
		}
	}
	if strings.Contains(body, "/open-decision") {
		t.Fatalf("historical revision 2 must not render open-decision mutation form")
	}
}

func TestSDD101Wave2_SpecRevisionInvalidAndRevoked404(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	mActive, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "checkout-spec",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Checkout API",
		BodyText:    "V1 body",
	})
	if _, _, err := repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout API", mActive.ID, store.HashBytes([]byte(mActive.BodyText)), "contract"); err != nil {
		t.Fatalf("UpsertSpec active: %v", err)
	}
	mRevoked, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "revoked-spec",
		Zone:        contracts.ZoneConfirmed,
		Title:       "Revoked Spec",
		BodyText:    "Secret revoked body",
	})
	if _, _, err := repo.UpsertSpecForRepo(ctx, "payments/ledger", "revoked-spec", "Revoked Spec", mRevoked.ID, store.HashBytes([]byte(mRevoked.BodyText)), "contract"); err != nil {
		t.Fatalf("UpsertSpec revoked: %v", err)
	}
	if err := repo.RevokeMaterial(ctx, mRevoked.ID); err != nil {
		t.Fatalf("RevokeMaterial: %v", err)
	}

	client := wave2NoRedirectClient()
	for _, p := range []string{
		"/payments/ledger/specs/checkout-api/revisions/0",
		"/payments/ledger/specs/checkout-api/revisions/-1",
		"/payments/ledger/specs/checkout-api/revisions/abc",
	} {
		r, _ := doReq(t, client, http.MethodGet, ts.URL+p, "tok-dev")
		if r.StatusCode != http.StatusBadRequest {
			t.Fatalf("GET %s status=%d, want 400", p, r.StatusCode)
		}
	}
	for _, p := range []string{
		"/payments/ledger/specs/checkout-api/revisions/99",
		"/payments/ledger/specs/revoked-spec/revisions/1",
		"/payments/ledger/specs/revoked-spec",
	} {
		r, _ := doReq(t, client, http.MethodGet, ts.URL+p, "tok-dev")
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s status=%d, want 404", p, r.StatusCode)
		}
	}
}

func TestSDD101Wave2_SDD25DirectLinkCookieIsolation(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	m1, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "sdd25", Zone: contracts.ZoneConfirmed, Title: "SDD-25 Spec", BodyText: "Rev 1"})
	sp, _, _ := repo.UpsertSpecForRepo(ctx, "payments/ledger", "sdd-25-spec", "SDD-25 Spec", m1.ID, store.HashBytes([]byte("Rev 1")), "contract")
	m2, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "sdd25", Zone: contracts.ZoneConfirmed, Title: "SDD-25 Spec", BodyText: "Rev 2 Pinned Content"})
	_, _, _ = repo.UpsertSpecForRepo(ctx, "payments/ledger", "sdd-25-spec", "SDD-25 Spec", m2.ID, store.HashBytes([]byte("Rev 2 Pinned Content")), "contract")

	client := wave2NoRedirectClient()
	conflictingCookie := &http.Cookie{Name: RepoCookieName, Value: "core/gateway"}
	resp, body := doReq(t, client, http.MethodGet, ts.URL+"/payments/ledger/specs/sdd-25-spec/revisions/2", "tok-dev", conflictingCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", resp.StatusCode)
	}
	assertNoCtxRepoSetCookie(t, resp)
	for _, want := range []string{sp.ID, "payments/ledger", "revisions/2", "Rev 2 Pinned Content"} {
		if !strings.Contains(body, want) {
			t.Fatalf("SDD-25 direct link missing %q", want)
		}
	}
}

func TestSDD101Wave2_CleanSessionInPlaceLoginReload(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	m1, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "sdd25-clean", Zone: contracts.ZoneConfirmed, Title: "SDD-25 Clean", BodyText: "Rev 1"})
	sp, _, _ := repo.UpsertSpecForRepo(ctx, "payments/ledger", "sdd-25-spec", "SDD-25 Clean", m1.ID, store.HashBytes([]byte("Rev 1")), "contract")
	m2, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "sdd25-clean", Zone: contracts.ZoneConfirmed, Title: "SDD-25 Clean", BodyText: "Rev 2 Clean Session Content"})
	_, _, _ = repo.UpsertSpecForRepo(ctx, "payments/ledger", "sdd-25-spec", "SDD-25 Clean", m2.ID, store.HashBytes([]byte("Rev 2 Clean Session Content")), "contract")

	client := wave2NoRedirectClient()
	directPath := "/payments/ledger/specs/sdd-25-spec/revisions/2"

	// 1. Clean unauthenticated session receives in-place login page (no redirect to /inbox, no spec content leaked).
	unauthResp, unauthBody := doReq(t, client, http.MethodGet, ts.URL+directPath, "")
	if unauthResp.StatusCode != http.StatusOK {
		t.Fatalf("unauthenticated direct link status=%d, want 200 in-place login", unauthResp.StatusCode)
	}
	if !strings.Contains(unauthBody, `id="login-form"`) || !strings.Contains(unauthBody, "window.location.reload()") {
		t.Fatalf("expected in-place login form with window.location.reload()")
	}
	if strings.Contains(unauthBody, "Rev 2 Clean Session Content") {
		t.Fatalf("unauthenticated response must never leak spec content")
	}
	assertNoCtxRepoSetCookie(t, unauthResp)

	// 2. Authenticate via POST /api/v1/auth/session, then reload exact same direct URL.
	loginResp, err := http.Post(ts.URL+"/api/v1/auth/session", "application/json", bytes.NewBufferString(`{"token":"tok-dev"}`))
	if err != nil || loginResp.StatusCode != http.StatusOK {
		t.Fatalf("login failed: %v", err)
	}
	var sessCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == SessionCookieName {
			sessCookie = c
		}
	}
	_ = loginResp.Body.Close()

	authResp, authBody := doReq(t, client, http.MethodGet, ts.URL+directPath, "", sessCookie)
	if authResp.StatusCode != http.StatusOK {
		t.Fatalf("post-login reload status=%d, want 200", authResp.StatusCode)
	}
	assertNoCtxRepoSetCookie(t, authResp)
	for _, want := range []string{sp.ID, "payments/ledger", "revisions/2", "Rev 2 Clean Session Content"} {
		if !strings.Contains(authBody, want) {
			t.Fatalf("post-login direct page missing %q", want)
		}
	}
}

func TestSDD101Wave2_LegacyDirectLinksIgnoreCookie(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	m, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "billing-api", Zone: contracts.ZoneConfirmed, Title: "Billing API", BodyText: "Billing body"})
	_, _, _ = repo.UpsertSpecForRepo(ctx, "payments/ledger", "billing-api", "Billing API", m.ID, store.HashBytes([]byte("Billing body")), "contract")

	client := wave2NoRedirectClient()
	resp, _ := doReq(t, client, http.MethodGet, ts.URL+"/specs/billing-api", "tok-dev", &http.Cookie{Name: RepoCookieName, Value: "core/gateway"})
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("GET /specs/billing-api status=%d, want 302", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); got != "/payments/ledger/specs/billing-api" {
		t.Fatalf("Location = %q, want /payments/ledger/specs/billing-api", got)
	}
	assertNoCtxRepoSetCookie(t, resp)
}

func TestSDD101Wave2_LegacyFlatRoutes302AndQueryPreservation(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey:    "payments",
		PrimaryRepoID: "payments/ledger",
		TicketKey:     "SDD-25",
		Title:         "Task 25",
		CreatedBy:     "admin",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	m1, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "checkout-api", Zone: contracts.ZoneConfirmed, Title: "Checkout", BodyText: "Rev 1"})
	sp, _, _ := repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout", m1.ID, store.HashBytes([]byte("Rev 1")), "contract")
	m2, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "checkout-api", Zone: contracts.ZoneConfirmed, Title: "Checkout", BodyText: "Rev 2"})
	_, _, _ = repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout", m2.ID, store.HashBytes([]byte("Rev 2")), "contract")

	platADR, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:     "payments",
		Scope:         contracts.ADRScopePlatform,
		SourcePath:    "docs/adr/0001-plat.md",
		Title:         "Platform ADR",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "# Platform ADR",
		CurrentSHA256: "sha-plat",
	})
	if err != nil {
		t.Fatalf("UpsertADR platform: %v", err)
	}
	svcADR, _, err := repo.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:     "payments",
		Scope:         contracts.ADRScopeService,
		RepoName:      "payments/ledger",
		SourcePath:    "docs/adr/0002-svc.md",
		Title:         "Service ADR",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "# Service ADR",
		CurrentSHA256: "sha-svc",
	})
	if err != nil {
		t.Fatalf("UpsertADR service: %v", err)
	}
	prop, err := repo.CreateProposalForRepo(ctx, "payments/ledger", sp.ID, "dev-1", contracts.ProposalNote, "Prop 1", "Body", task.ID)
	if err != nil {
		t.Fatalf("CreateProposalForRepo: %v", err)
	}
	page, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		Kind:         store.ActionPageKindQuestion,
		TaskID:       task.ID,
		Title:        "Question Page",
		BodyMarkdown: "Please answer",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Approve"}},
		CreatedBy:    "admin",
		Audience:     store.AudienceTeam,
		Status:       store.ActionPageStatusOpen,
	})
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}

	snap := strings.Repeat("b", 64)
	client := wave2NoRedirectClient()
	cases := []struct {
		path    string
		wantLoc string
	}{
		{"/tasks/" + task.ID + "?view=docs", "/payments/tasks/SDD-25?view=docs"},
		{"/tasks/sdd-25", "/payments/tasks/SDD-25"},
		{"/specs/" + sp.ID, "/payments/ledger/specs/checkout-api"},
		{"/specs/checkout-api?repo=payments/ledger", "/payments/ledger/specs/checkout-api"},
		{"/specs/checkout-api/revisions/2", "/payments/ledger/specs/checkout-api/revisions/2"},
		{"/adrs/" + platADR.ID, "/payments/adrs/" + platADR.ID},
		{"/adrs/" + svcADR.ID, "/payments/ledger/adrs/" + svcADR.ID},
		{"/proposals/" + prop.ID, "/payments/proposals/" + prop.ID},
		{"/pages/" + page.ID + "?return_to=/inbox", "/payments/pages/" + page.ID + "?return_to=%2Finbox"},
		{"/reviews/" + task.ID + "?snapshot=" + snap, "/payments/reviews/SDD-25?snapshot=" + snap},
		{"/review/" + task.ID + "?snapshot=" + snap, "/payments/reviews/SDD-25?snapshot=" + snap},
	}

	for _, tc := range cases {
		resp, _ := doReq(t, client, http.MethodGet, ts.URL+tc.path, "tok-dev")
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("GET %s status=%d, want 302", tc.path, resp.StatusCode)
		}
		if got := resp.Header.Get("Location"); got != tc.wantLoc {
			t.Fatalf("GET %s Location = %q, want %q", tc.path, got, tc.wantLoc)
		}
		if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Fatalf("GET %s Cache-Control = %q, want no-store", tc.path, cc)
		}
		assertNoCtxRepoSetCookie(t, resp)
	}
}

func TestSDD101Wave2_LegacySpecDisambiguation(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	m1, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "disamb-a", Zone: contracts.ZoneConfirmed, Title: "Ledger Checkout", BodyText: "Body A"})
	m2, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "disamb-b", Zone: contracts.ZoneConfirmed, Title: "Billing Checkout", BodyText: "Body B"})
	_, _, _ = repo.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Ledger Checkout", m1.ID, store.HashBytes([]byte("Body A")), "contract")
	_, _, _ = repo.UpsertSpecForRepo(ctx, "payments/billing", "checkout-api", "Billing Checkout", m2.ID, store.HashBytes([]byte("Body B")), "contract")

	client := wave2NoRedirectClient()
	resp, body := doReq(t, client, http.MethodGet, ts.URL+"/specs/checkout-api", "tok-dev")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /specs/checkout-api status=%d, want 200 disambiguation", resp.StatusCode)
	}
	assertStrictSSRHeadersAndNoInlineStyle(t, resp, body)
	assertNoCtxRepoSetCookie(t, resp)
	for _, want := range []string{
		`data-disambiguation="true"`,
		`href="/payments/ledger/specs/checkout-api"`,
		`href="/payments/billing/specs/checkout-api"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("disambiguation page missing %q", want)
		}
	}
}

func TestSDD101Wave2_LegacyTaskTicketDisambiguation(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	if _, err := repo.CreateTask(ctx, store.CreateTaskInput{ProjectKey: "payments", TicketKey: "OPS-10", Title: "Payments OPS-10", CreatedBy: "admin"}); err != nil {
		t.Fatalf("CreateTask payments: %v", err)
	}
	if _, err := repo.CreateTask(ctx, store.CreateTaskInput{ProjectKey: "core", TicketKey: "OPS-10", Title: "Core OPS-10", CreatedBy: "admin"}); err != nil {
		t.Fatalf("CreateTask core: %v", err)
	}

	client := wave2NoRedirectClient()
	resp, body := doReq(t, client, http.MethodGet, ts.URL+"/tasks/OPS-10", "tok-dev")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /tasks/OPS-10 status=%d, want 200 disambiguation", resp.StatusCode)
	}
	assertStrictSSRHeadersAndNoInlineStyle(t, resp, body)
	for _, want := range []string{
		`data-disambiguation="true"`,
		`href="/payments/tasks/OPS-10"`,
		`href="/core/tasks/OPS-10"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("task disambiguation missing %q", want)
		}
	}
}

func TestSDD101Wave2_NoExistenceOracleACLAndRevoked(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	task, err := repo.CreateTask(ctx, store.CreateTaskInput{ProjectKey: "payments", TicketKey: "SDD-90", Title: "Secret Task", CreatedBy: "admin"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	restrictedPage, _, err := repo.CreateActionPage(ctx, store.ActionPage{
		Kind:             store.ActionPageKindQuestion,
		TaskID:           task.ID,
		Title:            "Admin Only Checkpoint",
		BodyMarkdown:     "Confidential",
		Mode:             store.ActionPageModeSingle,
		Options:          []store.ActionPageOption{{ID: "A", Label: "Approve"}},
		CreatedBy:        "admin",
		RecipientActorID: "admin",
		Audience:         store.AudienceRestricted,
		Status:           store.ActionPageStatusOpen,
	})
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}

	// Revoked spec + active spec sharing slug "shared-slug".
	mSecret, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "secret-shared", Zone: contracts.ZoneConfirmed, Title: "Secret Shared", BodyText: "Revoked"})
	_, _, _ = repo.UpsertSpecForRepo(ctx, "payments/billing", "shared-slug", "Secret Shared", mSecret.ID, store.HashBytes([]byte("Revoked")), "contract")
	_ = repo.RevokeMaterial(ctx, mSecret.ID)

	mPublic, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "public-shared", Zone: contracts.ZoneConfirmed, Title: "Public Shared", BodyText: "Active"})
	_, _, _ = repo.UpsertSpecForRepo(ctx, "payments/ledger", "shared-slug", "Public Shared", mPublic.ID, store.HashBytes([]byte("Active")), "contract")

	client := wave2NoRedirectClient()

	// Non-admin member MUST get unified 404 (NEVER 302 Location leak and NEVER 403).
	for _, p := range []string{
		"/pages/" + restrictedPage.ID,
		"/payments/pages/" + restrictedPage.ID,
		"/pages/00000000-0000-0000-0000-000000000000",
	} {
		r, _ := doReq(t, client, http.MethodGet, ts.URL+p, "tok-dev")
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("member GET %s status=%d Location=%q, want unified 404", p, r.StatusCode, r.Header.Get("Location"))
		}
		if loc := r.Header.Get("Location"); loc != "" {
			t.Fatalf("404 must not emit Location header, got %q", loc)
		}
	}

	// Admin CAN access the restricted page -> 302 to canonical /payments/pages/{id}.
	rAdmin, _ := doReq(t, client, http.MethodGet, ts.URL+"/pages/"+restrictedPage.ID, "tok-admin")
	if rAdmin.StatusCode != http.StatusFound || rAdmin.Header.Get("Location") != "/payments/pages/"+restrictedPage.ID {
		t.Fatalf("admin GET /pages/{id} status=%d Location=%q, want 302", rAdmin.StatusCode, rAdmin.Header.Get("Location"))
	}

	// /specs/shared-slug skips revoked spec and redirects directly to the single accessible spec (no leak of billing).
	rSpec, bSpec := doReq(t, client, http.MethodGet, ts.URL+"/specs/shared-slug", "tok-dev")
	if rSpec.StatusCode != http.StatusFound || rSpec.Header.Get("Location") != "/payments/ledger/specs/shared-slug" {
		t.Fatalf("GET /specs/shared-slug status=%d Location=%q body=%q, want 302 to ledger", rSpec.StatusCode, rSpec.Header.Get("Location"), bSpec)
	}
}

func TestSDD101Wave2_PathScopeOverridesCookie(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	mPay, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "pay-only", Zone: contracts.ZoneConfirmed, Title: "Payments Only Spec", BodyText: "Payments content"})
	mCore, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "core-only", Zone: contracts.ZoneConfirmed, Title: "Core Only Spec", BodyText: "Core content"})
	_, _, _ = repo.UpsertSpecForRepo(ctx, "payments/ledger", "pay-only", "Payments Only Spec", mPay.ID, store.HashBytes([]byte("Payments content")), "contract")
	_, _, _ = repo.UpsertSpecForRepo(ctx, "core/gateway", "core-only", "Core Only Spec", mCore.ID, store.HashBytes([]byte("Core content")), "contract")

	client := wave2NoRedirectClient()
	resp, body := doReq(t, client, http.MethodGet, ts.URL+"/payments/ledger/specs", "tok-dev", &http.Cookie{Name: RepoCookieName, Value: "core/gateway"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /payments/ledger/specs status=%d, want 200", resp.StatusCode)
	}
	assertNoCtxRepoSetCookie(t, resp)
	if !strings.Contains(body, "Payments Only Spec") || strings.Contains(body, "Core Only Spec") {
		t.Fatalf("expected only payments/ledger specs when ctx_repo=core/gateway")
	}
}

func TestSDD101Wave2_AuthFirstZeroProjectOracle(t *testing.T) {
	ts, _ := seedWave2BaseFixture(t)
	client := wave2NoRedirectClient()

	// Unauthenticated HTML requests to existing vs nonexistent project/repo return identical login page.
	rExist, bExist := doReq(t, client, http.MethodGet, ts.URL+"/payments", "")
	rMiss, bMiss := doReq(t, client, http.MethodGet, ts.URL+"/nonexistent", "")
	if rExist.StatusCode != http.StatusOK || rMiss.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 login form for both existing (%d) and nonexistent (%d) projects", rExist.StatusCode, rMiss.StatusCode)
	}
	if !strings.Contains(bExist, `id="login-form"`) || bExist != bMiss {
		t.Fatalf("unauthenticated responses for existing vs nonexistent project must be identical login pages")
	}

	// JSON client gets 404 JSON even on valid-slug nonexistent path.
	reqJSON, _ := http.NewRequest(http.MethodGet, ts.URL+"/nonexistent", nil)
	reqJSON.Header.Set("Accept", "application/json")
	respJSON, err := client.Do(reqJSON)
	if err != nil {
		t.Fatalf("JSON request: %v", err)
	}
	rawJSON, _ := io.ReadAll(respJSON.Body)
	_ = respJSON.Body.Close()
	if respJSON.StatusCode != http.StatusNotFound {
		t.Fatalf("Accept JSON GET /nonexistent status=%d, want 404", respJSON.StatusCode)
	}
	var payload map[string]any
	if err := json.Unmarshal(rawJSON, &payload); err != nil {
		t.Fatalf("expected valid JSON error body: %v (%q)", err, string(rawJSON))
	}
}

func TestSDD101Wave2_HierarchicalCanonicalAndLegacyCompat(t *testing.T) {
	ts, repo := seedWave2BaseFixture(t)
	ctx := context.Background()

	task, _ := repo.CreateTask(ctx, store.CreateTaskInput{ProjectKey: "payments", TicketKey: "SDD-25", Title: "Task 25", CreatedBy: "admin"})
	m, _, _ := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{ExternalKey: "canon-spec", Zone: contracts.ZoneConfirmed, Title: "Canon Spec", BodyText: "Body"})
	sp, _, _ := repo.UpsertSpecForRepo(ctx, "payments/ledger", "canon-spec", "Canon Spec", m.ID, store.HashBytes([]byte("Body")), "contract")
	adr, _, _ := repo.UpsertADR(ctx, contracts.ADRUpsertInput{ProjectID: "payments", Scope: contracts.ADRScopePlatform, SourcePath: "docs/adr/0001.md", Title: "ADR 1", Status: contracts.ADRStatusAccepted, BodyMD: "# ADR 1", CurrentSHA256: "sha-1"})
	prop, _ := repo.CreateProposalForRepo(ctx, "payments/ledger", sp.ID, "dev-1", contracts.ProposalNote, "Prop", "Body", task.ID)
	page, _, pErr := repo.CreateActionPage(ctx, store.ActionPage{
		Kind:         store.ActionPageKindQuestion,
		TaskID:       task.ID,
		Title:        "Page",
		BodyMarkdown: "Q",
		Mode:         store.ActionPageModeSingle,
		Options:      []store.ActionPageOption{{ID: "A", Label: "Yes"}},
		CreatedBy:    "admin",
		Audience:     store.AudienceTeam,
		Status:       store.ActionPageStatusOpen,
	})
	if pErr != nil {
		t.Fatalf("CreateActionPage: %v", pErr)
	}

	client := wave2NoRedirectClient()
	for _, canon := range []string{
		"/payments/tasks/SDD-25",
		"/payments/ledger/specs/canon-spec",
		"/payments/adrs/" + adr.ID,
		"/payments/proposals/" + prop.ID,
		"/payments/pages/" + page.ID,
	} {
		r, _ := doReq(t, client, http.MethodGet, ts.URL+canon, "tok-dev")
		if r.StatusCode != http.StatusOK {
			t.Fatalf("canonical GET %s status=%d, want 200", canon, r.StatusCode)
		}
	}
	for _, legacyShort := range []string{"/t/some-task-id", "/s/some-spec-slug", "/p/some-page-id", "/r/some-review-id"} {
		r, _ := doReq(t, client, http.MethodGet, ts.URL+legacyShort, "tok-dev")
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("legacy short GET %s status=%d, want 404", legacyShort, r.StatusCode)
		}
	}
}
