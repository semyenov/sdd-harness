package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestRepoRegisterListAndArchitectureGraphDrift(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-dev"),
		Active:    true,
	})

	// Seed approved contract spec for provider riskint/ri-schemas.
	sp, _, err := repo.UpsertSpecForRepo(ctx, "riskint/ri-schemas", "bki-event", "BKI Event", "", "sha-v2", "contract")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ApproveSpecForRepo(ctx, "riskint/ri-schemas", "bki-event", "sha-v2", sp.Revision, "dev-1"); err != nil {
		t.Fatal(err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// Register consumer with stale pinned_sha256="sha-v1" (provider has approved_sha256="sha-v2").
	payload := `{
		"repo_id": "riskint/ri-adapter",
		"display_name": "RI Adapter",
		"default_branch": "develop",
		"kind": "service",
		"stack": "jvm",
		"architecture_sha256": "` + strings.Repeat("a", 64) + `",
		"dependencies": [
			{"provider_repo_id": "riskint/ri-schemas", "contract_slug": "bki-event", "pinned_sha256": "sha-v1"}
		]
	}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/repos/register", bytes.NewBufferString(payload))
	req.Header.Set("Authorization", "Bearer tok-dev")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/repos/register status=%d", resp.StatusCode)
	}
	var regRes struct {
		DriftedCount int `json:"drifted_count"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&regRes); err != nil {
		t.Fatal(err)
	}
	if regRes.DriftedCount != 1 {
		t.Fatalf("expected drifted_count=1, got %d", regRes.DriftedCount)
	}

	// Verify SSE/event publication on repository registration.
	events, err := repo.ListEventsSince(ctx, 0, 50)
	if err != nil {
		t.Fatalf("ListEventsSince: %v", err)
	}
	foundRepoEvent := false
	for _, ev := range events {
		if ev.Kind == contracts.EventContextUpdated && ev.EntityID == "riskint/ri-adapter" {
			foundRepoEvent = true
			if gotRepoID, _ := ev.Payload["repo_id"].(string); gotRepoID != "riskint/ri-adapter" {
				t.Fatalf("expected event payload repo_id=riskint/ri-adapter, got %+v", ev.Payload)
			}
			break
		}
	}
	if !foundRepoEvent {
		t.Fatalf("expected EventContextUpdated for riskint/ri-adapter after POST /api/v1/repos/register, got %+v", events)
	}

	// GET /api/v1/repos
	listReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/repos", nil)
	listReq.Header.Set("Authorization", "Bearer tok-dev")
	listResp, err := http.DefaultClient.Do(listReq)
	if err != nil {
		t.Fatal(err)
	}
	defer listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/repos status=%d", listResp.StatusCode)
	}

	// GET /api/v1/architecture/graph
	graphReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/architecture/graph", nil)
	graphReq.Header.Set("Authorization", "Bearer tok-dev")
	graphResp, err := http.DefaultClient.Do(graphReq)
	if err != nil {
		t.Fatal(err)
	}
	defer graphResp.Body.Close()
	if graphResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/architecture/graph status=%d", graphResp.StatusCode)
	}
	var graph struct {
		Nodes        []store.RepositoryRecord `json:"nodes"`
		Edges        []store.RepoDependency   `json:"edges"`
		DriftedCount int                      `json:"drifted_count"`
		Mermaid      string                   `json:"mermaid"`
	}
	if err := json.NewDecoder(graphResp.Body).Decode(&graph); err != nil {
		t.Fatal(err)
	}
	if len(graph.Nodes) < 2 || len(graph.Edges) != 1 || !graph.Edges[0].Drifted || graph.DriftedCount != 1 {
		t.Fatalf("unexpected graph response: %+v", graph)
	}
	if !strings.Contains(graph.Mermaid, "flowchart LR") || !strings.Contains(graph.Mermaid, "DRIFT: bki-event") {
		t.Fatalf("unexpected mermaid output:\n%s", graph.Mermaid)
	}
}

