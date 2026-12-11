package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type countingArchRepo struct {
	*store.MemoryStore
	listAllCalls  atomic.Int64
	listRepoCalls atomic.Int64
	listAllErr    error
}

func (c *countingArchRepo) ListAllRepoDependencies(ctx context.Context) ([]store.RepoDependency, error) {
	c.listAllCalls.Add(1)
	if c.listAllErr != nil {
		return nil, c.listAllErr
	}
	return c.MemoryStore.ListAllRepoDependencies(ctx)
}

func (c *countingArchRepo) ListRepoDependencies(ctx context.Context, consumerRepoID string) ([]store.RepoDependency, error) {
	c.listRepoCalls.Add(1)
	return c.MemoryStore.ListRepoDependencies(ctx, consumerRepoID)
}

func TestArchitecturePageSSRFiltersAndDrift(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-arch"),
		Active:    true,
	})
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:             "riskint/ri-schemas",
		DisplayName:        "RI Schemas",
		DefaultBranch:      "develop",
		Kind:               "schemas",
		Stack:              "jvm",
		ArchitectureSHA256: strings.Repeat("a", 64),
	})
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:             "riskint/ri-adapter",
		DisplayName:        "RI Adapter",
		DefaultBranch:      "develop",
		Kind:               "service",
		Stack:              "jvm",
		ArchitectureSHA256: strings.Repeat("b", 64),
	})
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "sdd-harness",
		DisplayName:   "SDD Harness",
		DefaultBranch: "main",
		Kind:          "platform",
		Stack:         "go",
	})
	_ = repo.ReplaceRepoDependencies(ctx, "riskint/ri-adapter", []store.RepoDependency{
		{ProviderRepoID: "riskint/ri-schemas", ContractSlug: "bki-event", PinnedSHA256: "sha-old", Drifted: true},
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-arch")

	// 1. Full /architecture page
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/architecture", nil)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	body := string(raw)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Security-Policy") != actionPageCSP {
		t.Fatalf("unexpected /architecture status=%d csp=%q", resp.StatusCode, resp.Header.Get("Content-Security-Policy"))
	}
	for _, want := range []string{"RI Adapter", "SDD Harness", "Контракт устарел", "flowchart LR", "DRIFT: bki-event"} {
		if !strings.Contains(body, want) {
			t.Fatalf("/architecture missing %q", want)
		}
	}

	// 2. Filtered /architecture?stack=jvm&drifted=1
	req2, _ := http.NewRequest(http.MethodGet, ts.URL+"/architecture?stack=jvm&drifted=1", nil)
	req2.AddCookie(cookie)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	raw2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	body2 := string(raw2)
	if !strings.Contains(body2, "RI Adapter") || strings.Contains(body2, "<code>sdd-harness</code>") {
		t.Fatalf("stack+drifted filter failed")
	}
}

func TestArchitecturePageUsesSingleBatchDependencyQuery(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-batch",
		Name:      "Dev Batch",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-batch"),
		Active:    true,
	})
	for _, r := range []store.RepositoryRecord{
		{RepoID: "acme/svc-a", DisplayName: "Svc A", Stack: "go"},
		{RepoID: "acme/svc-b", DisplayName: "Svc B", Stack: "go"},
		{RepoID: "acme/svc-c", DisplayName: "Svc C", Stack: "python"},
	} {
		if _, err := mem.UpsertRepository(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	_ = mem.ReplaceRepoDependencies(ctx, "acme/svc-a", []store.RepoDependency{
		{ProviderRepoID: "acme/svc-b", ContractSlug: "api-v1", PinnedSHA256: "sha1"},
	})
	_ = mem.ReplaceRepoDependencies(ctx, "acme/svc-b", []store.RepoDependency{
		{ProviderRepoID: "acme/svc-c", ContractSlug: "events-v1", PinnedSHA256: "sha2", Drifted: true},
	})

	wrapped := &countingArchRepo{MemoryStore: mem}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: wrapped, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-batch")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/architecture", nil)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
	if got := wrapped.listAllCalls.Load(); got != 1 {
		t.Fatalf("expected ListAllRepoDependencies called 1 time, got %d", got)
	}
	if got := wrapped.listRepoCalls.Load(); got != 0 {
		t.Fatalf("expected ListRepoDependencies called 0 times (no N+1), got %d", got)
	}
}

func TestArchitecturePageBatchDependencyErrorReturns500(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	_ = mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-err",
		Name:      "Dev Err",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-err"),
		Active:    true,
	})
	_, _ = mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:      "acme/svc-a",
		DisplayName: "Svc A",
		Stack:       "go",
	})

	wrapped := &countingArchRepo{
		MemoryStore: mem,
		listAllErr:  errors.New("db unavailable"),
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: wrapped, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-err")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/architecture", nil)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 Internal Server Error, got %d", resp.StatusCode)
	}
	if strings.Contains(string(raw), "Svc A") {
		t.Fatalf("expected fail-closed error page without partial repository render")
	}
}

