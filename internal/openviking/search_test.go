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

func TestFindScopedWireJSONAndURIValidation(t *testing.T) {
	var calls atomic.Int32
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","result":{"resources":[{"uri":"viking://resources/specs/auth/spec.md","score":0.88,"abstract":"Auth","level":1}]}}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")

	// 1. Недопустимый URI отклоняется ДО HTTP-вызова.
	if _, err := c.FindScoped(context.Background(), "auth", FindOptions{
		TargetURIs: []string{"viking://resources/specs", "viking://agent/skills"},
	}); !errors.Is(err, ErrInvalidURI) {
		t.Fatalf("expected ErrInvalidURI, got %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls on invalid TargetURI, got %d", calls.Load())
	}

	// 2. Мульти-URI массив, score_threshold, tags, level и явные boolean false.
	hits, err := c.FindScoped(context.Background(), "auth", FindOptions{
		TargetURIs:     []string{"viking://resources/specs", "viking://resources/team"},
		Limit:          7,
		ScoreThreshold: 0.4,
		Tags:           []string{"zone=confirmed", "bad tag!"},
		Level:          []int{0, 1, 99},
	})
	if err != nil {
		t.Fatalf("FindScoped: %v", err)
	}
	if len(hits) != 1 || hits[0].URI != "viking://resources/specs/auth/spec.md" {
		t.Fatalf("unexpected hits: %+v", hits)
	}
	if inc, ok := gotBody["include_provenance"].(bool); !ok || inc {
		t.Fatalf("expected include_provenance=false boolean, got %#v", gotBody["include_provenance"])
	}
	if rc, ok := gotBody["read_content"].(bool); !ok || rc {
		t.Fatalf("expected read_content=false boolean, got %#v", gotBody["read_content"])
	}
	targets, ok := gotBody["target_uri"].([]any)
	if !ok || len(targets) != 2 || targets[0] != "viking://resources/specs" || targets[1] != "viking://resources/team" {
		t.Fatalf("unexpected target_uri: %#v", gotBody["target_uri"])
	}
	if gotBody["score_threshold"] != 0.4 {
		t.Fatalf("unexpected score_threshold: %#v", gotBody["score_threshold"])
	}
	tags, _ := gotBody["tags"].([]any)
	if len(tags) != 1 || tags[0] != "zone=confirmed" {
		t.Fatalf("unexpected tags: %#v", tags)
	}
	levels, _ := gotBody["level"].([]any)
	if len(levels) != 2 {
		t.Fatalf("unexpected levels: %#v", levels)
	}
}

func TestPagedBrowserLsTreeAndMultiGrepGlob(t *testing.T) {
	var calls atomic.Int32
	var gotGrepURIs any
	var gotGlobURIs any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/fs/ls":
			_, _ = w.Write([]byte(`{"status":"ok","has_more":true,"result":[{"uri":"viking://resources/specs/a.md","name":"a.md","isDir":false}]}`))
		case "/api/v1/fs/tree":
			_, _ = w.Write([]byte(`{"status":"ok","has_more":true,"result":[{"uri":"viking://resources/specs","name":"specs","isDir":true}]}`))
		case "/api/v1/search/grep":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotGrepURIs = body["uri"]
			_, _ = w.Write([]byte(`{"status":"ok","result":{"matches":[{"uri":"viking://resources/specs/a.md","line":12,"content":"SHALL verify"}]}}`))
		case "/api/v1/search/glob":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotGlobURIs = body["uri"]
			_, _ = w.Write([]byte(`{"status":"ok","result":{"matches":["viking://resources/specs/a.md"]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")

	// Пустой или невалидный список URI отклоняется ДО HTTP.
	if _, err := c.GrepMulti(context.Background(), nil, "SHALL", GrepOptions{}); !errors.Is(err, ErrInvalidURI) {
		t.Fatalf("expected ErrInvalidURI for empty GrepMulti uris, got %v", err)
	}
	if _, err := c.GlobMulti(context.Background(), []string{"viking://agent/skills"}, "*.md", GlobOptions{}); !errors.Is(err, ErrInvalidURI) {
		t.Fatalf("expected ErrInvalidURI for invalid GlobMulti uri, got %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls on invalid multi-root URIs, got %d", calls.Load())
	}

	lsPage, err := c.LsPage(context.Background(), "viking://resources/specs", ListOptions{Offset: 0, Limit: 10})
	if err != nil || !lsPage.HasMore || len(lsPage.Entries) != 1 {
		t.Fatalf("unexpected LsPage: %+v err=%v", lsPage, err)
	}
	lvl := 2
	treePage, err := c.TreePage(context.Background(), "viking://resources", TreeOptions{Limit: 10, LevelLimit: &lvl, DirectoriesOnly: true})
	if err != nil || !treePage.HasMore || len(treePage.Entries) != 1 || !treePage.Entries[0].IsDir {
		t.Fatalf("unexpected TreePage: %+v err=%v", treePage, err)
	}

	roots := []string{"viking://resources/specs", "viking://resources/team"}
	matches, err := c.GrepMulti(context.Background(), roots, "SHALL", GrepOptions{CaseInsensitive: true})
	if err != nil || len(matches) != 1 || matches[0].Line != 12 {
		t.Fatalf("unexpected GrepMulti: %+v err=%v", matches, err)
	}
	if arr, ok := gotGrepURIs.([]any); !ok || len(arr) != 2 {
		t.Fatalf("expected 2 grep URIs, got %#v", gotGrepURIs)
	}
	paths, err := c.GlobMulti(context.Background(), roots, "*.md", GlobOptions{})
	if err != nil || len(paths) != 1 || paths[0] != "viking://resources/specs/a.md" {
		t.Fatalf("unexpected GlobMulti: %+v err=%v", paths, err)
	}
	if arr, ok := gotGlobURIs.([]any); !ok || len(arr) != 2 {
		t.Fatalf("expected 2 glob URIs, got %#v", gotGlobURIs)
	}
}
