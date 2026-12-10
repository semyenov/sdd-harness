package openviking

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestClient_WriteResourceWithProvenance_NoWriteUpBlockedBeforeHTTP(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "result": map[string]any{}})
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "test-key")
	ctx := context.Background()

	// 1. Unendorsed untrusted_external must be blocked before any HTTP call.
	err := client.WriteResourceWithProvenance(ctx, "viking://resources/specs/ext.md", "# Untrusted", WriteProvenance{
		Source:         "web_scrape",
		IntegrityLevel: IntegrityUntrustedExternal,
		Endorsed:       false,
		ProposalID:     "prop-1",
	})
	if !errors.Is(err, ErrUntrustedWriteBlocked) {
		t.Fatalf("expected ErrUntrustedWriteBlocked, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls on blocked write, got %d", hits.Load())
	}

	// 2. Endorsed untrusted_external without ProposalID must also be blocked.
	err = client.WriteResourceWithProvenance(ctx, "viking://resources/specs/ext.md", "# Untrusted", WriteProvenance{
		Source:         "web_scrape",
		IntegrityLevel: IntegrityUntrustedExternal,
		Endorsed:       true,
		ProposalID:     "",
	})
	if !errors.Is(err, ErrUntrustedWriteBlocked) {
		t.Fatalf("expected ErrUntrustedWriteBlocked when proposal_id is empty, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls when proposal_id is empty, got %d", hits.Load())
	}

	// 3. Missing source must fail closed with ErrInvalidProvenance.
	err = client.WriteResourceWithProvenance(ctx, "viking://resources/specs/ext.md", "# Missing", WriteProvenance{
		Source:         "",
		IntegrityLevel: IntegrityTrustedHuman,
	})
	if !errors.Is(err, ErrInvalidProvenance) {
		t.Fatalf("expected ErrInvalidProvenance, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls on invalid provenance, got %d", hits.Load())
	}
}

func TestClient_WriteResourceWithProvenance_EndorsedAndTrustedSucceed(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "result": map[string]any{"uri": "viking://resources/specs/ext.md"}})
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "test-key")
	ctx := context.Background()

	// 1. Endorsed untrusted_external with ProposalID succeeds.
	err := client.WriteResourceWithProvenance(ctx, "viking://resources/specs/ext.md", "# Endorsed External", WriteProvenance{
		Source:         "confluence",
		IntegrityLevel: IntegrityUntrustedExternal,
		Endorsed:       true,
		ProposalID:     "prop-42",
		ActorID:        "alice",
	})
	if err != nil {
		t.Fatalf("expected nil error for endorsed external write, got %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP call, got %d", hits.Load())
	}

	// 2. Trusted spec succeeds without proposal_id.
	err = client.WriteResourceWithProvenance(ctx, "viking://resources/specs/auth.md", "# Auth Spec", WriteProvenance{
		Source:         "openspec",
		IntegrityLevel: IntegrityTrustedSpec,
	})
	if err != nil {
		t.Fatalf("expected nil error for trusted_spec write, got %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 HTTP calls, got %d", hits.Load())
	}
}

func TestClient_EnforceProvenanceOnPutResource(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "result": map[string]any{}})
	}))
	defer srv.Close()

	client := NewClientWithConfig(ClientConfig{
		BaseURL:           srv.URL,
		APIKey:            "test-key",
		EnforceProvenance: true,
	})
	ctx := context.Background()

	// PutResource without provenance metadata fails closed.
	err := client.PutResource(ctx, "viking://resources/specs/a.md", "A", "body", nil)
	if !errors.Is(err, ErrInvalidProvenance) {
		t.Fatalf("expected ErrInvalidProvenance when EnforceProvenance=true and meta is nil, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls, got %d", hits.Load())
	}

	// PutResource with valid provenance succeeds.
	err = client.PutResource(ctx, "viking://resources/specs/a.md", "A", "body", map[string]any{
		"provenance": WriteProvenance{
			Source:         "openspec",
			IntegrityLevel: IntegrityTrustedHuman,
		},
	})
	if err != nil {
		t.Fatalf("expected nil error with valid provenance, got %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP call, got %d", hits.Load())
	}
}
