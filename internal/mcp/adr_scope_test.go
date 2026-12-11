package sddmcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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

	// 1. sdd_list_adrs rejects empty or whitespace project_id.
	for _, badProj := range []string{"", "   "} {
		res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "sdd_list_adrs",
			Arguments: map[string]any{"project_id": badProj},
		})
		if callErr == nil && !res.IsError {
			t.Fatalf("expected sdd_list_adrs to reject project_id=%q, got %+v", badProj, res.StructuredContent)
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

	// 4. sdd_list_adrs honors repo_id alias over X-CTX-Repo-ID header.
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

	// 5. sdd_get_adr by id allows platform ADR with empty RepoName under X-CTX-Repo-ID.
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

	// 6. sdd_get_adr by id still enforces project_id on platform ADR.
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

	// 8. sdd_get_adr by source_path requires project_id and source_path, and supports repo_id alias.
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

	getSrcAlias, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "sdd_get_adr",
		Arguments: map[string]any{
			"project_id":  "proj-a",
			"repo_id":     "org/repo-b",
			"source_path": "docs/adr/0001-b.md",
		},
	})
	if err != nil || getSrcAlias.IsError {
		t.Fatalf("expected sdd_get_adr by source_path with repo_id alias to succeed, err=%v res=%+v", err, getSrcAlias)
	}
	gotOut.ADR = contracts.ADR{}
	rawSrcAlias, _ := json.Marshal(getSrcAlias.StructuredContent)
	if err := json.Unmarshal(rawSrcAlias, &gotOut); err != nil {
		t.Fatalf("unmarshal get src alias: %v", err)
	}
	if gotOut.ADR.ID != adrSvcB.ID {
		t.Fatalf("expected adrSvcB %s, got %s", adrSvcB.ID, gotOut.ADR.ID)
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
