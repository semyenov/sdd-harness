package sddmcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	sddmcp "github.com/sdd-harness/sdd-harness/internal/mcp"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestMCPADRScopeIsolationAndEffectiveRepoID(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	actor := &store.Actor{ID: "actor-1", Name: "Dev", Role: contracts.RoleMember}

	adrA, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-a",
		Scope:      contracts.ADRScopeService,
		RepoName:   "org/repo-a",
		SourcePath: "docs/adr/0001-a.md",
		Title:      "ADR Repo A",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Decision for repo A",
	})
	if err != nil {
		t.Fatalf("UpsertADR A: %v", err)
	}
	adrB, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-a",
		Scope:      contracts.ADRScopeService,
		RepoName:   "org/repo-b",
		SourcePath: "docs/adr/0001-b.md",
		Title:      "ADR Repo B",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Decision for repo B",
	})
	if err != nil {
		t.Fatalf("UpsertADR B: %v", err)
	}
	adrOtherProj, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-b",
		Scope:      contracts.ADRScopeService,
		RepoName:   "org/repo-a",
		SourcePath: "docs/adr/0001-other.md",
		Title:      "ADR Other Project",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Decision for proj B",
	})
	if err != nil {
		t.Fatalf("UpsertADR other proj: %v", err)
	}

	handler := sddmcp.NewHandler(mem, nil, scanner)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(sddmcp.WithActor(r.Context(), actor))
		r = r.WithContext(sddmcp.WithRepoID(r.Context(), "org/repo-a"))
		handler.ServeHTTP(w, r)
	}))
	defer ts.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = session.Close() }()

	// 1. sdd_list_adrs applies effectiveRepoID from X-CTX-Repo-ID context when repo_name is omitted.
	listRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_list_adrs",
		Arguments: map[string]any{
			"project_id": "proj-a",
		},
	})
	if err != nil {
		t.Fatalf("sdd_list_adrs: %v", err)
	}
	var listOut struct {
		ADRs []contracts.ADR `json:"adrs"`
	}
	rawList, _ := json.Marshal(listRes.StructuredContent)
	if err := json.Unmarshal(rawList, &listOut); err != nil {
		t.Fatalf("unmarshal list_adrs: %v", err)
	}
	if len(listOut.ADRs) != 1 || listOut.ADRs[0].ID != adrA.ID {
		t.Fatalf("expected only adrA (%s) via effectiveRepoID, got %+v", adrA.ID, listOut.ADRs)
	}

	// 2. sdd_get_adr by UUID rejects cross-repo ADR (context repo is org/repo-a, adrB is org/repo-b).
	getCrossRepo, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"id":         adrB.ID,
			"project_id": "proj-a",
		},
	})
	if err == nil && !getCrossRepo.IsError {
		t.Fatalf("expected sdd_get_adr to reject cross-repo UUID %s, got %+v", adrB.ID, getCrossRepo.StructuredContent)
	}

	// 3. sdd_get_adr by UUID rejects cross-project ADR (project_id=proj-a, adrOtherProj is proj-b).
	getCrossProj, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"id":         adrOtherProj.ID,
			"project_id": "proj-a",
		},
	})
	if err == nil && !getCrossProj.IsError {
		t.Fatalf("expected sdd_get_adr to reject cross-project UUID %s, got %+v", adrOtherProj.ID, getCrossProj.StructuredContent)
	}

	// 4. sdd_get_adr by source_path applies effectiveRepoID when repo_name is omitted.
	getBySource, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"project_id":  "proj-a",
			"source_path": "docs/adr/0001-a.md",
		},
	})
	if err != nil || getBySource.IsError {
		t.Fatalf("expected sdd_get_adr by source with effectiveRepoID to succeed, err=%v res=%+v", err, getBySource)
	}
	var gotOut struct {
		ADR contracts.ADR `json:"adr"`
	}
	rawGot, _ := json.Marshal(getBySource.StructuredContent)
	if err := json.Unmarshal(rawGot, &gotOut); err != nil {
		t.Fatalf("unmarshal get_adr: %v", err)
	}
	if gotOut.ADR.ID != adrA.ID {
		t.Fatalf("expected adrA %s, got %s", adrA.ID, gotOut.ADR.ID)
	}
}
