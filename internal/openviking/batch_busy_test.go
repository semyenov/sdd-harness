package openviking

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEnsureDirectoryIndex_Ignores409ResourceBusy(t *testing.T) {
	statusCode := http.StatusConflict
	body := `{"status":"error","error":{"code":"CONFLICT","message":"ResourceBusyError: directory is currently being indexed"}}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "test-key")
	if err := client.EnsureDirectoryIndex(context.Background(), "viking://resources/team/decisions/", "decisions"); err != nil {
		t.Fatalf("expected 409 ResourceBusyError to be treated as benign, got: %v", err)
	}

	statusCode = http.StatusInternalServerError
	body = `{"status":"error","error":{"code":"INTERNAL","message":"boom"}}`
	if err := client.EnsureDirectoryIndex(context.Background(), "viking://resources/team/decisions/", "decisions"); err == nil {
		t.Fatalf("expected 500 error to still fail")
	}
}

func TestBatchPutResources_TaggedOperationsDisableDeferProcessing(t *testing.T) {
	var mkdirURI string
	var gotPayload struct {
		RootURI         string `json:"root_uri"`
		Wait            *bool  `json:"wait"`
		DeferProcessing bool   `json:"defer_processing"`
		Operations      []struct {
			URI  string   `json:"uri"`
			Tags []string `json:"tags"`
		} `json:"operations"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/fs/mkdir" {
			var body struct {
				URI string `json:"uri"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode mkdir payload: %v", err)
			}
			mkdirURI = body.URI
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok","result":{}}`))
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
			t.Errorf("decode batch-write payload: %v", err)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","result":{"written":1}}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "test-key")
	err := client.BatchPutResources(context.Background(), "viking://resources", []BatchResource{
		{
			URI:      "viking://resources/architecture/adr/ADR-0001.md",
			Title:    "ADR 1",
			Markdown: "# ADR 1\nBody",
			Meta:     map[string]any{"source": "git"},
		},
	})
	if err != nil {
		t.Fatalf("BatchPutResources failed: %v", err)
	}
	if mkdirURI != "viking://resources/architecture" {
		t.Fatalf("expected mkdir for viking://resources/architecture, got %q", mkdirURI)
	}
	if gotPayload.RootURI != "viking://resources/architecture" {
		t.Fatalf("expected root_uri=viking://resources/architecture, got %q", gotPayload.RootURI)
	}
	if gotPayload.DeferProcessing {
		t.Fatalf("expected defer_processing=false when operations include tags")
	}
	if gotPayload.Wait == nil || *gotPayload.Wait {
		t.Fatalf("expected wait=false, got %v", gotPayload.Wait)
	}
	if len(gotPayload.Operations) != 1 || len(gotPayload.Operations[0].Tags) != 1 || gotPayload.Operations[0].Tags[0] != "source=git" {
		t.Fatalf("expected tagged operation, got %+v", gotPayload.Operations)
	}
}
