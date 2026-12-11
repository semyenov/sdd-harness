package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestLegacyShortRoutesReturn404(t *testing.T) {
	st := store.NewMemoryStore()
	if err := st.UpsertActor(context.Background(), store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("dev-tok"),
		Active:    true,
	}); err != nil {
		t.Fatalf("upsert actor: %v", err)
	}
	router, _ := NewRouter(Dependencies{Repo: st})
	ts := httptest.NewServer(router)
	defer ts.Close()

	legacyPaths := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/t/some-task-id"},
		{http.MethodPost, "/t/some-task-id/reply"},
		{http.MethodGet, "/s/some-spec-slug"},
		{http.MethodPost, "/s/some-spec-slug/open-decision"},
		{http.MethodGet, "/p/some-page-id"},
		{http.MethodPost, "/p/some-page-id/respond"},
		{http.MethodGet, "/r/some-review-id"},
	}

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	for _, tc := range legacyPaths {
		req, err := http.NewRequest(tc.method, ts.URL+tc.path, nil)
		if err != nil {
			t.Fatalf("new request %s %s: %v", tc.method, tc.path, err)
		}
		req.Header.Set("Authorization", "Bearer dev-tok")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("do %s %s: %v", tc.method, tc.path, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("legacy route %s %s returned status %d, want 404", tc.method, tc.path, resp.StatusCode)
		}
	}
}

func newCanonicalTestNoRedirectClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func seedCanonicalSpecWithMaterial(
	t *testing.T,
	st *store.MemoryStore,
	repoName, slug, title, body, specKind string,
	zone contracts.ContextZone,
	revoked bool,
) *store.SpecRecord {
	t.Helper()
	ctx := context.Background()
	mat, _, err := st.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "test:" + repoName + ":" + slug,
		Zone:        zone,
		VikingURI:   "viking://resources/repos/" + repoName + "/specs/" + slug + "/spec.md",
		Title:       title,
		BodyText:    body,
	})
	if err != nil {
		t.Fatalf("UpsertMaterial(%s, %s): %v", repoName, slug, err)
	}
	sp, _, err := st.UpsertSpecForRepo(ctx, repoName, slug, title, mat.ID, mat.BlobSHA256, specKind)
	if err != nil {
		t.Fatalf("UpsertSpecForRepo(%s, %s): %v", repoName, slug, err)
	}
	if revoked {
		if err := st.RevokeMaterial(ctx, mat.ID); err != nil {
			t.Fatalf("RevokeMaterial: %v", err)
		}
	}
	return sp
}

func TestCanonicalSpecURLDisambiguatesDuplicateSlugsAcrossRepos(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-canon-dup"),
		Active:    true,
	})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "alpha/service-a", ProjectID: "alpha", DisplayName: "Service A", Stack: "go"})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "alpha/service-b", ProjectID: "alpha", DisplayName: "Service B", Stack: "go"})

	spA := seedCanonicalSpecWithMaterial(t, st, "alpha/service-a", "auth-flow", "Auth Flow A", "# Auth Flow A\nUnique body for repo A.", "internal", contracts.ZoneConfirmed, false)
	spB := seedCanonicalSpecWithMaterial(t, st, "alpha/service-b", "auth-flow", "Auth Flow B", "# Auth Flow B\nUnique body for repo B.", "internal", contracts.ZoneConfirmed, false)

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: st, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-canon-dup")

	// /specs list contains distinct canonical URLs for both repos.
	reqList, _ := http.NewRequest(http.MethodGet, ts.URL+"/specs", nil)
	reqList.AddCookie(cookie)
	respList, err := http.DefaultClient.Do(reqList)
	if err != nil {
		t.Fatal(err)
	}
	listRaw, _ := io.ReadAll(respList.Body)
	respList.Body.Close()
	listBody := string(listRaw)
	for _, want := range []string{
		`href="/alpha/service-a/specs/auth-flow"`,
		`href="/alpha/service-b/specs/auth-flow"`,
	} {
		if !strings.Contains(listBody, want) {
			t.Fatalf("GET /specs missing canonical link %q", want)
		}
	}

	// Each canonical URL opens its own exact spec ID and body.
	for _, tc := range []struct {
		url      string
		wantID   string
		wantBody string
		notBody  string
		wantRepo string
	}{
		{"/alpha/service-a/specs/auth-flow", spA.ID, "Unique body for repo A.", "Unique body for repo B.", "alpha/service-a"},
		{"/alpha/service-b/specs/auth-flow", spB.ID, "Unique body for repo B.", "Unique body for repo A.", "alpha/service-b"},
	} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+tc.url, nil)
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		body := string(raw)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d, want 200", tc.url, resp.StatusCode)
		}
		if !strings.Contains(body, `data-spec-id="`+tc.wantID+`"`) || !strings.Contains(body, tc.wantBody) || !strings.Contains(body, tc.wantRepo) {
			t.Fatalf("GET %s did not render expected spec %s / repo %s", tc.url, tc.wantID, tc.wantRepo)
		}
		if strings.Contains(body, tc.notBody) {
			t.Fatalf("GET %s leaked body from other repo", tc.url)
		}
	}
}