func TestRepoRegisterSyncsSpecsAndBlocksSecrets(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-dev"),
		Active:    true,
	})
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Valid spec with PII should be redacted, stored under repo_id, and kept in draft (no auto-approve).
	payload := `{
		"repo_id": "MyOrg/Demo-Repo",
		"display_name": "Demo Repo",
		"specs": [
			{
				"slug": "auth-flow",
				"title": "Auth Flow",
				"markdown": "# Auth Flow\n\nContact: ivan.petrov@example.com\n"
			}
		]
	}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/repos/register", bytes.NewBufferString(payload))
	req.Header.Set("Authorization", "Bearer tok-dev")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	sp, err := repo.GetSpecByRepoSlug(ctx, "myorg/demo-repo", "auth-flow")
	if err != nil {
		t.Fatalf("GetSpecByRepoSlug: %v", err)
	}
	if sp.RepoName != "myorg/demo-repo" {
		t.Fatalf("expected repo_name=myorg/demo-repo, got %q", sp.RepoName)
	}
	if sp.Status != contracts.SpecDraft {
		t.Fatalf("expected status=draft without auto-approval, got %q", sp.Status)
	}
	if strings.Contains(sp.BodyText, "ivan.petrov@example.com") {
		t.Fatalf("expected PII to be redacted in spec body, got: %q", sp.BodyText)
	}

	// 2. Spec with secret must fail-closed with 422.
	secretPayload := `{
		"repo_id": "MyOrg/Demo-Repo",
		"specs": [
			{
				"slug": "bad-spec",
				"title": "Bad Spec",
				"markdown": "token = ghp_123456789012345678901234567890123456"
			}
		]
	}`
	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/repos/register", bytes.NewBufferString(secretPayload))
	req2.Header.Set("Authorization", "Bearer tok-dev")
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for secret in spec, got %d", resp2.StatusCode)
	}
}

func TestRepoRegisterMarksExposedSpecsAsContract(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	if err := repo.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleMember,
		TokenHash: store.HashToken("tok-dev-contracts"),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	router, _ := NewRouter(Dependencies{Repo: repo, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Register repo with root exposes and container exposes -> matching specs get spec_kind="contract".
	payload := `{
		"repo_id": "acme/payments-core",
		"display_name": "Payments Core",
		"default_branch": "main",
		"kind": "service",
		"stack": "go",
		"architecture_json": {
			"schema_version": "v1",
			"repo_id": "acme/payments-core",
			"exposes": [
				{"slug": "root-api", "kind": "api"}
			],
			"containers": [
				{
					"id": "payments-api",
					"kind": "service",
					"exposes": [
						{"slug": "action-pages", "kind": "contract"}
					]
				}
			]
		},
		"specs": [
			{"slug": "root-api", "title": "Root API", "markdown": "# Root API\nContract body."},
			{"slug": "action-pages", "title": "Action Pages", "markdown": "# Action Pages\nContract body."},
			{"slug": "internal-guide", "title": "Internal Guide", "markdown": "# Internal Guide\nInternal body."}
		]
	}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/repos/register", bytes.NewBufferString(payload))
	req.Header.Set("Authorization", "Bearer tok-dev-contracts")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /api/v1/repos/register: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	for slug, wantKind := range map[string]string{
		"root-api":       "contract",
		"action-pages":   "contract",
		"internal-guide": "internal",
	} {
		sp, gErr := repo.GetSpecByRepoSlug(ctx, "acme/payments-core", slug)
		if gErr != nil {
			t.Fatalf("GetSpecByRepoSlug(%q): %v", slug, gErr)
		}
		if sp.SpecKind != wantKind {
			t.Fatalf("spec %q SpecKind = %q, want %q", slug, sp.SpecKind, wantKind)
		}
	}

	// 2. Register repo without exposes -> specs default to "internal".
	payloadNoExposes := `{
		"repo_id": "acme/internal-svc",
		"specs": [
			{"slug": "domain-rules", "title": "Domain Rules", "markdown": "# Domain Rules\nInternal spec."}
		]
	}`
	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/repos/register", bytes.NewBufferString(payloadNoExposes))
	req2.Header.Set("Authorization", "Bearer tok-dev-contracts")
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("POST /api/v1/repos/register (no exposes): %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp2.StatusCode)
	}
	sp2, err := repo.GetSpecByRepoSlug(ctx, "acme/internal-svc", "domain-rules")
	if err != nil {
		t.Fatalf("GetSpecByRepoSlug(domain-rules): %v", err)
	}
	if sp2.SpecKind != "internal" {
		t.Fatalf("spec domain-rules SpecKind = %q, want internal", sp2.SpecKind)
	}
}
