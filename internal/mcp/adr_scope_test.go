package sddmcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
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

func TestMCPADRProjectValidationAndPlatformAccess(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	actor := &store.Actor{ID: "actor-1", Name: "Dev", Role: contracts.RoleMember}

	adrSvcA, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-a",
		Scope:      contracts.ADRScopeService,
		RepoName:   "org/repo-a",
		SourcePath: "docs/adr/0001-a.md",
		Title:      "Service ADR A",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Decision for repo A",
	})
	if err != nil {
		t.Fatalf("UpsertADR svc A: %v", err)
	}
	adrSvcB, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-a",
		Scope:      contracts.ADRScopeService,
		RepoName:   "org/repo-b",
		SourcePath: "docs/adr/0001-b.md",
		Title:      "Service ADR B",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Decision for repo B",
	})
	if err != nil {
		t.Fatalf("UpsertADR svc B: %v", err)
	}
	adrPlatA, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-a",
		Scope:      contracts.ADRScopePlatform,
		RepoName:   "",
		SourcePath: "platform/adr/0001-pg17.md",
		Title:      "Platform ADR A",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Use Postgres 17",
	})
	if err != nil {
		t.Fatalf("UpsertADR platform A: %v", err)
	}
	adrPlatBound, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-a",
		Scope:      contracts.ADRScopePlatform,
		RepoName:   "org/platform-repo",
		SourcePath: "platform/adr/0002-mesh.md",
		Title:      "Platform Bound ADR A",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Platform mesh",
	})
	if err != nil {
		t.Fatalf("UpsertADR platform bound: %v", err)
	}
	adrPlatB, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "proj-b",
		Scope:      contracts.ADRScopePlatform,
		RepoName:   "",
		SourcePath: "platform/adr/0001-other.md",
		Title:      "Platform ADR B",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Other project platform ADR",
	})
	if err != nil {
		t.Fatalf("UpsertADR platform B: %v", err)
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

	// 1. sdd_list_adrs rejects empty or whitespace project_id with clear project_id error text.
	for _, badProj := range []string{"", "   "} {
		res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "sdd_list_adrs",
			Arguments: map[string]any{"project_id": badProj},
		})
		if callErr == nil && !res.IsError {
			t.Fatalf("expected sdd_list_adrs to reject project_id=%q, got %+v", badProj, res.StructuredContent)
		}
		rawBad, _ := json.Marshal(res)
		if !strings.Contains(strings.ToLower(string(rawBad)), "project_id") {
			t.Fatalf("expected project_id error text for %q, got %s", badProj, string(rawBad))
		}
	}

	// 2. sdd_list_adrs with scope=platform and no explicit repo does NOT force X-CTX-Repo-ID filter.
	platListRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_list_adrs",
		Arguments: map[string]any{
			"project_id": "proj-a",
			"scope":      "platform",
		},
	})
	if err != nil || platListRes.IsError {
		t.Fatalf("sdd_list_adrs platform: err=%v res=%+v", err, platListRes)
	}
	var listOut struct {
		ADRs []contracts.ADR `json:"adrs"`
	}
	rawPlatList, _ := json.Marshal(platListRes.StructuredContent)
	if err := json.Unmarshal(rawPlatList, &listOut); err != nil {
		t.Fatalf("unmarshal platform list: %v", err)
	}
	if len(listOut.ADRs) != 2 {
		t.Fatalf("expected 2 platform ADRs in proj-a, got %d: %+v", len(listOut.ADRs), listOut.ADRs)
	}
	seenIDs := map[string]bool{}
	for _, a := range listOut.ADRs {
		if a.ProjectID != "proj-a" || a.Scope != contracts.ADRScopePlatform {
			t.Fatalf("unexpected ADR in platform list: %+v", a)
		}
		seenIDs[a.ID] = true
	}
	if !seenIDs[adrPlatA.ID] || !seenIDs[adrPlatBound.ID] || seenIDs[adrPlatB.ID] || seenIDs[adrSvcA.ID] {
		t.Fatalf("platform list mismatch: seen=%+v", seenIDs)
	}

	// 3. sdd_list_adrs with scope=platform and explicit repo_id filters to that repo.
	platRepoRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_list_adrs",
		Arguments: map[string]any{
			"project_id": "proj-a",
			"scope":      "platform",
			"repo_id":    "org/platform-repo",
		},
	})
	if err != nil || platRepoRes.IsError {
		t.Fatalf("sdd_list_adrs platform with explicit repo_id: err=%v res=%+v", err, platRepoRes)
	}
	listOut.ADRs = nil
	rawPlatRepo, _ := json.Marshal(platRepoRes.StructuredContent)
	if err := json.Unmarshal(rawPlatRepo, &listOut); err != nil {
		t.Fatalf("unmarshal platform repo list: %v", err)
	}
	if len(listOut.ADRs) != 1 || listOut.ADRs[0].ID != adrPlatBound.ID {
		t.Fatalf("expected only adrPlatBound (%s), got %+v", adrPlatBound.ID, listOut.ADRs)
	}

	// 4. sdd_list_adrs honors repo_id alias over X-CTX-Repo-ID header, repo_id precedence over repo_name, and repo_name alone.
	repoAliasRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_list_adrs",
		Arguments: map[string]any{
			"project_id": "proj-a",
			"repo_id":    "org/repo-b",
		},
	})
	if err != nil || repoAliasRes.IsError {
		t.Fatalf("sdd_list_adrs repo_id alias: err=%v res=%+v", err, repoAliasRes)
	}
	listOut.ADRs = nil
	rawRepoAlias, _ := json.Marshal(repoAliasRes.StructuredContent)
	if err := json.Unmarshal(rawRepoAlias, &listOut); err != nil {
		t.Fatalf("unmarshal repo_id alias list: %v", err)
	}
	if len(listOut.ADRs) != 1 || listOut.ADRs[0].ID != adrSvcB.ID {
		t.Fatalf("expected only adrSvcB (%s) via repo_id alias, got %+v", adrSvcB.ID, listOut.ADRs)
	}

	precedenceRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_list_adrs",
		Arguments: map[string]any{
			"project_id": "proj-a",
			"repo_id":    "org/repo-b",
			"repo_name":  "org/repo-a",
		},
	})
	if err != nil || precedenceRes.IsError {
		t.Fatalf("sdd_list_adrs repo_id precedence: err=%v res=%+v", err, precedenceRes)
	}
	listOut.ADRs = nil
	rawPrec, _ := json.Marshal(precedenceRes.StructuredContent)
	if err := json.Unmarshal(rawPrec, &listOut); err != nil {
		t.Fatalf("unmarshal repo_id precedence list: %v", err)
	}
	if len(listOut.ADRs) != 1 || listOut.ADRs[0].ID != adrSvcB.ID {
		t.Fatalf("expected repo_id to take precedence over repo_name, got %+v", listOut.ADRs)
	}

	repoNameOnlyRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_list_adrs",
		Arguments: map[string]any{
			"project_id": "proj-a",
			"repo_name":  "org/repo-b",
		},
	})
	if err != nil || repoNameOnlyRes.IsError {
		t.Fatalf("sdd_list_adrs repo_name alone: err=%v res=%+v", err, repoNameOnlyRes)
	}
	listOut.ADRs = nil
	rawRepoNameOnly, _ := json.Marshal(repoNameOnlyRes.StructuredContent)
	if err := json.Unmarshal(rawRepoNameOnly, &listOut); err != nil {
		t.Fatalf("unmarshal repo_name alone list: %v", err)
	}
	if len(listOut.ADRs) != 1 || listOut.ADRs[0].ID != adrSvcB.ID {
		t.Fatalf("expected only adrSvcB via repo_name alone, got %+v", listOut.ADRs)
	}

	// 5. sdd_get_adr by id allows platform ADR with empty RepoName under X-CTX-Repo-ID when project_id matches.
	getPlatA, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"id":         adrPlatA.ID,
			"project_id": "proj-a",
		},
	})
	if err != nil || getPlatA.IsError {
		t.Fatalf("expected sdd_get_adr to allow platform ADR with empty RepoName under X-CTX-Repo-ID, err=%v res=%+v", err, getPlatA)
	}
	var gotOut struct {
		ADR contracts.ADR `json:"adr"`
	}
	rawPlatA, _ := json.Marshal(getPlatA.StructuredContent)
	if err := json.Unmarshal(rawPlatA, &gotOut); err != nil {
		t.Fatalf("unmarshal get plat A: %v", err)
	}
	if gotOut.ADR.ID != adrPlatA.ID {
		t.Fatalf("expected adrPlatA %s, got %s", adrPlatA.ID, gotOut.ADR.ID)
	}

	// 6. sdd_get_adr by id enforces project_id on platform ADR and rejects omitted project_id under X-CTX-Repo-ID.
	getPlatCrossProj, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"id":         adrPlatB.ID,
			"project_id": "proj-a",
		},
	})
	if err == nil && !getPlatCrossProj.IsError {
		t.Fatalf("expected sdd_get_adr to reject cross-project platform ADR %s, got %+v", adrPlatB.ID, getPlatCrossProj.StructuredContent)
	}
	rawPlatCrossProj, _ := json.Marshal(getPlatCrossProj)
	if !strings.Contains(strings.ToLower(string(rawPlatCrossProj)), "not found") || strings.Contains(string(rawPlatCrossProj), "Other project platform ADR") {
		t.Fatalf("expected not found without body leak for cross-project platform ADR, got %s", string(rawPlatCrossProj))
	}

	getPlatOmittedProj, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"id": adrPlatB.ID,
		},
	})
	if err == nil && !getPlatOmittedProj.IsError {
		t.Fatalf("expected sdd_get_adr with omitted project_id to reject cross-project unbound platform ADR %s, got %+v", adrPlatB.ID, getPlatOmittedProj.StructuredContent)
	}
	rawPlatOmittedProj, _ := json.Marshal(getPlatOmittedProj)
	if !strings.Contains(strings.ToLower(string(rawPlatOmittedProj)), "not found") || strings.Contains(string(rawPlatOmittedProj), "Other project platform ADR") {
		t.Fatalf("expected not found without body leak when project_id omitted, got %s", string(rawPlatOmittedProj))
	}

	// 6b. Bound platform ADR (non-empty RepoName) is rejected under mismatched X-CTX-Repo-ID and succeeds with explicit repo_id.
	getBoundMismatch, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"id":         adrPlatBound.ID,
			"project_id": "proj-a",
		},
	})
	if err == nil && !getBoundMismatch.IsError {
		t.Fatalf("expected bound platform ADR under mismatched X-CTX-Repo-ID to fail, got %+v", getBoundMismatch.StructuredContent)
	}
	rawBoundMismatch, _ := json.Marshal(getBoundMismatch)
	if !strings.Contains(strings.ToLower(string(rawBoundMismatch)), "not found") || strings.Contains(string(rawBoundMismatch), "Platform mesh") {
		t.Fatalf("expected not found without body leak for bound platform ADR mismatch, got %s", string(rawBoundMismatch))
	}

	getBoundExplicit, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"id":         adrPlatBound.ID,
			"project_id": "proj-a",
			"repo_id":    "org/platform-repo",
		},
	})
	if err != nil || getBoundExplicit.IsError {
		t.Fatalf("expected bound platform ADR with explicit repo_id to succeed, err=%v res=%+v", err, getBoundExplicit)
	}

	// 6c. Cross-repo service ADR rejection returns not found without body leak.
	getSvcCrossRepo, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"id":         adrSvcB.ID,
			"project_id": "proj-a",
		},
	})
	if err == nil && !getSvcCrossRepo.IsError {
		t.Fatalf("expected cross-repo service ADR to fail, got %+v", getSvcCrossRepo.StructuredContent)
	}
	rawSvcCrossRepo, _ := json.Marshal(getSvcCrossRepo)
	if !strings.Contains(strings.ToLower(string(rawSvcCrossRepo)), "not found") || strings.Contains(string(rawSvcCrossRepo), "Decision for repo B") {
		t.Fatalf("expected not found without body leak for cross-repo service ADR, got %s", string(rawSvcCrossRepo))
	}

	// 7. sdd_get_adr by id with explicit mismatched repo_id rejects platform ADR with empty RepoName.
	getPlatExplicitRepo, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"id":         adrPlatA.ID,
			"project_id": "proj-a",
			"repo_id":    "org/repo-b",
		},
	})
	if err == nil && !getPlatExplicitRepo.IsError {
		t.Fatalf("expected sdd_get_adr with explicit repo_id mismatch to fail, got %+v", getPlatExplicitRepo.StructuredContent)
	}

	// 8. sdd_get_adr by source_path requires project_id and source_path, supports repo_id alias, repo_id precedence, and repo_name alone.
	getSrcNoProj, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"source_path": "docs/adr/0001-a.md",
		},
	})
	if err == nil && !getSrcNoProj.IsError {
		t.Fatalf("expected sdd_get_adr by source_path without project_id to fail, got %+v", getSrcNoProj.StructuredContent)
	}
	rawNoProj, _ := json.Marshal(getSrcNoProj)
	if !strings.Contains(strings.ToLower(string(rawNoProj)), "project_id") {
		t.Fatalf("expected project_id error message, got %s", string(rawNoProj))
	}

	getEmptyArgs, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "sdd_get_adr",
		Arguments: map[string]any{"project_id": "proj-a"},
	})
	if err == nil && !getEmptyArgs.IsError {
		t.Fatalf("expected sdd_get_adr with neither id nor source_path to fail, got %+v", getEmptyArgs.StructuredContent)
	}

	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{
			name: "repo_id alias",
			args: map[string]any{"project_id": "proj-a", "repo_id": "org/repo-b", "source_path": "docs/adr/0001-b.md"},
		},
		{
			name: "repo_id precedes repo_name",
			args: map[string]any{"project_id": "proj-a", "repo_id": "org/repo-b", "repo_name": "org/repo-a", "source_path": "docs/adr/0001-b.md"},
		},
		{
			name: "repo_name alone",
			args: map[string]any{"project_id": "proj-a", "repo_name": "org/repo-b", "source_path": "docs/adr/0001-b.md"},
		},
	} {
		getSrcRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "sdd_get_adr",
			Arguments: tc.args,
		})
		if err != nil || getSrcRes.IsError {
			t.Fatalf("expected sdd_get_adr by source_path (%s) to succeed, err=%v res=%+v", tc.name, err, getSrcRes)
		}
		gotOut.ADR = contracts.ADR{}
		rawSrcRes, _ := json.Marshal(getSrcRes.StructuredContent)
		if err := json.Unmarshal(rawSrcRes, &gotOut); err != nil {
			t.Fatalf("unmarshal get src (%s): %v", tc.name, err)
		}
		if gotOut.ADR.ID != adrSvcB.ID {
			t.Fatalf("(%s) expected adrSvcB %s, got %s", tc.name, adrSvcB.ID, gotOut.ADR.ID)
		}
	}
}

