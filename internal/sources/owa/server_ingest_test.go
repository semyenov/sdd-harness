package owa

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServerTriggerIngest_TLSAndHTMLToMarkdown(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-owa-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v1/messages/msg-1" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":          "msg-1",
			"thread_id":   "thr-1",
			"subject":     "Architecture Approval",
			"from":        "lead@example.com",
			"received_at": "2026-12-10T10:00:00Z",
			"body_html":   "<h2>Decision</h2><p>Approve <strong>OWA connector</strong>.</p>",
		})
	}))
	defer srv.Close()

	caPath := filepath.Join(t.TempDir(), "ca.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(caPath, certPEM, 0o600); err != nil {
		t.Fatalf("write ca pem: %v", err)
	}

	items, err := ServerTriggerIngest(context.Background(), ServerConfig{
		BaseURL:   srv.URL,
		Token:     "test-owa-token",
		CAPEMPath: caPath,
	}, ServerTrigger{
		TargetIDs: []string{"msg-1"},
		MaxItems:  5,
	})
	if err != nil {
		t.Fatalf("ServerTriggerIngest: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if items[0].ExternalKey != "owa:msg-1" {
		t.Fatalf("unexpected external key: %q", items[0].ExternalKey)
	}
	if !strings.Contains(items[0].Markdown, "## Decision") || !strings.Contains(items[0].Markdown, "**OWA connector**") {
		t.Fatalf("expected HTML converted to Markdown, got: %s", items[0].Markdown)
	}
}