func TestArchitecturePageFilterLinksPreserveRepoAndView(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-scope",
		Name:      "Dev Scope",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-scope"),
		Active:    true,
	})
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:      "acme/payments",
		DisplayName: "Payments",
		Stack:       "go",
	})
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:      "acme/ledger",
		DisplayName: "Ledger",
		Stack:       "python",
	})
	_ = repo.ReplaceRepoDependencies(ctx, "acme/payments", []store.RepoDependency{
		{ProviderRepoID: "acme/ledger", ContractSlug: "ledger-api", PinnedSHA256: "sha-old", Drifted: true},
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-scope")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/architecture?repo=acme%2Fpayments&view=c2", nil)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	body := string(raw)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
	for _, want := range []string{
		`href="/architecture?repo=acme%2Fpayments&amp;view=c2"`,
		`href="/architecture?drifted=1&amp;repo=acme%2Fpayments&amp;view=c2"`,
		`href="/architecture?repo=acme%2Fpayments&amp;stack=go&amp;view=c2"`,
		`href="/architecture?repo=acme%2Fpayments&amp;stack=python&amp;view=c2"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("filter link %q not found in /architecture response", want)
		}
	}
}

func TestArchitecturePageCountersMatchScopedRepos(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-cnt",
		Name:      "Dev Cnt",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-cnt"),
		Active:    true,
	})
	// Group A: acme/pay (go) -> acme/ledger (go), 1 drifted edge
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "acme/pay", DisplayName: "Pay", Stack: "go"})
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "acme/ledger", DisplayName: "Ledger", Stack: "go"})
	_ = repo.ReplaceRepoDependencies(ctx, "acme/pay", []store.RepoDependency{
		{ProviderRepoID: "acme/ledger", ContractSlug: "ledger-v1", PinnedSHA256: "sha1", Drifted: true},
	})
	// Group B: acme/web (ts) -> acme/cms (python), 1 drifted edge
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "acme/web", DisplayName: "Web", Stack: "ts"})
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{RepoID: "acme/cms", DisplayName: "CMS", Stack: "python"})
	_ = repo.ReplaceRepoDependencies(ctx, "acme/web", []store.RepoDependency{
		{ProviderRepoID: "acme/cms", ContractSlug: "cms-v1", PinnedSHA256: "sha2", Drifted: true},
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-cnt")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/architecture?repo=acme%2Fpay", nil)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	body := string(raw)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
	if !strings.Contains(body, `Все <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">2</span>`) {
		t.Fatalf("expected Все count to be 2 for scoped repos")
	}
	if !strings.Contains(body, `Устаревшие контракты <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">1</span>`) {
		t.Fatalf("expected Устаревшие контракты count to be 1 for scoped repos")
	}
	if !strings.Contains(body, `go <span class="inline-flex items-center justify-center min-w-[20px] h-5 px-1 normal-nums text-center rounded-full text-[11px] leading-none bg-surface text-muted">2</span>`) {
		t.Fatalf("expected go stack count to be 2 for scoped repos")
	}
	if strings.Contains(body, `stack=ts`) || strings.Contains(body, `stack=python`) {
		t.Fatalf("expected out-of-scope stacks (ts, python) to be excluded from stack tabs")
	}
}

