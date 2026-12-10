package contextpack_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestAssembleIncludesC4L1ArchitectureOverviewWithDriftAndC3Boundaries(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	archJSON := json.RawMessage(`{
		"schema_version": "v1",
		"repo_id": "org/orders-svc",
		"display_name": "Orders",
		"kind": "service",
		"stack": "go",
		"containers": [
			{
				"id": "orders-api",
				"kind": "service",
				"stack": "go",
				"exposes": [{"slug": "orders-v1", "kind": "api"}],
				"depends_on": [{"provider_repo_id": "org/payments", "contract_slug": "payments-v1"}]
			}
		],
		"components": [
			{
				"id": "contextpack",
				"packages": ["internal/contextpack"],
				"allowed_imports": ["contracts", "openviking", "store"]
			},
			{
				"id": "wire",
				"packages": ["internal/wire"],
				"stdlib_only": true
			}
		]
	}`)

	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "org/payments",
		DisplayName:   "Payments",
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository provider: %v", err)
	}
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "org/orders-svc",
		DisplayName:      "Orders",
		DefaultBranch:    "main",
		Kind:             "service",
		Stack:            "go",
		ArchitectureJSON: archJSON,
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}
	if err := repo.ReplaceRepoDependencies(ctx, "org/orders-svc", []store.RepoDependency{
		{
			ConsumerRepoID: "org/orders-svc",
			ProviderRepoID: "org/payments",
			ContractSlug:   "payments-v1",
			PinnedSHA256:   "aaa111",
			Drifted:        true,
		},
	}); err != nil {
		t.Fatalf("ReplaceRepoDependencies: %v", err)
	}

	pack, err := contextpack.Assemble(ctx, repo, nil, contextpack.Request{
		MaxBytes: 8192,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if pack.ArchitectureOverview == "" {
		t.Fatal("expected non-empty ArchitectureOverview when repositories exist in store")
	}
	for _, want := range []string{
		"C4 L1 Architecture:",
		"Repo: org/orders-svc (service/go)",
		"- orders-api (service/go) exposes=[orders-v1 (api)] depends_on=[org/payments:payments-v1 [DRIFT]]",
		"DependsOn: [org/payments:payments-v1 [DRIFT]]",
		"- contextpack: pkgs=[internal/contextpack] allowed=[contracts, openviking, store]",
		"- wire: pkgs=[internal/wire] allowed=[] stdlib_only",
	} {
		if !strings.Contains(pack.ArchitectureOverview, want) {
			t.Errorf("ArchitectureOverview missing %q\ngot:\n%s", want, pack.ArchitectureOverview)
		}
	}
	if pack.TotalBytes != len(pack.ArchitectureOverview) {
		t.Errorf("expected TotalBytes=%d to account for ArchitectureOverview, got %d", len(pack.ArchitectureOverview), pack.TotalBytes)
	}
}

func TestAssembleRespectsMaxBytesBudgetForC4L1Overview(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	archJSON := json.RawMessage(`{
		"schema_version": "v1",
		"repo_id": "org/big-platform",
		"kind": "platform",
		"stack": "go",
		"containers": [
			{"id": "api-gateway", "kind": "service", "stack": "go", "exposes": [{"slug": "gateway-api", "kind": "api"}]},
			{"id": "worker-pool", "kind": "service", "stack": "go"}
		],
		"components": [
			{"id": "comp-a", "packages": ["internal/compa"], "allowed_imports": ["contracts", "store"]},
			{"id": "comp-b", "packages": ["internal/compb"], "allowed_imports": ["contracts", "store", "comp-a"]},
			{"id": "comp-c", "packages": ["internal/compc"], "allowed_imports": ["contracts", "store", "comp-a", "comp-b"]}
		]
	}`)
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "org/big-platform",
		DefaultBranch:    "main",
		Kind:             "platform",
		Stack:            "go",
		ArchitectureJSON: archJSON,
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	const budget = 160
	pack, err := contextpack.Assemble(ctx, repo, nil, contextpack.Request{
		MaxBytes: budget,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if pack.TotalBytes > budget {
		t.Fatalf("expected TotalBytes <= %d, got %d", budget, pack.TotalBytes)
	}
	if len(pack.ArchitectureOverview) > budget {
		t.Fatalf("expected ArchitectureOverview len <= %d, got %d", budget, len(pack.ArchitectureOverview))
	}
	if !strings.Contains(pack.ArchitectureOverview, "truncated to context budget") {
		t.Fatalf("expected truncated ArchitectureOverview for small budget, got:\n%s", pack.ArchitectureOverview)
	}
}

func TestAssembleIncludesC1ContextAndDescriptions(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	archJSON := json.RawMessage(`{
		"schema_version": "v1",
		"repo_id": "org/ctx-platform",
		"kind": "platform",
		"stack": "go",
		"c1": {
			"system": "CTX",
			"external_actors": ["team-admin", "developer"],
			"external_systems": ["openviking", "postgres-17"]
		},
		"containers": [
			{
				"id": "ctx-hub",
				"kind": "service",
				"stack": "go",
				"description": "HTTP/Huma OpenAPI 3.1 server"
			}
		],
		"components": [
			{
				"id": "contextpack",
				"description": "Hybrid context pack builder",
				"packages": ["internal/contextpack"],
				"allowed_imports": ["contracts", "store"]
			}
		]
	}`)
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "org/ctx-platform",
		DefaultBranch:    "main",
		Kind:             "platform",
		Stack:            "go",
		ArchitectureJSON: archJSON,
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	pack, err := contextpack.Assemble(ctx, repo, nil, contextpack.Request{
		RepoName: "org/ctx-platform",
		MaxBytes: 8192,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	for _, want := range []string{
		"C1 Context: system=CTX actors=[developer, team-admin] external_systems=[openviking, postgres-17]",
		"- ctx-hub (service/go) -- HTTP/Huma OpenAPI 3.1 server",
		"- contextpack: pkgs=[internal/contextpack] allowed=[contracts, store] -- Hybrid context pack builder",
	} {
		if !strings.Contains(pack.ArchitectureOverview, want) {
			t.Errorf("ArchitectureOverview missing %q\ngot:\n%s", want, pack.ArchitectureOverview)
		}
	}
}

func TestAssembleOmitsEmptyC1Context(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	archJSON := json.RawMessage(`{
		"schema_version": "v1",
		"repo_id": "org/minimal",
		"kind": "service",
		"stack": "go"
	}`)
	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "org/minimal",
		DefaultBranch:    "main",
		Kind:             "service",
		Stack:            "go",
		ArchitectureJSON: archJSON,
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	pack, err := contextpack.Assemble(ctx, repo, nil, contextpack.Request{
		RepoName: "org/minimal",
		MaxBytes: 8192,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if strings.Contains(pack.ArchitectureOverview, "C1 Context:") {
		t.Fatalf("expected no C1 Context line when c1 is empty, got:\n%s", pack.ArchitectureOverview)
	}
}
