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

func seedMCPWave3Fixture(t *testing.T) (*store.MemoryStore, *store.Actor, *security.Scanner, *contracts.Task, string) {
	t.Helper()
	ctx := context.Background()
	mem := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	actor := &store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, Active: true}
	if err := mem.UpsertActor(ctx, *actor); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	if _, err := mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "payments/ledger",
		ProjectID:     "payments",
		RepoSlug:      "ledger",
		DisplayName:   "Ledger",
		DefaultBranch: "main",
	}); err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}
	matSpec, _, err := mem.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "specs:payments/ledger:checkout-api",
		Title:       "Checkout API Spec",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/repos/payments/ledger/specs/checkout-api/spec.md",
		BodyText:    "# Checkout API\n\nIdempotent checkout payment contract.",
		Provenance:  map[string]any{"repo_id": "payments/ledger"},
	})
	if err != nil {
		t.Fatalf("UpsertMaterial spec: %v", err)
	}
	specRec, _, err := mem.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout API Spec", matSpec.ID, matSpec.BlobSHA256, "contract")
	if err != nil {
		t.Fatalf("UpsertSpecForRepo: %v", err)
	}
	adrRec, _, err := mem.UpsertADR(ctx, contracts.ADRUpsertInput{
		ProjectID:     "payments",
		Scope:         contracts.ADRScopeService,
		RepoName:      "payments/ledger",
		SourcePath:    "docs/adr/0001-ledger.md",
		Title:         "Ledger Storage Architecture",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "Use PostgreSQL 17 for ledger.",
		CurrentSHA256: store.HashBytes([]byte("adr-pay-1")),
	})
	if err != nil {
		t.Fatalf("UpsertADR: %v", err)
	}
	taskRec, err := mem.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey: "payments",
		TicketKey:  "SDD-25",
		Title:      "Checkout API Implementation",
		SpecID:     specRec.ID,
		CreatedBy:  "dev-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	return mem, actor, scanner, taskRec, adrRec.ID
}