func TestCanonicalSpecURLIgnoresCookieAndPreservesPreferences(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{
		ID:        "dev-cookie",
		Name:      "Dev Cookie",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-canon-cookie"),
		Active:    true,
	})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "alpha/service-a", ProjectID: "alpha", DisplayName: "Service A", Stack: "go"})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "beta/service-b", ProjectID: "beta", DisplayName: "Service B", Stack: "go"})

	spA := seedCanonicalSpecWithMaterial(t, st, "alpha/service-a", "billing-core", "Billing Core A", "# Billing Core A\nContent from alpha.", "internal", contracts.ZoneConfirmed, false)
	_ = seedCanonicalSpecWithMaterial(t, st, "beta/service-b", "billing-core", "Billing Core B", "# Billing Core B\nContent from beta.", "internal", contracts.ZoneConfirmed, false)

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: st, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Clean browser (unauthenticated) receives login form without leaking spec title or body.
	respUnauth, err := http.Get(ts.URL + "/alpha/service-a/specs/billing-core")
	if err != nil {
		t.Fatal(err)
	}
	unauthRaw, _ := io.ReadAll(respUnauth.Body)
	respUnauth.Body.Close()
	unauthBody := string(unauthRaw)
	if respUnauth.StatusCode != http.StatusOK || !strings.Contains(unauthBody, `id="login-form"`) {
		t.Fatalf("unauthenticated canonical spec must render #login-form, status=%d", respUnauth.StatusCode)
	}
	if strings.Contains(unauthBody, "Billing Core A") || strings.Contains(unauthBody, "Content from alpha.") {
		t.Fatalf("unauthenticated response leaked spec content")
	}

	// 2. Clean browser after login (without ctx_repo cookie) opens spA.
	sessionCookie, _ := actorLoginCookieSession(t, ts, "tok-canon-cookie")
	reqClean, _ := http.NewRequest(http.MethodGet, ts.URL+"/alpha/service-a/specs/billing-core", nil)
	reqClean.AddCookie(sessionCookie)
	respClean, err := http.DefaultClient.Do(reqClean)
	if err != nil {
		t.Fatal(err)
	}
	cleanRaw, _ := io.ReadAll(respClean.Body)
	respClean.Body.Close()
	cleanBody := string(cleanRaw)
	if respClean.StatusCode != http.StatusOK || !strings.Contains(cleanBody, `data-spec-id="`+spA.ID+`"`) {
		t.Fatalf("clean session canonical spec failed: status=%d", respClean.StatusCode)
	}

	// 3. Browser with active ctx_repo=beta/service-b opens spA AND does NOT overwrite ctx_repo cookie.
	reqWithCookie, _ := http.NewRequest(http.MethodGet, ts.URL+"/alpha/service-a/specs/billing-core", nil)
	reqWithCookie.AddCookie(sessionCookie)
	reqWithCookie.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "beta/service-b"})
	respWithCookie, err := http.DefaultClient.Do(reqWithCookie)
	if err != nil {
		t.Fatal(err)
	}
	cookieRaw, _ := io.ReadAll(respWithCookie.Body)
	respWithCookie.Body.Close()
	cookieBody := string(cookieRaw)
	if respWithCookie.StatusCode != http.StatusOK {
		t.Fatalf("canonical spec with conflicting ctx_repo status=%d, want 200", respWithCookie.StatusCode)
	}
	if !strings.Contains(cookieBody, `data-spec-id="`+spA.ID+`"`) || !strings.Contains(cookieBody, "Content from alpha.") {
		t.Fatalf("canonical spec ignored URL path in favor of ctx_repo cookie")
	}
	if strings.Contains(cookieBody, "Content from beta.") {
		t.Fatalf("canonical spec leaked beta/service-b content")
	}
	for _, sc := range respWithCookie.Cookies() {
		if sc.Name == RepoCookieName {
			t.Fatalf("direct canonical link must not mutate %s cookie, got Set-Cookie=%+v", RepoCookieName, sc)
		}
	}
}

