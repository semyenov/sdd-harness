package openviking

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientPutResourceUsesContentWriteAndTrustedHeaders(t *testing.T) {
	var gotPath string
	var gotAPIKey, gotAccount, gotUser, gotRole string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAPIKey = r.Header.Get("X-API-Key")
		gotAccount = r.Header.Get("X-OpenViking-Account")
		gotUser = r.Header.Get("X-OpenViking-User")
		gotRole = r.Header.Get("X-OpenViking-Role")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")
	err := c.PutResource(
		context.Background(),
		"viking://resources/team/decisions/abc.md",
		"Decision Title",
		"Body text",
		map[string]any{
			"kind":   "team_proposal",
			"author": "admin",
			"url":    "https://example.local/skip-me",
		},
	)
	if err != nil {
		t.Fatalf("PutResource: %v", err)
	}
	if gotPath != "/api/v1/content/write" {
		t.Fatalf("expected /api/v1/content/write, got %q", gotPath)
	}
	if gotAPIKey != "ov-secret" || gotAccount != "default" || gotUser != "control-plane" || gotRole != "admin" {
		t.Fatalf("unexpected trusted headers: key=%q account=%q user=%q role=%q", gotAPIKey, gotAccount, gotUser, gotRole)
	}
	if gotBody["uri"] != "viking://resources/team/decisions/abc.md" {
		t.Fatalf("unexpected uri: %v", gotBody["uri"])
	}
	if gotBody["mode"] != "replace" {
		t.Fatalf("unexpected mode: %v", gotBody["mode"])
	}
	if gotBody["content"] != "# Decision Title\n\nBody text" {
		t.Fatalf("unexpected content: %q", gotBody["content"])
	}
	tags, _ := gotBody["tags"].([]any)
	if len(tags) != 2 || tags[0] != "author=admin" || tags[1] != "kind=team_proposal" {
		t.Fatalf("unexpected tags: %#v", tags)
	}
}

func TestClientRefusesNonResourceURI(t *testing.T) {
	c := NewClient("http://127.0.0.1:1933", "ov-secret")
	if err := c.PutResource(context.Background(), "viking://user/private.md", "X", "Y", nil); err == nil {
		t.Fatal("expected error for non-resource URI")
	}
}
