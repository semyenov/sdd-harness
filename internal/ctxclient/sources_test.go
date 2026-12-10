package ctxclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestSourcesClientCRUDAndSync(t *testing.T) {
	var gotUpsert UpsertSourceRequest
	var gotSync SyncSourcesRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/sources":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sources": []store.Source{
					{ID: "s1", Name: "repo-a", Kind: "git", Enabled: true, Config: map[string]any{"local_path": "/tmp/repo-a", "branch": "main"}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sources":
			if r.Header.Get("Authorization") == "Bearer non-admin" {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"detail": "admin role required to manage sources"})
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&gotUpsert)
			_ = json.NewEncoder(w).Encode(store.Source{
				ID: "s2", Name: gotUpsert.Name, Kind: gotUpsert.Kind, Config: gotUpsert.Config, Enabled: true,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sources/sync":
			_ = json.NewDecoder(r.Body).Decode(&gotSync)
			_ = json.NewEncoder(w).Encode(SyncSourcesResult{Queued: true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := New(srv.URL, "admin-token")
	list, err := cl.ListSources(context.Background())
	if err != nil {
		t.Fatalf("ListSources: %v", err)
	}
	if len(list) != 1 || list[0].Name != "repo-a" {
		t.Fatalf("unexpected sources: %+v", list)
	}

	enabled := true
	saved, err := cl.UpsertSource(context.Background(), UpsertSourceRequest{
		Name:    "repo-b",
		Kind:    "git",
		Config:  map[string]any{"local_path": "/tmp/repo-b", "branch": "main"},
		Enabled: &enabled,
		SyncNow: true,
	})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	if saved.Name != "repo-b" || !gotUpsert.SyncNow {
		t.Fatalf("unexpected upsert result: saved=%+v req=%+v", saved, gotUpsert)
	}

	nonAdmin := New(srv.URL, "non-admin")
	if _, err := nonAdmin.UpsertSource(context.Background(), UpsertSourceRequest{Name: "repo-c", Kind: "git"}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected 403 error for non-admin, got %v", err)
	}

	syncRes, err := cl.SyncSources(context.Background(), SyncSourcesRequest{SourceName: "repo-b"})
	if err != nil {
		t.Fatalf("SyncSources: %v", err)
	}
	if !syncRes.Queued || gotSync.SourceName != "repo-b" {
		t.Fatalf("unexpected sync result: res=%+v req=%+v", syncRes, gotSync)
	}
}