func TestCanonicalSpecRevisionRoute(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{
		ID:        "dev-rev",
		Name:      "Dev Rev",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-canon-rev"),
		Active:    true,
	})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "alpha/service-a", ProjectID: "alpha", Stack: "go"})

	// Create rev 1 then update to rev 2.
	_ = seedCanonicalSpecWithMaterial(t, st, "alpha/service-a", "worktree-hygiene", "Worktree Hygiene", "# Worktree Hygiene\nRev 1.", "internal", contracts.ZoneConfirmed, false)
	spV2 := seedCanonicalSpecWithMaterial(t, st, "alpha/service-a", "worktree-hygiene", "Worktree Hygiene", "# Worktree Hygiene\nRev 2 body.", "internal", contracts.ZoneConfirmed, false)
	if spV2.Revision != 2 {
		t.Fatalf("expected spec revision 2, got %d", spV2.Revision)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: st, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-canon-rev")

	// 1. Matching active revision /revisions/2 -> 200 OK with revision copy path.
	reqOK, _ := http.NewRequest(http.MethodGet, ts.URL+"/alpha/service-a/specs/worktree-hygiene/revisions/2", nil)
	reqOK.AddCookie(cookie)
	respOK, err := http.DefaultClient.Do(reqOK)
	if err != nil {
		t.Fatal(err)
	}
	okRaw, _ := io.ReadAll(respOK.Body)
	respOK.Body.Close()
	okBody := string(okRaw)
	if respOK.StatusCode != http.StatusOK {
		t.Fatalf("GET /revisions/2 status=%d, want 200", respOK.StatusCode)
	}
	for _, want := range []string{
		`data-spec-id="` + spV2.ID + `"`,
		`Закрепленная ревизия`,
		`rev 2`,
		`data-copy-url="/alpha/service-a/specs/worktree-hygiene/revisions/2"`,
		`href="/alpha/service-a/specs/worktree-hygiene"`,
	} {
		if !strings.Contains(okBody, want) {
			t.Fatalf("GET /revisions/2 missing %q", want)
		}
	}

	// 2. Historical stored revision (1) renders immutable Rev 1 snapshot without substituting Rev 2.
	reqHist, _ := http.NewRequest(http.MethodGet, ts.URL+"/alpha/service-a/specs/worktree-hygiene/revisions/1", nil)
	reqHist.AddCookie(cookie)
	respHist, err := http.DefaultClient.Do(reqHist)
	if err != nil {
		t.Fatal(err)
	}
	histRaw, _ := io.ReadAll(respHist.Body)
	respHist.Body.Close()
	histBody := string(histRaw)
	if respHist.StatusCode != http.StatusOK {
		t.Fatalf("GET /revisions/1 status=%d, want 200", respHist.StatusCode)
	}
	if !strings.Contains(histBody, "Rev 1.") || strings.Contains(histBody, "Rev 2 body.") {
		t.Fatalf("GET /revisions/1 must render immutable Rev 1 snapshot without Rev 2 body")
	}

	// 3. Unavailable revision (99) -> fail-closed 404 without leaking body.
	reqMiss, _ := http.NewRequest(http.MethodGet, ts.URL+"/alpha/service-a/specs/worktree-hygiene/revisions/99", nil)
	reqMiss.AddCookie(cookie)
	respMiss, err := http.DefaultClient.Do(reqMiss)
	if err != nil {
		t.Fatal(err)
	}
	missRaw, _ := io.ReadAll(respMiss.Body)
	respMiss.Body.Close()
	if respMiss.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /revisions/99 status=%d, want 404", respMiss.StatusCode)
	}
	if strings.Contains(string(missRaw), "Rev 2 body.") {
		t.Fatalf("GET /revisions/99 must not substitute newer revision content")
	}

	// 4. Invalid revision syntax -> 400 Bad Request.
	for _, invalidRev := range []string{"abc", "0", "-1"} {
		reqBad, _ := http.NewRequest(http.MethodGet, ts.URL+"/alpha/service-a/specs/worktree-hygiene/revisions/"+invalidRev, nil)
		reqBad.AddCookie(cookie)
		respBad, err := http.DefaultClient.Do(reqBad)
		if err != nil {
			t.Fatal(err)
		}
		_ = respBad.Body.Close()
		if respBad.StatusCode != http.StatusBadRequest {
			t.Fatalf("GET /revisions/%s status=%d, want 400", invalidRev, respBad.StatusCode)
		}
	}
}

