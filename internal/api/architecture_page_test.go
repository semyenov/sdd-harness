package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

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
