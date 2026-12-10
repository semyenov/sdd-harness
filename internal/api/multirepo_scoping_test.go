package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestSpecsPageRepoScopingAndSlugCollision(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-specs"),
		Active:    true,
	}); err != nil {
		t.Fatalf("upsert actor: %v", err)
	}
	rawToken := "tok-specs"

	matA, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "repos/service-a/specs/auth",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/service-a/specs/auth/spec.md",
		Title:       "Auth A",
		BodyText:    "# Auth A\n\nService A auth rules.",
	})
	if err != nil {
		t.Fatalf("upsert matA: %v", err)
	}
	if _, _, err := mem.UpsertSpecForRepo(ctx, "service-a", "auth", "Auth A", matA.ID, matA.BlobSHA256, "capability"); err != nil {
		t.Fatalf("upsert spec A: %v", err)
	}

	matB, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "repos/service-b/specs/auth",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/service-b/specs/auth/spec.md",
		Title:       "Auth B",
		BodyText:    "# Auth B\n\nService B auth rules.",
	})
	if err != nil {
		t.Fatalf("upsert matB: %v", err)
	}
	if _, _, err := mem.UpsertSpecForRepo(ctx, "service-b", "auth", "Auth B", matB.ID, matB.BlobSHA256, "capability"); err != nil {
		t.Fatalf("upsert spec B: %v", err)
	}

	matLegacy, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "specs/legacy-core",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/specs/legacy-core/spec.md",
		Title:       "Legacy Core",
		BodyText:    "# Legacy Core\n\nLegacy spec.",
	})
	if err != nil {
		t.Fatalf("upsert matLegacy: %v", err)
	}
	if _, _, err := mem.UpsertSpec(ctx, "legacy-core", "Legacy Core", matLegacy.ID, matLegacy.BlobSHA256); err != nil {
		t.Fatalf("upsert legacy spec: %v", err)
	}

	srv, _ := NewRouter(Dependencies{Repo: mem})

	// Scenario 1: GET /specs?repo=service-a returns only service-a specs and preserves repo=service-a in links.
	req := httptest.NewRequest(http.MethodGet, "/specs?repo=service-a", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /specs?repo=service-a status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Auth A") {
		t.Fatalf("expected Auth A in filtered /specs response")
	}
	if strings.Contains(body, "Auth B") || strings.Contains(body, "Legacy Core") {
		t.Fatalf("expected Auth B and Legacy Core to be excluded from /specs?repo=service-a")
	}
	if !strings.Contains(body, "/specs/auth?repo=service-a") {
		t.Fatalf("expected spec detail link to contain ?repo=service-a")
	}
	if !strings.Contains(body, "repo=service-a&amp;status=approved") && !strings.Contains(body, "status=approved&amp;repo=service-a") {
		t.Fatalf("expected status tab links to preserve repo=service-a")
	}

	// Scenario 2: GET /specs without repo shows all specs across all repos and repo badges.
	reqAll := httptest.NewRequest(http.MethodGet, "/specs", nil)
	reqAll.Header.Set("Authorization", "Bearer "+rawToken)
	recAll := httptest.NewRecorder()
	srv.ServeHTTP(recAll, reqAll)
	if recAll.Code != http.StatusOK {
		t.Fatalf("GET /specs status = %d, want 200", recAll.Code)
	}
	bodyAll := recAll.Body.String()
	for _, want := range []string{"Auth A", "Auth B", "Legacy Core", "service-a", "service-b"} {
		if !strings.Contains(bodyAll, want) {
			t.Fatalf("expected %q in unfiltered /specs response", want)
		}
	}

	// Scenario 3: GET /specs/auth?repo=service-b resolves service-b spec without colliding with service-a.
	reqDetail := httptest.NewRequest(http.MethodGet, "/specs/auth?repo=service-b", nil)
	reqDetail.Header.Set("Authorization", "Bearer "+rawToken)
	recDetail := httptest.NewRecorder()
	srv.ServeHTTP(recDetail, reqDetail)
	if recDetail.Code != http.StatusOK {
		t.Fatalf("GET /specs/auth?repo=service-b status = %d, want 200", recDetail.Code)
	}
	bodyDetail := recDetail.Body.String()
	if !strings.Contains(bodyDetail, "Service B auth rules.") {
		t.Fatalf("expected Service B body in /specs/auth?repo=service-b")
	}
	if strings.Contains(bodyDetail, "Service A auth rules.") {
		t.Fatalf("unexpected Service A body in /specs/auth?repo=service-b")
	}
	if !strings.Contains(bodyDetail, "/specs?repo=service-b") {
		t.Fatalf("expected back link to /specs?repo=service-b")
	}
}

func TestArchitecturePageRepoScoping(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-specs"),
		Active:    true,
	}); err != nil {
		t.Fatalf("upsert actor: %v", err)
	}
	rawToken := "tok-specs"

	archA := `{"version":1,"repo_id":"service-a","containers":[{"id":"api-a","kind":"service","stack":"go"}],"components":[{"id":"core-a","packages":["internal/core"]}]}`
	archB := `{"version":1,"repo_id":"service-b","containers":[{"id":"api-b","kind":"service","stack":"go"}],"components":[{"id":"core-b","packages":["internal/b"]}]}`
	archC := `{"version":1,"repo_id":"service-c","containers":[{"id":"api-c","kind":"service","stack":"go"}],"components":[{"id":"core-c","packages":["internal/c"]}]}`

	for _, r := range []store.RepositoryRecord{
		{RepoID: "service-a", DisplayName: "Service A", Kind: "service", Stack: "go", ArchitectureJSON: []byte(archA)},
		{RepoID: "service-b", DisplayName: "Service B", Kind: "service", Stack: "go", ArchitectureJSON: []byte(archB)},
		{RepoID: "service-c", DisplayName: "Service C", Kind: "service", Stack: "go", ArchitectureJSON: []byte(archC)},
	} {
		if _, err := mem.UpsertRepository(ctx, r); err != nil {
			t.Fatalf("upsert repo %s: %v", r.RepoID, err)
		}
	}
	if err := mem.ReplaceRepoDependencies(ctx, "service-a", []store.RepoDependency{
		{ConsumerRepoID: "service-a", ProviderRepoID: "service-b", ContractSlug: "payments"},
	}); err != nil {
		t.Fatalf("replace deps: %v", err)
	}

	srv, _ := NewRouter(Dependencies{Repo: mem})
	req := httptest.NewRequest(http.MethodGet, "/architecture?repo=service-a", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /architecture?repo=service-a status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Service A") {
		t.Fatalf("expected Service A in scoped /architecture")
	}
	if strings.Contains(body, "Service C") {
		t.Fatalf("expected unrelated Service C card to be excluded from /architecture?repo=service-a")
	}
	if !strings.Contains(body, "/specs?repo=service-a") {
		t.Fatalf("expected link to /specs?repo=service-a")
	}
	if !strings.Contains(body, "repo=service-a") {
		t.Fatalf("expected view links to preserve repo=service-a")
	}
}