func TestLegacySpecUUIDAndUnambiguousSlugRedirect(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{
		ID:        "dev-redir",
		Name:      "Dev Redir",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-canon-redir"),
		Active:    true,
	})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "alpha/service-a", ProjectID: "alpha", Stack: "go"})
	sp := seedCanonicalSpecWithMaterial(t, st, "alpha/service-a", "orders-api", "Orders API", "# Orders API\nSpec text.", "contract", contracts.ZoneConfirmed, false)

	// Also seed a global catalog spec (empty repo_name) that stays directly at /specs/<slug>.
	globalSp := seedCanonicalSpecWithMaterial(t, st, "", "global-guide", "Global Guide", "# Global Guide\nGlobal text.", "internal", contracts.ZoneConfirmed, false)

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: st, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-canon-redir")
	noRedir := newCanonicalTestNoRedirectClient()

	for _, legacyPath := range []string{
		"/specs/" + sp.ID,
		"/specs/orders-api",
		"/specs/orders-api?repo=alpha%2Fservice-a",
	} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+legacyPath, nil)
		req.AddCookie(cookie)
		req.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "beta/other-repo"})
		resp, err := noRedir.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("GET %s status=%d, want 302", legacyPath, resp.StatusCode)
		}
		if loc := resp.Header.Get("Location"); loc != "/alpha/service-a/specs/orders-api" {
			t.Fatalf("GET %s Location=%q, want /alpha/service-a/specs/orders-api", legacyPath, loc)
		}
		for _, sc := range resp.Cookies() {
			if sc.Name == RepoCookieName {
				t.Fatalf("redirect on %s must not mutate ctx_repo cookie", legacyPath)
			}
		}
	}

	// Global catalog spec renders directly at /specs/global-guide (200 OK).
	reqGlobal, _ := http.NewRequest(http.MethodGet, ts.URL+"/specs/global-guide", nil)
	reqGlobal.AddCookie(cookie)
	respGlobal, err := noRedir.Do(reqGlobal)
	if err != nil {
		t.Fatal(err)
	}
	globalRaw, _ := io.ReadAll(respGlobal.Body)
	respGlobal.Body.Close()
	if respGlobal.StatusCode != http.StatusOK || !strings.Contains(string(globalRaw), `data-spec-id="`+globalSp.ID+`"`) {
		t.Fatalf("global catalog spec expected 200 directly at /specs/global-guide, got %d", respGlobal.StatusCode)
	}
}

