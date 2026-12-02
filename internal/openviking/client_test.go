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

func TestSlugifyAndPublishDirectoryOverviewsAndSkills(t *testing.T) {
	if got := Slugify("Spec ctx-operator-tui (proposal.md)"); got != "spec-ctx-operator-tui-proposal-md" {
		t.Fatalf("unexpected slug: %q", got)
	}
	if got := Slugify("Только кириллица"); got != "item" {
		t.Fatalf("expected fallback slug 'item', got %q", got)
	}

	written := make(map[string]string)
	var skills []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/v1/content/write":
			uri, _ := body["uri"].(string)
			content, _ := body["content"].(string)
			written[uri] = content
		case "/api/v1/skills":
			data, _ := body["data"].(string)
			skills = append(skills, data)
		default:
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")
	if err := PublishDirectoryOverviews(context.Background(), c, []DirectoryEntry{
		{URI: "viking://resources/specs/team-context-hub/spec.md", Title: "Team Context Hub", SourceVersion: "abcdef1234567890"},
		{URI: "viking://resources/team/decisions/adr-1.md", Title: "ADR 1", SourceVersion: "112233445566"},
	}); err != nil {
		t.Fatalf("PublishDirectoryOverviews: %v", err)
	}
	for _, want := range []string{
		"viking://resources/.abstract.md",
		"viking://resources/.overview.md",
		"viking://resources/specs/.abstract.md",
		"viking://resources/specs/team-context-hub/.overview.md",
		"viking://resources/team/decisions/.abstract.md",
	} {
		if _, ok := written[want]; !ok {
			t.Fatalf("expected overview file %s to be written; got keys %v", want, written)
		}
	}

	if err := PublishBuiltinSkills(context.Background(), c); err != nil {
		t.Fatalf("PublishBuiltinSkills: %v", err)
	}
	if len(skills) != 3 {
		t.Fatalf("expected 3 builtin skills published, got %d", len(skills))
	}
}
