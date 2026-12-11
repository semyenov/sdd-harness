package sddmcp_test

import (
	"bytes"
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

func callMCPPropose(t *testing.T, handler http.Handler, actor *store.Actor, title, body string) (int, string) {
	t.Helper()
	rpc := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "sdd_propose_note",
			"arguments": map[string]any{
				"title": title,
				"body":  body,
			},
		},
	}
	raw, _ := json.Marshal(rpc)
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req = req.WithContext(sddmcp.WithActor(req.Context(), actor))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestMCPProposeNoteFailClosedTitleAndNilScanner(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	actor := &store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, Active: true}
	_ = repo.UpsertActor(ctx, *actor)

	// 1. nil scanner -> fail-closed отказ, предложение не сохраняется.
	hNil := sddmcp.NewHandler(repo, nil, nil)
	_, respNil := callMCPPropose(t, hNil, actor, "Clean title", "Clean body")
	if !strings.Contains(respNil, "scanner unavailable") && !strings.Contains(respNil, `"isError":true`) {
		t.Fatalf("expected fail-closed error with nil scanner, got: %s", respNil)
	}
	if props, _ := repo.ListProposals(ctx, ""); len(props) != 0 {
		t.Fatalf("expected 0 proposals with nil scanner, got %d", len(props))
	}

	// 2. Секрет в Title -> fail-closed отказ, предложение не сохраняется.
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	hScan := sddmcp.NewHandler(repo, nil, scanner)
	_, respSecret := callMCPPropose(t, hScan, actor, "Token Bearer abcdefghijklmnopqrstuvwxyz1234", "Clean body")
	if !strings.Contains(respSecret, "secret detected in title") && !strings.Contains(respSecret, `"isError":true`) {
		t.Fatalf("expected secret-in-title rejection, got: %s", respSecret)
	}
	if props, _ := repo.ListProposals(ctx, ""); len(props) != 0 {
		t.Fatalf("expected 0 proposals when title contains secret, got %d", len(props))
	}

	// 3. PII в Title маскируется, а чистые Title и Body сохраняются.
	_, respOK := callMCPPropose(t, hScan, actor, "Use PG17 (contact user@example.com)", "Clean decision body")
	if strings.Contains(respOK, `"isError":true`) {
		t.Fatalf("expected proposal with PII in title to mask and succeed, got: %s", respOK)
	}
	props, _ := repo.ListProposals(ctx, "")
	if len(props) != 1 || strings.Contains(props[0].Title, "user@example.com") {
		t.Fatalf("expected 1 persisted proposal with masked email in title, got %+v", props)
	}
}

func TestMCPListDecisionsLimitClampingAndEmptySpecSlug(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	actor := &store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, Active: true}

	for i := range 105 {
		if _, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
			ExternalKey: fmt.Sprintf("team:org/repo-a:dec-%03d", i+1),
			Title:       fmt.Sprintf("Team Decision %d", i+1),
			Zone:        contracts.ZoneTeam,
			VikingURI:   fmt.Sprintf("viking://resources/repos/org/repo-a/team/dec-%03d.md", i+1),
			BodyText:    "Approved team decision",
			Provenance:  map[string]any{"repo_id": "org/repo-a"},
		}); err != nil {
			t.Fatalf("UpsertMaterial %d: %v", i, err)
		}
	}
	matSpec, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "specs:org/repo-a:auth",
		Title:       "Auth Spec",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/org/repo-a/specs/auth/spec.md",
		BodyText:    "# Auth Spec",
		Provenance:  map[string]any{"repo_id": "org/repo-a"},
	})
	if err != nil {
		t.Fatalf("UpsertMaterial spec: %v", err)
	}
	if _, _, err := mem.UpsertSpecForRepo(ctx, "org/repo-a", "auth", "Auth Spec", matSpec.ID, matSpec.BlobSHA256, "capability"); err != nil {
		t.Fatalf("UpsertSpecForRepo: %v", err)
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

	// 1. sdd_list_decisions clamps omitted, zero, negative, and oversized limits.
	cases := []struct {
		name      string
		limitArg  any
		wantCount int
	}{
		{name: "omitted defaults to 20", limitArg: nil, wantCount: 20},
		{name: "zero defaults to 20", limitArg: 0, wantCount: 20},
		{name: "negative defaults to 20", limitArg: -3, wantCount: 20},
		{name: "exact default boundary 20", limitArg: 20, wantCount: 20},
		{name: "exact max boundary 100", limitArg: 100, wantCount: 100},
		{name: "above max boundary 101 clamps to 100", limitArg: 101, wantCount: 100},
		{name: "oversized clamps to 100", limitArg: 250, wantCount: 100},
		{name: "valid limit preserved", limitArg: 5, wantCount: 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := map[string]any{}
			if tc.limitArg != nil {
				args["limit"] = tc.limitArg
			}
			res, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "sdd_list_decisions",
				Arguments: args,
			})
			if err != nil || res.IsError {
				t.Fatalf("sdd_list_decisions (%s): err=%v res=%+v", tc.name, err, res)
			}
			var out struct {
				Decisions []store.MaterialRecord `json:"decisions"`
			}
			raw, _ := json.Marshal(res.StructuredContent)
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatalf("unmarshal decisions: %v", err)
			}
			if len(out.Decisions) != tc.wantCount {
				t.Fatalf("got %d decisions, want %d", len(out.Decisions), tc.wantCount)
			}
		})
	}

	// 2. sdd_get_spec rejects empty or whitespace-only slug.
	for _, badSlug := range []string{"", "   \t\n"} {
		res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "sdd_get_spec",
			Arguments: map[string]any{"slug": badSlug},
		})
		if callErr == nil && !res.IsError {
			t.Fatalf("expected sdd_get_spec to reject slug=%q, got %+v", badSlug, res.StructuredContent)
		}
		raw, _ := json.Marshal(res)
		if !strings.Contains(strings.ToLower(string(raw)), "slug") {
			t.Fatalf("expected slug validation error for %q, got %s", badSlug, string(raw))
		}
	}

	// 3. Valid slug still succeeds.
	okRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "sdd_get_spec",
		Arguments: map[string]any{"slug": "auth"},
	})
	if err != nil || okRes.IsError {
		t.Fatalf("expected valid sdd_get_spec to succeed, err=%v res=%+v", err, okRes)
	}
}
