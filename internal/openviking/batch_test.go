package openviking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestBatchPutResourcesChunkingPathBusyRetryAndURIValidation(t *testing.T) {
	var httpCalls atomic.Int32
	var chunkCounts []int
	var gotWaitValues []any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := httpCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v1/content/batch-write" {
			http.NotFound(w, r)
			return
		}
		if n == 1 {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"status":"error","error":{"code":"path_busy","message":"locked"}}`))
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode batch body: %v", err)
		}
		ops, _ := body["operations"].([]any)
		chunkCounts = append(chunkCounts, len(ops))
		gotWaitValues = append(gotWaitValues, body["wait"])
		_, _ = w.Write([]byte(`{"status":"ok","result":{"written":true}}`))
	}))
	defer srv.Close()

	c := NewClientWithConfig(ClientConfig{
		BaseURL:        srv.URL,
		APIKey:         "ov-secret",
		RetryBaseDelay: 5 * time.Millisecond,
	})

	// 1. Недопустимый URI в батче отклоняется ДО любого HTTP-вызова.
	badItems := []BatchResource{
		{URI: "viking://resources/git/repo/ok.md", Title: "OK", Markdown: "body"},
		{URI: "viking://agent/evil.md", Title: "Bad", Markdown: "body"},
	}
	if err := c.BatchPutResources(context.Background(), "viking://resources", badItems); !errors.Is(err, ErrInvalidURI) {
		t.Fatalf("expected ErrInvalidURI, got %v", err)
	}
	if httpCalls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls on invalid batch URI, got %d", httpCalls.Load())
	}

	// 2. 55 документов разбиваются на 2 чанка (50 + 5), первый чанк успешно повторяется после 409 path_busy.
	items := make([]BatchResource, 0, 55)
	for i := range 55 {
		items = append(items, BatchResource{
			URI:      fmt.Sprintf("viking://resources/git/repo/doc-%02d.md", i),
			Title:    fmt.Sprintf("Doc %d", i),
			Markdown: "Content body",
			Meta:     map[string]any{"zone": "confirmed"},
		})
	}
	if err := c.BatchPutResources(context.Background(), "viking://resources/git/repo", items); err != nil {
		t.Fatalf("BatchPutResources: %v", err)
	}
	if len(chunkCounts) != 2 || chunkCounts[0] != 50 || chunkCounts[1] != 5 {
		t.Fatalf("expected chunk counts [50 5], got %v", chunkCounts)
	}
	for i, wv := range gotWaitValues {
		if b, ok := wv.(bool); !ok || b {
			t.Fatalf("chunk %d expected wait=false boolean, got %#v", i, wv)
		}
	}
}

func TestEnsureDirectoryIndexURIValidationAndFallback(t *testing.T) {
	var calls atomic.Int32
	var gotWait any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotWait = body["wait"]
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")
	if err := c.EnsureDirectoryIndex(context.Background(), "viking://agent/skills", "fallback"); !errors.Is(err, ErrInvalidURI) {
		t.Fatalf("expected ErrInvalidURI, got %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls on invalid dir URI, got %d", calls.Load())
	}
	if err := c.EnsureDirectoryIndex(context.Background(), "viking://resources", "Root abstract"); err != nil {
		t.Fatalf("EnsureDirectoryIndex root: %v", err)
	}
	if b, ok := gotWait.(bool); !ok || b {
		t.Fatalf("expected wait=false boolean, got %#v", gotWait)
	}
}

func TestBatchPutResourcesEnforceProvenanceFailClosed(t *testing.T) {
	var httpCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","result":{"written":true}}`))
	}))
	defer srv.Close()

	c := NewClientWithConfig(ClientConfig{
		BaseURL:           srv.URL,
		APIKey:            "ov-secret",
		EnforceProvenance: true,
	})

	// 1. Missing provenance fails closed before any HTTP call.
	err := c.BatchPutResources(context.Background(), "viking://resources", []BatchResource{
		{
			URI:      "viking://resources/git/repo/no-prov.md",
			Title:    "No Prov",
			Markdown: "body",
		},
	})
	if !errors.Is(err, ErrInvalidProvenance) {
		t.Fatalf("expected ErrInvalidProvenance, got %v", err)
	}
	if httpCalls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls on missing provenance, got %d", httpCalls.Load())
	}

	// 2. Unendorsed untrusted_external in second item blocks entire batch before any HTTP call.
	err = c.BatchPutResources(context.Background(), "viking://resources", []BatchResource{
		{
			URI:      "viking://resources/git/repo/ok.md",
			Title:    "Trusted",
			Markdown: "body",
			Meta: map[string]any{
				"provenance": WriteProvenance{
					Source:         "git",
					IntegrityLevel: IntegrityTrustedSpec,
				},
			},
		},
		{
			URI:      "viking://resources/git/repo/untrusted.md",
			Title:    "Untrusted",
			Markdown: "body",
			Meta: map[string]any{
				"provenance": &WriteProvenance{
					Source:         "confluence",
					IntegrityLevel: IntegrityUntrustedExternal,
					Endorsed:       false,
				},
			},
		},
	})
	if !errors.Is(err, ErrUntrustedWriteBlocked) {
		t.Fatalf("expected ErrUntrustedWriteBlocked, got %v", err)
	}
	if httpCalls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls on unendorsed untrusted batch item, got %d", httpCalls.Load())
	}

	// 3. Valid endorsed batch succeeds.
	err = c.BatchPutResources(context.Background(), "viking://resources", []BatchResource{
		{
			URI:      "viking://resources/git/repo/endorsed.md",
			Title:    "Endorsed",
			Markdown: "body",
			Meta: map[string]any{
				"provenance": WriteProvenance{
					Source:         "confluence",
					IntegrityLevel: IntegrityUntrustedExternal,
					Endorsed:       true,
					ProposalID:     "prop-42",
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("expected endorsed batch to succeed, got %v", err)
	}
	if httpCalls.Load() == 0 {
		t.Fatalf("expected HTTP calls for valid batch")
	}
}
