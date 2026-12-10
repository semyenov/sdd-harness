package sddmcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sdd-harness/sdd-harness/internal/contextpack"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	sddmcp "github.com/sdd-harness/sdd-harness/internal/mcp"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestProposeNotePersistsRepoIDAndUnifiedDecisionMatching(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	actor := &store.Actor{ID: "actor-1", Name: "Dev", Role: contracts.RoleMember}

	// Seed a team decision under unified project/repo URI.
	_, _, err = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "team:proj-a:org/repo-a:dec-1",
		Zone:        contracts.ZoneTeam,
		VikingURI:   "viking://resources/projects/proj-a/repos/org/repo-a/team/dec-1.md",
		Title:       "Unified Repo Decision",
		BodyText:    "Use strict repo scoping.",
		Provenance:  map[string]any{},
	})
	if err != nil {
		t.Fatalf("UpsertMaterial: %v", err)
	}
	_, _, err = mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:proj-a:org/repo-a:docs/settlement.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/projects/proj-a/repos/org/repo-a/docs/settlement.md",
		Title:       "Settlement Doc",
		BodyText:    "Settlement ledger specification.",
		Provenance:  map[string]any{"path": "internal/settlement/doc.md"},
	})
	if err != nil {
		t.Fatalf("UpsertMaterial confirmed: %v", err)
	}

	handler := sddmcp.NewHandler(mem, nil, scanner)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(sddmcp.WithActor(r.Context(), actor))
		handler.ServeHTTP(w, r)
	}))
	defer ts.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = session.Close() }()

	// 1. sdd_propose_note persists repo_id into proposals.repo_name.
	propRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_propose_note",
		Arguments: map[string]any{
			"repo_id": "org/repo-a",
			"kind":    "note",
			"title":   "Repo Scoped Note",
			"body":    "Body of repo scoped note.",
		},
	})
	if err != nil {
		t.Fatalf("sdd_propose_note: %v", err)
	}
	var propOut struct {
		ProposalID string `json:"proposal_id"`
		RepoID     string `json:"repo_id"`
	}
	rawProp, _ := json.Marshal(propRes.StructuredContent)
	if err := json.Unmarshal(rawProp, &propOut); err != nil {
		t.Fatalf("unmarshal propose_note: %v", err)
	}
	storedProp, err := mem.GetProposal(ctx, propOut.ProposalID)
	if err != nil {
		t.Fatalf("GetProposal: %v", err)
	}
	if storedProp.RepoName != "org/repo-a" {
		t.Fatalf("stored proposal RepoName = %q, want org/repo-a", storedProp.RepoName)
	}

	// 2. sdd_list_decisions matches unified viking://resources/projects/.../repos/<org>/<repo>/...
	decRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_list_decisions",
		Arguments: map[string]any{
			"repo_id": "org/repo-a",
		},
	})
	if err != nil {
		t.Fatalf("sdd_list_decisions: %v", err)
	}
	var decOut struct {
		Decisions []store.MaterialRecord `json:"decisions"`
	}
	rawDec, _ := json.Marshal(decRes.StructuredContent)
	if err := json.Unmarshal(rawDec, &decOut); err != nil {
		t.Fatalf("unmarshal list_decisions: %v", err)
	}
	if len(decOut.Decisions) != 1 || decOut.Decisions[0].Title != "Unified Repo Decision" {
		t.Fatalf("expected 1 unified repo decision, got %+v", decOut.Decisions)
	}

	// 3. sdd_search_context accepts project_id.
	searchRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_search_context",
		Arguments: map[string]any{
			"query":      "settlement",
			"project_id": "proj-a",
		},
	})
	if err != nil {
		t.Fatalf("sdd_search_context: %v", err)
	}
	var searchOut struct {
		Hits []store.SearchHit `json:"hits"`
	}
	rawSearch, _ := json.Marshal(searchRes.StructuredContent)
	if err := json.Unmarshal(rawSearch, &searchOut); err != nil {
		t.Fatalf("unmarshal search_context: %v", err)
	}
	if len(searchOut.Hits) != 1 || searchOut.Hits[0].Title != "Settlement Doc" {
		t.Fatalf("expected 1 project-scoped search hit, got %+v", searchOut.Hits)
	}

	// 4. sdd_get_context_pack accepts project_id, phase, path_scopes.
	packRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_context_pack",
		Arguments: map[string]any{
			"project_id":  "proj-a",
			"repo_id":     "org/repo-a",
			"phase":       "implement",
			"path_scopes": []string{"internal/settlement"},
			"query":       "settlement",
		},
	})
	if err != nil {
		t.Fatalf("sdd_get_context_pack: %v", err)
	}
	var packOut contextpack.Response
	rawPack, _ := json.Marshal(packRes.StructuredContent)
	if err := json.Unmarshal(rawPack, &packOut); err != nil {
		t.Fatalf("unmarshal context_pack: %v", err)
	}
	if len(packOut.Materials) == 0 {
		t.Fatalf("expected non-empty materials from sdd_get_context_pack")
	}
}