func TestMCPADRLimitClamping(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	actor := &store.Actor{ID: "actor-1", Name: "Dev", Role: contracts.RoleMember}

	for i := range 105 {
		if _, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
			ProjectID:  "proj-a",
			Scope:      contracts.ADRScopeService,
			RepoName:   "org/repo-a",
			SourcePath: fmt.Sprintf("docs/adr/%04d-adr.md", i+1),
			Title:      fmt.Sprintf("ADR %d", i+1),
			Status:     contracts.ADRStatusAccepted,
			BodyMD:     "Decision body",
		}); err != nil {
			t.Fatalf("UpsertADR %d: %v", i, err)
		}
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

	cases := []struct {
		name      string
		limitArg  any
		wantCount int
	}{
		{name: "omitted defaults to 20", limitArg: nil, wantCount: 20},
		{name: "zero defaults to 20", limitArg: 0, wantCount: 20},
		{name: "negative defaults to 20", limitArg: -5, wantCount: 20},
		{name: "exact default boundary 20", limitArg: 20, wantCount: 20},
		{name: "exact max boundary 100", limitArg: 100, wantCount: 100},
		{name: "above max boundary 101 clamps to 100", limitArg: 101, wantCount: 100},
		{name: "oversized clamps to 100", limitArg: 500, wantCount: 100},
		{name: "valid limit preserved", limitArg: 7, wantCount: 7},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := map[string]any{"project_id": "proj-a"}
			if tc.limitArg != nil {
				args["limit"] = tc.limitArg
			}
			res, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "sdd_list_adrs",
				Arguments: args,
			})
			if err != nil || res.IsError {
				t.Fatalf("sdd_list_adrs (%s): err=%v res=%+v", tc.name, err, res)
			}
			var out struct {
				ADRs []contracts.ADR `json:"adrs"`
			}
			raw, _ := json.Marshal(res.StructuredContent)
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if len(out.ADRs) != tc.wantCount {
				t.Fatalf("got %d ADRs, want %d", len(out.ADRs), tc.wantCount)
			}
		})
	}
}