func TestLegacyAmbiguousSpecSlugShowsAccessiblePickerOnly(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{
		ID:        "dev-pick",
		Name:      "Dev Pick",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-canon-pick"),
		Active:    true,
	})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "alpha/service-a", ProjectID: "alpha", Stack: "go"})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "alpha/service-b", ProjectID: "alpha", Stack: "go"})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "secret/internal-c", ProjectID: "secret", Stack: "go"})

	_ = seedCanonicalSpecWithMaterial(t, st, "alpha/service-a", "shared-auth", "Shared Auth A", "# A", "internal", contracts.ZoneConfirmed, false)
	_ = seedCanonicalSpecWithMaterial(t, st, "alpha/service-b", "shared-auth", "Shared Auth B", "# B", "internal", contracts.ZoneConfirmed, false)
	// Revoked/inaccessible spec must NOT appear in picker and must NOT leak title or repo.
	_ = seedCanonicalSpecWithMaterial(t, st, "secret/internal-c", "shared-auth", "Confidential Title", "# Secret", "internal", contracts.ZoneConfirmed, true)

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: st, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-canon-pick")
	noRedir := newCanonicalTestNoRedirectClient()

	// Even with ctx_repo=alpha/service-b cookie, legacy /specs/shared-auth shows disambiguation picker.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/specs/shared-auth", nil)
	req.AddCookie(cookie)
	req.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "alpha/service-b"})
	resp, err := noRedir.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	body := string(raw)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /specs/shared-auth status=%d, want 200 disambiguation page", resp.StatusCode)
	}
	if resp.Header.Get("Content-Security-Policy") != actionPageCSP || strings.Contains(body, `style="`) {
		t.Fatalf("disambiguation page violates CSP or contains inline style")
	}
	for _, want := range []string{
		`data-spec-disambiguation="true"`,
		`href="/alpha/service-a/specs/shared-auth"`,
		`href="/alpha/service-b/specs/shared-auth"`,
		"Shared Auth A",
		"Shared Auth B",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("disambiguation page missing %q", want)
		}
	}
	for _, forbidden := range []string{"secret/internal-c", "Confidential Title"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("disambiguation page leaked inaccessible spec %q", forbidden)
		}
	}
}

func TestSpecNotFoundAndInaccessibleDoNotLeakMetadata(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{
		ID:        "dev-sec",
		Name:      "Dev Sec",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-canon-sec"),
		Active:    true,
	})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "restricted/vault-svc", ProjectID: "restricted", Stack: "go"})
	revokedSpec := seedCanonicalSpecWithMaterial(t, st, "restricted/vault-svc", "vault-spec", "Vault Internal Spec", "# Secret Vault", "internal", contracts.ZoneConfirmed, true)

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: st, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-canon-sec")
	noRedir := newCanonicalTestNoRedirectClient()

	for _, path := range []string{
		"/specs/" + revokedSpec.ID,
		"/restricted/vault-svc/specs/vault-spec",
		"/specs/" + uuid.NewString(),
		"/nonexistent-proj/nonexistent-repo/specs/missing",
	} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.AddCookie(cookie)
		resp, err := noRedir.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		body := string(raw)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s status=%d, want 404", path, resp.StatusCode)
		}
		for _, secret := range []string{"Vault Internal Spec", "Secret Vault"} {
			if strings.Contains(body, secret) {
				t.Fatalf("GET %s leaked %q in 404 response", path, secret)
			}
		}
		if path == "/specs/"+revokedSpec.ID && strings.Contains(body, "restricted/vault-svc") {
			t.Fatalf("GET %s leaked repository name in 404 response", path)
		}
	}
}

