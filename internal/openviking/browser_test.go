package openviking

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateReadURIAndResourceURI(t *testing.T) {
	validRead := []string{
		"viking://resources",
		"viking://resources/specs/auth/spec.md",
		"viking://agent/skills",
		"viking://agent/skills/openspec-authoring/SKILL.md",
	}
	for _, u := range validRead {
		if _, err := ValidateReadURI(u); err != nil {
			t.Fatalf("expected valid read URI %q, got %v", u, err)
		}
	}

	forbidden := []string{
		"viking://",
		"viking://user/admin/memories/profile.md",
		"viking://system/memory/templates",
		"viking://resources/../system/secret",
		"viking://resources/%2e%2e/user/admin/memories",
		"viking://resources/a%2fb",
		"viking://resources/a?x=1#y",
		"viking://resources/a//b",
		"http://example.com/file.md",
	}
	for _, u := range forbidden {
		if _, err := ValidateReadURI(u); !errors.Is(err, ErrForbiddenURI) {
			t.Fatalf("expected ErrForbiddenURI for %q, got %v", u, err)
		}
	}

	if _, err := ValidateResourceURI("viking://agent/skills/x"); !errors.Is(err, ErrForbiddenURI) {
		t.Fatalf("expected skills URI to fail ValidateResourceURI, got %v", err)
	}
}

func TestClientTreeListAndReadLayers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "secret-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/fs/tree":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":[{"uri":"viking://resources/specs","name":"specs","is_dir":true,"abstract":"Specs root","children":[{"uri":"viking://resources/specs/.abstract.md","name":".abstract.md","is_dir":false},{"uri":"viking://resources/specs/auth/spec.md","name":"spec.md","is_dir":false,"abstract":"Auth capability"}]}]}`))
		case "/api/v1/fs/ls":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":{"entries":[{"uri":"viking://agent/skills/openspec-authoring","name":"openspec-authoring","is_dir":true}]}}`))
		case "/api/v1/content/abstract":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":"L0 abstract summary"}`))
		case "/api/v1/content/overview":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":{"overview":"# L1 Overview"}}`))
		case "/api/v1/content/read":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"result":{"content":"# Full L2 Markdown"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "secret-key")
	ctx := context.Background()

	nodes, err := client.Tree(ctx, "viking://resources", 3)
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}
	if len(nodes) != 1 || !nodes[0].IsDir || len(nodes[0].Children) != 1 {
		t.Fatalf("unexpected tree nodes (dotfile should be filtered): %+v", nodes)
	}

	skills, err := client.List(ctx, "viking://agent/skills")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(skills) != 1 || skills[0].Name != "openspec-authoring" {
		t.Fatalf("unexpected skills list: %+v", skills)
	}

	l0, err := client.ReadLayer(ctx, "viking://resources/specs", "l0")
	if err != nil || l0 != "L0 abstract summary" {
		t.Fatalf("ReadLayer l0: %q err=%v", l0, err)
	}
	l1, err := client.ReadLayer(ctx, "viking://resources/specs", "l1")
	if err != nil || l1 != "# L1 Overview" {
		t.Fatalf("ReadLayer l1: %q err=%v", l1, err)
	}
	l2, err := client.ReadLayer(ctx, "viking://resources/specs/auth/spec.md", "l2")
	if err != nil || !strings.Contains(l2, "Full L2 Markdown") {
		t.Fatalf("ReadLayer l2: %q err=%v", l2, err)
	}

	if _, err := client.Tree(ctx, "viking://user/dev/memories", 2); !errors.Is(err, ErrForbiddenURI) {
		t.Fatalf("expected ErrForbiddenURI for private URI, got %v", err)
	}
}