func TestArchitectureC2ClickFiltersC3AndUsesCanonicalLinks(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-c2",
		Name:      "Dev C2",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-c2-filter"),
		Active:    true,
	})
	manifest := archManifestDTO{
		RepoID:      "acme/payments-core",
		DisplayName: "Payments Core",
		Kind:        "service",
		Stack:       "go",
		C1: &archC1DTO{
			System:          "Payments Core",
			ExternalActors:  []string{"developer"},
			ExternalSystems: []string{"postgres-17"},
		},
		Containers: []archContainerDTO{
			{
				ID:          "payments-api",
				Kind:        "service",
				Stack:       "go",
				Description: "Public API container",
				Exposes:     []archExposeDTO{{Slug: "payments-contract", Kind: "contract"}},
			},
			{
				ID:          "payments-worker",
				Kind:        "worker",
				Stack:       "go",
				Description: "Async worker container",
			},
		},
		Components: []archComponentDTO{
			{
				ID:          "api",
				ContainerID: "payments-api",
				Description: "HTTP endpoints",
				Packages:    []string{"internal/api"},
				Specs:       []string{"payments-contract"},
			},
			{
				ID:          "worker",
				ContainerID: "payments-worker",
				Description: "Background queue processor",
				Packages:    []string{"internal/worker"},
				Specs:       []string{"worker-spec"},
			},
		},
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "acme/payments-core",
		ProjectID:        "acme",
		DisplayName:      "Payments Core",
		DefaultBranch:    "main",
		Kind:             "service",
		Stack:            "go",
		ArchitectureJSON: rawManifest,
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-c2-filter")

	// 1. C2 view on canonical repo architecture URL has C2 container link filtering C3 and canonical contract link.
	reqC2, _ := http.NewRequest(http.MethodGet, ts.URL+"/acme/payments-core/architecture?view=c2", nil)
	reqC2.AddCookie(cookie)
	respC2, err := http.DefaultClient.Do(reqC2)
	if err != nil {
		t.Fatal(err)
	}
	rawC2, _ := io.ReadAll(respC2.Body)
	respC2.Body.Close()
	bodyC2 := string(rawC2)
	if respC2.StatusCode != http.StatusOK || respC2.Header.Get("Content-Security-Policy") != actionPageCSP {
		t.Fatalf("GET /acme/payments-core/architecture?view=c2 status=%d csp=%q", respC2.StatusCode, respC2.Header.Get("Content-Security-Policy"))
	}
	for _, want := range []string{
		`href="/acme/payments-core/architecture?container=payments-api&amp;view=c3#c3-components"`,
		`href="/acme/payments-core/specs/payments-contract"`,
	} {
		if !strings.Contains(bodyC2, want) {
			t.Fatalf("C2 view missing %q", want)
		}
	}

	// 2. Clicking container payments-api filters C3 view to only api component and shows reset link.
	reqC3, _ := http.NewRequest(http.MethodGet, ts.URL+"/acme/payments-core/architecture?view=c3&container=payments-api", nil)
	reqC3.AddCookie(cookie)
	respC3, err := http.DefaultClient.Do(reqC3)
	if err != nil {
		t.Fatal(err)
	}
	rawC3, _ := io.ReadAll(respC3.Body)
	respC3.Body.Close()
	bodyC3 := string(rawC3)
	if respC3.StatusCode != http.StatusOK {
		t.Fatalf("GET filtered C3 status=%d", respC3.StatusCode)
	}
	for _, want := range []string{
		`Контейнер: payments-api`,
		`data-c3-component="api"`,
		`href="/acme/payments-core/specs/payments-contract"`,
		`Все контейнеры`,
	} {
		if !strings.Contains(bodyC3, want) {
			t.Fatalf("filtered C3 view missing %q", want)
		}
	}
	if strings.Contains(bodyC3, `data-c3-component="worker"`) {
		t.Fatalf("filtered C3 view must exclude components from other containers")
	}
	if strings.Contains(bodyC3, `style="`) {
		t.Fatalf("filtered C3 view must not contain inline style attributes")
	}
}

func TestArchitectureUnassignedC3ShowsConsumingContainers(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-shared",
		Name:      "Dev Shared",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-shared-c3"),
		Active:    true,
	})
	manifest := archManifestDTO{
		RepoID:      "acme/payments-core",
		DisplayName: "Payments Core",
		Kind:        "service",
		Stack:       "go",
		Containers: []archContainerDTO{
			{ID: "payments-api", Kind: "service", Stack: "go"},
			{ID: "payments-worker", Kind: "worker", Stack: "go"},
		},
		Components: []archComponentDTO{
			{
				ID:             "api",
				ContainerID:    "payments-api",
				Packages:       []string{"internal/api"},
				AllowedImports: []string{"shared-store"},
			},
			{
				ID:             "worker",
				ContainerID:    "payments-worker",
				Packages:       []string{"internal/worker"},
				AllowedImports: []string{"shared-store"},
			},
			{
				ID:          "shared-store",
				Description: "Shared persistence library",
				Packages:    []string{"internal/store"},
				Specs:       []string{"data-model"},
			},
		},
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	_, _ = repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "acme/payments-core",
		ProjectID:        "acme",
		DisplayName:      "Payments Core",
		DefaultBranch:    "main",
		Kind:             "service",
		Stack:            "go",
		ArchitectureJSON: rawManifest,
	})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	cookie, _ := actorLoginCookieSession(t, ts, "tok-shared-c3")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/acme/payments-core/architecture?view=c3", nil)
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	body := string(raw)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
	for _, want := range []string{
		`data-c3-component="shared-store"`,
		`принадлежность не объявлена`,
		`Используется контейнерами:`,
		`payments-api`,
		`payments-worker`,
		`href="/acme/payments-core/specs/data-model"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("unassigned C3 view missing %q", want)
		}
	}

	// Verify fail-closed 500 on canonical repo architecture when ListAllRepoDependencies fails.
	failRepo := &countingArchRepo{
		MemoryStore: repo,
		listAllErr:  errors.New("db outage"),
	}
	failRouter, _ := NewRouter(Dependencies{Repo: failRepo, Scanner: scanner})
	failTS := httptest.NewServer(failRouter)
	defer failTS.Close()

	req500, _ := http.NewRequest(http.MethodGet, failTS.URL+"/acme/payments-core/architecture", nil)
	req500.Header.Set("Authorization", "Bearer tok-shared-c3")
	resp500, err := http.DefaultClient.Do(req500)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp500.Body.Close()
	if resp500.StatusCode != http.StatusInternalServerError {
		t.Fatalf("canonical architecture batch error status=%d, want 500", resp500.StatusCode)
	}
}