func TestCanonicalProjectTaskURLAndLegacyRedirect(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{
		ID:        "dev-task",
		Name:      "Dev Task",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-canon-task"),
		Active:    true,
	})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "alpha/service-a", ProjectID: "alpha", Stack: "go"})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "alpha/service-b", ProjectID: "alpha", Stack: "go"})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "beta/other-svc", ProjectID: "beta", Stack: "go"})

	task, err := st.CreateTask(ctx, store.CreateTaskInput{
		TicketKey:   "SDD-25",
		Title:       "Cross-repo feature in alpha",
		Description: "Task spanning two repos in project alpha.",
		CreatedBy:   "dev-task",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := st.SetTaskRepositories(ctx, task.ID, []store.TaskRepositoryLink{
		{TaskID: task.ID, RepoID: "alpha/service-a", Role: "primary"},
		{TaskID: task.ID, RepoID: "alpha/service-b", Role: "affected"},
	}); err != nil {
		t.Fatalf("SetTaskRepositories: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: st, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-canon-task")
	noRedir := newCanonicalTestNoRedirectClient()

	// 1. Legacy /tasks/{uuid}?view=docs redirects to single project canonical URL /alpha/tasks/SDD-25?view=docs.
	reqLegacy, _ := http.NewRequest(http.MethodGet, ts.URL+"/tasks/"+task.ID+"?view=docs", nil)
	reqLegacy.AddCookie(cookie)
	reqLegacy.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "beta/other-svc"})
	respLegacy, err := noRedir.Do(reqLegacy)
	if err != nil {
		t.Fatal(err)
	}
	_ = respLegacy.Body.Close()
	if respLegacy.StatusCode != http.StatusFound {
		t.Fatalf("legacy GET /tasks/{id} status=%d, want 302", respLegacy.StatusCode)
	}
	if loc := respLegacy.Header.Get("Location"); loc != "/alpha/tasks/SDD-25?view=docs" {
		t.Fatalf("legacy GET /tasks/{id} Location=%q, want /alpha/tasks/SDD-25?view=docs", loc)
	}

	// 2. Canonical /alpha/tasks/SDD-25 renders task thread ignoring ctx_repo=beta/other-svc and keeping cookie intact.
	reqCanon, _ := http.NewRequest(http.MethodGet, ts.URL+"/alpha/tasks/SDD-25", nil)
	reqCanon.AddCookie(cookie)
	reqCanon.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "beta/other-svc"})
	respCanon, err := noRedir.Do(reqCanon)
	if err != nil {
		t.Fatal(err)
	}
	canonRaw, _ := io.ReadAll(respCanon.Body)
	respCanon.Body.Close()
	if respCanon.StatusCode != http.StatusOK || !strings.Contains(string(canonRaw), "Cross-repo feature in alpha") {
		t.Fatalf("GET /alpha/tasks/SDD-25 failed: status=%d", respCanon.StatusCode)
	}
	for _, sc := range respCanon.Cookies() {
		if sc.Name == RepoCookieName {
			t.Fatalf("GET /alpha/tasks/SDD-25 must not mutate ctx_repo cookie")
		}
	}

	// 3. Wrong project (/beta/tasks/SDD-25) returns 404 without revealing task title.
	reqWrongProj, _ := http.NewRequest(http.MethodGet, ts.URL+"/beta/tasks/SDD-25", nil)
	reqWrongProj.AddCookie(cookie)
	respWrongProj, err := noRedir.Do(reqWrongProj)
	if err != nil {
		t.Fatal(err)
	}
	wrongRaw, _ := io.ReadAll(respWrongProj.Body)
	respWrongProj.Body.Close()
	if respWrongProj.StatusCode != http.StatusNotFound || strings.Contains(string(wrongRaw), "Cross-repo feature in alpha") {
		t.Fatalf("GET /beta/tasks/SDD-25 status=%d, must be 404 without leaking title", respWrongProj.StatusCode)
	}

	// 4. Unauthenticated /alpha/tasks/SDD-25 returns login form without leaking task title.
	respUnauth, err := noRedir.Get(ts.URL + "/alpha/tasks/SDD-25")
	if err != nil {
		t.Fatal(err)
	}
	unauthRaw, _ := io.ReadAll(respUnauth.Body)
	respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusOK || !strings.Contains(string(unauthRaw), `id="login-form"`) || strings.Contains(string(unauthRaw), "Cross-repo feature in alpha") {
		t.Fatalf("unauth /alpha/tasks/SDD-25 must return #login-form without leaks")
	}
}

func TestReservedRootSegmentsNotShadowedByCanonicalRoutes(t *testing.T) {
	collisions := CheckCanonicalRouteCollisions([]store.RepositoryRecord{
		{RepoID: "semyenov/sdd-harness", ProjectID: "semyenov"},
		{RepoID: "inbox/worker", ProjectID: "inbox"},
		{RepoID: "api/gateway", ProjectID: "api"},
		{RepoID: "downloads/tools", ProjectID: "downloads"},
	})
	if len(collisions) != 3 {
		t.Fatalf("expected 3 collisions (inbox, api, downloads), got %d: %v", len(collisions), collisions)
	}

	ctx := context.Background()
	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{
		ID:        "dev-res",
		Name:      "Dev Res",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-canon-res"),
		Active:    true,
	})
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: st, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// /api/v1/me still served by Huma API.
	reqMe, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/me", nil)
	reqMe.Header.Set("Authorization", "Bearer tok-canon-res")
	respMe, err := http.DefaultClient.Do(reqMe)
	if err != nil {
		t.Fatal(err)
	}
	_ = respMe.Body.Close()
	if respMe.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/me status=%d, want 200", respMe.StatusCode)
	}

	// Reserved root segments like /api/tasks/SDD-1 or /inbox/architecture return 404 (not shadowed).
	for _, p := range []string{"/api/tasks/SDD-1", "/inbox/architecture", "/t/tasks/SDD-1", "/downloads/repo/specs/foo"} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+p, nil)
		req.Header.Set("Authorization", "Bearer tok-canon-res")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("reserved path %s status=%d, want 404", p, resp.StatusCode)
		}
	}
}

