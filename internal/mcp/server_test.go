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