func TestMemoryStore_ADRs_LinkIsolationAndSearchParity(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	adrA, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "project-a",
		Scope:      contracts.ADRScopeService,
		RepoName:   "service-one",
		SourcePath: "docs/adr/0001-alpha.md",
		TicketKey:  "SDD-777",
		Title:      `100% coverage for a_b path\dir`,
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Alpha body",
	})
	if err != nil {
		t.Fatalf("UpsertADR adrA: %v", err)
	}
	adrA2, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "project-a",
		Scope:      contracts.ADRScopeService,
		RepoName:   "service-one",
		SourcePath: "docs/adr/0002-beta.md",
		TicketKey:  "SDD-888",
		Title:      "1000 coverage for axb pathXdir",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Beta body",
	})
	if err != nil {
		t.Fatalf("UpsertADR adrA2: %v", err)
	}
	adrB, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:  "project-b",
		Scope:      contracts.ADRScopeService,
		RepoName:   "service-two",
		SourcePath: "docs/adr/0001-other.md",
		Title:      "Other Project ADR",
		Status:     contracts.ADRStatusAccepted,
		BodyMD:     "Other body",
	})
	if err != nil {
		t.Fatalf("UpsertADR adrB: %v", err)
	}

	// Cross-project link rejection and missing/malformed UUID handling.
	if _, err := mem.CreateADRLink(ctx, adrA.ID, adrB.ID, contracts.ADRLinkRelatesTo); err == nil || !strings.Contains(err.Error(), "cannot link ADRs across different projects") {
		t.Fatalf("expected cross-project link rejection, got %v", err)
	}
	if _, err := mem.CreateADRLink(ctx, adrA.ID, uuid.NewString(), contracts.ADRLinkRelatesTo); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing target, got %v", err)
	}
	if _, err := mem.CreateADRLink(ctx, "not-a-uuid", adrA.ID, contracts.ADRLinkRelatesTo); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for malformed UUID, got %v", err)
	}

	// Duplicate CreateADRLink idempotency and uppercase/whitespace DeleteADRLink & ListADRLinks parity.
	if _, err := mem.CreateADRLink(ctx, adrA.ID, adrA2.ID, contracts.ADRLinkRelatesTo); err != nil {
		t.Fatalf("CreateADRLink first: %v", err)
	}
	if _, err := mem.CreateADRLink(ctx, strings.ToUpper(adrA.ID), strings.ToUpper(adrA2.ID), contracts.ADRLinkRelatesTo); err != nil {
		t.Fatalf("CreateADRLink duplicate uppercase: %v", err)
	}
	out, in, err := mem.ListADRLinks(ctx, " "+strings.ToUpper(adrA.ID)+" ")
	if err != nil || len(out) != 1 || len(in) != 0 {
		t.Fatalf("ListADRLinks uppercase: err=%v out=%+v in=%+v", err, out, in)
	}
	badOut, badIn, err := mem.ListADRLinks(ctx, "not-a-uuid")
	if err != nil || len(badOut) != 0 || len(badIn) != 0 {
		t.Fatalf("ListADRLinks invalid UUID: err=%v out=%+v in=%+v", err, badOut, badIn)
	}
	deleted, err := mem.DeleteADRLink(ctx, "not-a-uuid", adrA2.ID, contracts.ADRLinkRelatesTo)
	if err != nil || deleted {
		t.Fatalf("DeleteADRLink invalid UUID: deleted=%v err=%v", deleted, err)
	}
	deleted, err = mem.DeleteADRLink(ctx, strings.ToUpper(adrA.ID), strings.ToUpper(adrA2.ID), contracts.ADRLinkRelatesTo)
	if err != nil || !deleted {
		t.Fatalf("DeleteADRLink uppercase UUID: deleted=%v err=%v", deleted, err)
	}

	// TicketKey and literal wildcard/backslash search parity.
	for _, q := range []string{"sdd-777", "100%", "a_b", `path\dir`} {
		list, err := mem.ListADRs(ctx, contracts.ADRFilter{ProjectID: "project-a", Query: q})
		if err != nil {
			t.Fatalf("ListADRs %q: %v", q, err)
		}
		if len(list) != 1 || list[0].ID != adrA.ID {
			t.Fatalf("ListADRs %q: expected only adrA, got %+v", q, list)
		}
	}
}