func TestSpecDetailShowsOwnerC2C3AndConsumers(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemoryStore()
	_ = st.UpsertActor(ctx, store.Actor{
		ID:        "dev-links",
		Name:      "Dev Links",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-canon-links"),
		Active:    true,
	})
	manifest := archManifestDTO{
		RepoID:      "acme/payments-core",
		DisplayName: "Payments Core",
		Kind:        "service",
		Stack:       "go",
		Containers: []archContainerDTO{
			{
				ID:          "payments-api",
				Kind:        "service",
				Stack:       "go",
				Description: "Public Payments API",
				Exposes:     []archExposeDTO{{Slug: "payments-contract", Kind: "contract"}},
			},
		},
		Components: []archComponentDTO{
			{
				ID:          "billing",
				ContainerID: "payments-api",
				Packages:    []string{"internal/billing"},
				Specs:       []string{"payments-contract"},
			},
		},
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "acme/payments-core",
		ProjectID:        "acme",
		DisplayName:      "Payments Core",
		Kind:             "service",
		Stack:            "go",
		ArchitectureJSON: rawManifest,
	})
	_, _ = st.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:      "acme/checkout-web",
		ProjectID:   "acme",
		DisplayName: "Checkout Web",
		Kind:        "web",
		Stack:       "ts",
	})
	_ = st.ReplaceRepoDependencies(ctx, "acme/checkout-web", []store.RepoDependency{
		{
			ConsumerRepoID: "acme/checkout-web",
			ProviderRepoID: "acme/payments-core",
			ContractSlug:   "payments-contract",
			PinnedSHA256:   "abcdef1234567890",
			Drifted:        true,
		},
	})
	sp := seedCanonicalSpecWithMaterial(t, st, "acme/payments-core", "payments-contract", "Payments Contract", "# Payments Contract\nContract body.", "contract", contracts.ZoneConfirmed, false)

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: st, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-canon-links")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/acme/payments-core/specs/payments-contract", nil)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	body := string(raw)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Security-Policy") != actionPageCSP {
		t.Fatalf("GET canonical spec status=%d csp=%q", resp.StatusCode, resp.Header.Get("Content-Security-Policy"))
	}
	if strings.Contains(body, `style="`) {
		t.Fatalf("spec detail page must not contain inline style attributes")
	}
	for _, want := range []string{
		`data-spec-id="` + sp.ID + `"`,
		`data-copy-url="/acme/payments-core/specs/payments-contract"`,
		`href="/acme/payments-core/architecture"`,
		`acme/payments-core`,
		`Контракт`,
		`payments-api`,
		`billing`,
		`internal/billing`,
		`acme/checkout-web`,
		`pin abcdef123456`,
		`Контракт устарел`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("spec detail page missing %q", want)
		}
	}

	// Also verify canonical project architecture route /acme/architecture works and ignores ctx_repo.
	reqProjArch, _ := http.NewRequest(http.MethodGet, ts.URL+"/acme/architecture", nil)
	reqProjArch.AddCookie(cookie)
	reqProjArch.AddCookie(&http.Cookie{Name: RepoCookieName, Value: "other/repo"})
	respProjArch, err := http.DefaultClient.Do(reqProjArch)
	if err != nil {
		t.Fatal(err)
	}
	projRaw, _ := io.ReadAll(respProjArch.Body)
	respProjArch.Body.Close()
	if respProjArch.StatusCode != http.StatusOK || !strings.Contains(string(projRaw), "Payments Core") || !strings.Contains(string(projRaw), "Checkout Web") {
		t.Fatalf("GET /acme/architecture status=%d missing project repos", respProjArch.StatusCode)
	}
}
