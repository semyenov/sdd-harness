package contextpack_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestContextPackArchL1IncludesContainerAndSpecs(t *testing.T) {
	repo := store.NewMemoryStore()
	ctx := context.Background()

	archJSON := json.RawMessage(`{
		"schema_version": "v1",
		"repo_id": "semyenov/sdd-harness",
		"display_name": "CTX",
		"kind": "platform",
		"stack": "go",
		"containers": [
			{"id": "ctx-hub", "kind": "service", "stack": "go"}
		],
		"components": [
			{
				"id": "api",
				"container_id": "ctx-hub",
				"packages": ["internal/api"],
				"specs": ["web-ui-and-design-system", "action-pages", "action-pages"],
				"allowed_imports": ["store"],
				"description": "HTTP API and SSR"
			},
			{
				"id": "store",
				"packages": ["internal/store"],
				"specs": ["team-hub-and-auth"],
				"description": "Shared persistence"
			}
		]
	}`)

	if _, err := repo.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:           "semyenov/sdd-harness",
		DisplayName:      "CTX",
		DefaultBranch:    "main",
		Kind:             "platform",
		Stack:            "go",
		ArchitectureJSON: archJSON,
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	pack, err := contextpack.Assemble(ctx, repo, nil, contextpack.Request{
		RepoName: "semyenov/sdd-harness",
		MaxBytes: 8192,
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}

	wantAPI := "- api: container=ctx-hub pkgs=[internal/api] allowed=[store] specs=[action-pages, web-ui-and-design-system] -- HTTP API and SSR"
	if !strings.Contains(pack.ArchitectureOverview, wantAPI) {
		t.Errorf("ArchitectureOverview missing %q\ngot:\n%s", wantAPI, pack.ArchitectureOverview)
	}

	wantStore := "- store: pkgs=[internal/store] allowed=[] specs=[team-hub-and-auth] -- Shared persistence"
	if !strings.Contains(pack.ArchitectureOverview, wantStore) {
		t.Errorf("ArchitectureOverview missing %q\ngot:\n%s", wantStore, pack.ArchitectureOverview)
	}
	if strings.Contains(pack.ArchitectureOverview, "- store: container=") {
		t.Errorf("shared component without container_id must not render empty container= attribute\ngot:\n%s", pack.ArchitectureOverview)
	}
}
