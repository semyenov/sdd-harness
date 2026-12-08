package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-chi/chi/v5"
)

func TestRenderEditorialMarkdownAndCodeBlock(t *testing.T) {
	md := "# Title\n\n## Section One\n\n```go\npackage main\n```\n\n### Sub\n\n<script>alert(1)</script>\n"
	htmlOut, toc, err := RenderEditorialMarkdown(md)
	if err != nil {
		t.Fatalf("RenderEditorialMarkdown: %v", err)
	}
	if len(toc) != 2 || toc[0].ID != "sec-section-one" || toc[1].ID != "sec-sub" {
		t.Fatalf("unexpected toc: %+v", toc)
	}
	s := string(htmlOut)
	if !strings.Contains(s, `class="tg-codeblock" data-lang="go"`) {
		t.Errorf("expected highlighted code block in %s", s)
	}
	if strings.Contains(s, "<script>") {
		t.Errorf("expected raw script tag to be escaped/omitted in %s", s)
	}
}

func TestAssetRegistryETagAnd304(t *testing.T) {
	fsys := fstest.MapFS{
		"templates/styles.css": &fstest.MapFile{Data: []byte("body { color: #111; }")},
	}
	reg, byBase := NewAssetRegistry(fsys, AssetSpec{
		BaseName:    "styles",
		Ext:         "css",
		ContentType: "text/css; charset=utf-8",
		EmbedPath:   "templates/styles.css",
	})
	asset := byBase["styles"]
	r := chi.NewRouter()
	reg.RegisterRoutes(r)

	req := httptest.NewRequest(http.MethodGet, asset.Path, nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != asset.ETag {
		t.Fatalf("GET = %d, ETag=%q", rec.Code, rec.Header().Get("ETag"))
	}

	req304 := httptest.NewRequest(http.MethodGet, asset.Path, nil)
	req304.Header.Set("If-None-Match", asset.ETag)
	rec304 := httptest.NewRecorder()
	r.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304, got %d", rec304.Code)
	}
}