func connectMCPTestSession(t *testing.T, handler http.Handler, actor *store.Actor, repoID string) *mcp.ClientSession {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(sddmcp.WithActor(r.Context(), actor))
		r = r.WithContext(sddmcp.WithRepoID(r.Context(), repoID))
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)

	client := mcp.NewClient(&mcp.Implementation{Name: "wave3-test", Version: "0.1.0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("MCP Connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestSDD101Wave3_MCPToolsReturnCanonicalWebURL(t *testing.T) {
	ctx := context.Background()
	mem, actor, scanner, taskRec, adrID := seedMCPWave3Fixture(t)

	modes := []struct {
		name      string
		baseURL   string
		wantPrefx string
	}{
		{name: "with_public_base_url", baseURL: "https://ctx.internal/", wantPrefx: "https://ctx.internal"},
		{name: "without_public_base_url_relative", baseURL: "", wantPrefx: ""},
	}

	for _, tc := range modes {
		t.Run(tc.name, func(t *testing.T) {
			handler := sddmcp.NewHandlerWithOptions(mem, nil, scanner, sddmcp.Options{PublicBaseURL: tc.baseURL})
			session := connectMCPTestSession(t, handler, actor, "payments/ledger")

			// 1. sdd_get_spec
			specRes, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "sdd_get_spec",
				Arguments: map[string]any{"slug": "checkout-api"},
			})
			if err != nil || specRes.IsError {
				t.Fatalf("sdd_get_spec err=%v res=%+v", err, specRes)
			}
			var specOut struct {
				WebURL string `json:"web_url"`
			}
			raw, _ := json.Marshal(specRes.StructuredContent)
			if err := json.Unmarshal(raw, &specOut); err != nil {
				t.Fatal(err)
			}
			wantSpecURL := tc.wantPrefx + "/payments/ledger/specs/checkout-api"
			if specOut.WebURL != wantSpecURL {
				t.Fatalf("sdd_get_spec web_url = %q, want %q", specOut.WebURL, wantSpecURL)
			}

			// 2. sdd_get_adr
			adrRes, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "sdd_get_adr",
				Arguments: map[string]any{"id": adrID},
			})
			if err != nil || adrRes.IsError {
				t.Fatalf("sdd_get_adr err=%v res=%+v", err, adrRes)
			}
			var adrOut struct {
				WebURL string `json:"web_url"`
				ADR    struct {
					WebURL string `json:"web_url"`
				} `json:"adr"`
			}
			raw, _ = json.Marshal(adrRes.StructuredContent)
			if err := json.Unmarshal(raw, &adrOut); err != nil {
				t.Fatal(err)
			}
			wantADRURL := tc.wantPrefx + "/payments/ledger/adrs/" + adrID
			if adrOut.WebURL != wantADRURL || adrOut.ADR.WebURL != wantADRURL {
				t.Fatalf("sdd_get_adr web_url=%q adr.web_url=%q, want %q", adrOut.WebURL, adrOut.ADR.WebURL, wantADRURL)
			}

			// 3. sdd_list_adrs
			listRes, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "sdd_list_adrs",
				Arguments: map[string]any{"project_id": "payments", "limit": 10},
			})
			if err != nil || listRes.IsError {
				t.Fatalf("sdd_list_adrs err=%v res=%+v", err, listRes)
			}
			var listOut struct {
				ADRs []struct {
					ID     string `json:"id"`
					WebURL string `json:"web_url"`
				} `json:"adrs"`
			}
			raw, _ = json.Marshal(listRes.StructuredContent)
			if err := json.Unmarshal(raw, &listOut); err != nil {
				t.Fatal(err)
			}
			if len(listOut.ADRs) == 0 || listOut.ADRs[0].WebURL != wantADRURL {
				t.Fatalf("sdd_list_adrs got %+v, want web_url %q", listOut.ADRs, wantADRURL)
			}

			// 4. sdd_get_context_pack
			packRes, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "sdd_get_context_pack",
				Arguments: map[string]any{"task_id": taskRec.ID},
			})
			if err != nil || packRes.IsError {
				t.Fatalf("sdd_get_context_pack err=%v res=%+v", err, packRes)
			}
			var packOut struct {
				Spec *struct {
					WebURL string `json:"web_url"`
				} `json:"spec"`
			}
			raw, _ = json.Marshal(packRes.StructuredContent)
			if err := json.Unmarshal(raw, &packOut); err != nil {
				t.Fatal(err)
			}
			if packOut.Spec == nil || packOut.Spec.WebURL != wantSpecURL {
				t.Fatalf("sdd_get_context_pack spec.web_url = %+v, want %q", packOut.Spec, wantSpecURL)
			}

			// 5. sdd_search_context
			searchRes, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "sdd_search_context",
				Arguments: map[string]any{"query": "Checkout"},
			})
			if err != nil || searchRes.IsError {
				t.Fatalf("sdd_search_context err=%v res=%+v", err, searchRes)
			}
			var searchOut struct {
				Hits []struct {
					WebURL string `json:"web_url"`
				} `json:"hits"`
			}
			raw, _ = json.Marshal(searchRes.StructuredContent)
			if err := json.Unmarshal(raw, &searchOut); err != nil {
				t.Fatal(err)
			}
			if len(searchOut.Hits) == 0 || searchOut.Hits[0].WebURL != wantSpecURL {
				t.Fatalf("sdd_search_context hits = %+v, want web_url %q", searchOut.Hits, wantSpecURL)
			}
		})
	}
}

func TestSDD101Wave3_CLIMCPFailClosedURLValidation(t *testing.T) {
	ctx := context.Background()
	mem, actor, scanner, _, _ := seedMCPWave3Fixture(t)

	// Malicious or invalid PublicBaseURL (javascript:, userinfo, query) must fail-closed to empty base (relative path only).
	for _, badBase := range []string{
		"javascript:alert(1)",
		"https://user:secret@ctx.internal",
		"https://ctx.internal?next=evil",
		"ftp://ctx.internal",
	} {
		handler := sddmcp.NewHandlerWithOptions(mem, nil, scanner, sddmcp.Options{PublicBaseURL: badBase})
		session := connectMCPTestSession(t, handler, actor, "payments/ledger")

		specRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "sdd_get_spec",
			Arguments: map[string]any{"slug": "checkout-api"},
		})
		if err != nil || specRes.IsError {
			t.Fatalf("sdd_get_spec (%q) err=%v res=%+v", badBase, err, specRes)
		}
		var specOut struct {
			WebURL string `json:"web_url"`
		}
		raw, _ := json.Marshal(specRes.StructuredContent)
		if err := json.Unmarshal(raw, &specOut); err != nil {
			t.Fatal(err)
		}
		if specOut.WebURL != "/payments/ledger/specs/checkout-api" {
			t.Fatalf("badBase=%q produced web_url=%q, want safe relative /payments/ledger/specs/checkout-api", badBase, specOut.WebURL)
		}
	}
}
