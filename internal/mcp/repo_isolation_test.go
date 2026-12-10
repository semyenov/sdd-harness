package sddmcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	sddmcp "github.com/sdd-harness/sdd-harness/internal/mcp"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func callMCPTool(t *testing.T, handler http.Handler, actor *store.Actor, headerRepoID, toolName string, args map[string]any) (int, string) {
	t.Helper()
	rpc := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	}
	raw, _ := json.Marshal(rpc)
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if headerRepoID != "" {
		req.Header.Set(sddmcp.HeaderRepoID, headerRepoID)
	}
	if actor != nil {
		req = req.WithContext(sddmcp.WithActor(req.Context(), actor))
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestMCPStrictTwoRepoIsolationAllFiveTools(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	actor := &store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, Active: true}
	_ = repo.UpsertActor(ctx, *actor)

	// Материалы confirmed и team для двух репозиториев по общему слову "token".
	matAlpha, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "repos/repo-alpha/docs/token.md",
		Title:       "Alpha Token Guide",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/repo-alpha/docs/token.md",
		BodyText:    "Alpha token rotation flow",
		Provenance:  map[string]any{"repo_id": "repo-alpha"},
	})
	if err != nil {
		t.Fatalf("UpsertMaterial alpha confirmed: %v", err)
	}
	matBeta, _, err := repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "repos/repo-beta/docs/token.md",
		Title:       "Beta Token Guide",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/repo-beta/docs/token.md",
		BodyText:    "Beta token rotation flow",
		Provenance:  map[string]any{"repo_id": "repo-beta"},
	})
	if err != nil {
		t.Fatalf("UpsertMaterial beta confirmed: %v", err)
	}
	_, _, err = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "repos/repo-alpha/team/decision-token.md",
		Title:       "Alpha Token Decision",
		Zone:        contracts.ZoneTeam,
		VikingURI:   "viking://resources/repos/repo-alpha/team/decision-token.md",
		BodyText:    "Alpha team decision about token",
		Provenance:  map[string]any{"repo_id": "repo-alpha"},
	})
	if err != nil {
		t.Fatalf("UpsertMaterial alpha team: %v", err)
	}
	_, _, err = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "repos/repo-beta/team/decision-token.md",
		Title:       "Beta Token Decision",
		Zone:        contracts.ZoneTeam,
		VikingURI:   "viking://resources/repos/repo-beta/team/decision-token.md",
		BodyText:    "Beta team decision about token",
		Provenance:  map[string]any{"repo_id": "repo-beta"},
	})
	if err != nil {
		t.Fatalf("UpsertMaterial beta team: %v", err)
	}

	// Две одноименные спецификации "auth" в разных репозиториях.
	_, _, err = repo.UpsertSpecForRepo(ctx, "repo-alpha", "auth", "Alpha Auth Spec", matAlpha.ID, matAlpha.BlobSHA256, "capability")
	if err != nil {
		t.Fatalf("UpsertSpecForRepo alpha: %v", err)
	}
	_, _, err = repo.UpsertSpecForRepo(ctx, "repo-beta", "auth", "Beta Auth Spec", matBeta.ID, matBeta.BlobSHA256, "capability")
	if err != nil {
		t.Fatalf("UpsertSpecForRepo beta: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	h := sddmcp.NewHandler(repo, nil, scanner)

	// 1. sdd_get_spec: явный repo_id и fallback на X-CTX-Repo-ID.
	_, bodySpecBeta := callMCPTool(t, h, actor, "repo-alpha", "sdd_get_spec", map[string]any{
		"slug":    "auth",
		"repo_id": "repo-beta",
	})
	if !strings.Contains(bodySpecBeta, "Beta Auth Spec") || strings.Contains(bodySpecBeta, "Alpha Auth Spec") {
		t.Fatalf("sdd_get_spec explicit repo_id failed: %s", bodySpecBeta)
	}
	_, bodySpecAlpha := callMCPTool(t, h, actor, "repo-alpha", "sdd_get_spec", map[string]any{
		"slug": "auth",
	})
	if !strings.Contains(bodySpecAlpha, "Alpha Auth Spec") || strings.Contains(bodySpecAlpha, "Beta Auth Spec") {
		t.Fatalf("sdd_get_spec header fallback failed: %s", bodySpecAlpha)
	}

	// 2. sdd_search_context: fallback на X-CTX-Repo-ID изолирует repo-beta.
	_, bodySearch := callMCPTool(t, h, actor, "repo-alpha", "sdd_search_context", map[string]any{
		"query": "token",
		"mode":  "fts",
	})
	if !strings.Contains(bodySearch, "Alpha Token") || strings.Contains(bodySearch, "Beta Token") {
		t.Fatalf("sdd_search_context isolation failed: %s", bodySearch)
	}

	// 3. sdd_list_decisions: fallback на X-CTX-Repo-ID изолирует repo-beta.
	_, bodyDecisions := callMCPTool(t, h, actor, "repo-alpha", "sdd_list_decisions", map[string]any{})
	if !strings.Contains(bodyDecisions, "Alpha Token Decision") || strings.Contains(bodyDecisions, "Beta Token Decision") {
		t.Fatalf("sdd_list_decisions isolation failed: %s", bodyDecisions)
	}

	// 4. sdd_get_context_pack: fallback на X-CTX-Repo-ID изолирует repo-beta.
	_, bodyPack := callMCPTool(t, h, actor, "repo-alpha", "sdd_get_context_pack", map[string]any{
		"query":     "token",
		"spec_slug": "auth",
	})
	if !strings.Contains(bodyPack, "Alpha Auth Spec") || !strings.Contains(bodyPack, "Alpha Token") || strings.Contains(bodyPack, "Beta Token") || strings.Contains(bodyPack, "Beta Auth Spec") {
		t.Fatalf("sdd_get_context_pack isolation failed: %s", bodyPack)
	}

	// 5. sdd_propose_note: header fallback и приоритет явного repo_id.
	_, bodyPropHeader := callMCPTool(t, h, actor, "repo-alpha", "sdd_propose_note", map[string]any{
		"title": "Alpha note",
		"body":  "Scoped via header",
	})
	if strings.Contains(bodyPropHeader, `"isError":true`) || !strings.Contains(bodyPropHeader, `"repo_id":"repo-alpha"`) {
		t.Fatalf("sdd_propose_note header fallback failed: %s", bodyPropHeader)
	}
	_, bodyPropExplicit := callMCPTool(t, h, actor, "repo-alpha", "sdd_propose_note", map[string]any{
		"repo_id": "repo-beta",
		"title":   "Beta note",
		"body":    "Scoped via explicit arg",
	})
	if strings.Contains(bodyPropExplicit, `"isError":true`) || !strings.Contains(bodyPropExplicit, `"repo_id":"repo-beta"`) {
		t.Fatalf("sdd_propose_note explicit repo_id failed: %s", bodyPropExplicit)
	}
}
