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
	if !strings.Contains(s, `class="ctx-codeblock" data-lang="go"`) {
		t.Errorf("expected highlighted code block in %s", s)
	}
	if strings.Contains(s, "<script>") {
		t.Errorf("expected raw script tag to be escaped/omitted in %s", s)
	}
}

func TestRenderFencedCodeBlockFilePathExtractionAndSafety(t *testing.T) {
	cases := []struct {
		name         string
		info         string
		wantFilePath string
	}{
		{name: "title attr", info: "go title=internal/api/action_pages.go", wantFilePath: "internal/api/action_pages.go"},
		{name: "file attr quoted", info: `go file="internal/web/markdown.go"`, wantFilePath: "internal/web/markdown.go"},
		{name: "path attr single quoted", info: `yaml path='deploy/docker-compose.yml'`, wantFilePath: "deploy/docker-compose.yml"},
		{name: "second token relative path", info: "go internal/api/server.go", wantFilePath: "internal/api/server.go"},
		{name: "parent traversal blocked", info: "go title=../../etc/passwd", wantFilePath: ""},
		{name: "absolute posix path blocked", info: "go file=/etc/passwd", wantFilePath: ""},
		{name: "home path blocked", info: "go path=~/secret.txt", wantFilePath: ""},
		{name: "windows drive and backslash blocked", info: `go title=C:\Windows\system.ini`, wantFilePath: ""},
		{name: "colon uri blocked", info: "go file=file:internal/api/server.go", wantFilePath: ""},
		{name: "spaces inside quoted value blocked", info: `go title="internal/api/my file.go"`, wantFilePath: ""},
		{name: "too long path blocked", info: "go title=" + strings.Repeat("a", 241), wantFilePath: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			md := "```" + tc.info + "\npackage main\n```\n"
			out, _, err := RenderEditorialMarkdown(md)
			if err != nil {
				t.Fatalf("RenderEditorialMarkdown: %v", err)
			}
			s := string(out)
			if tc.wantFilePath == "" {
				if strings.Contains(s, "data-file-path=") || strings.Contains(s, `class="ctx-codefile"`) {
					t.Fatalf("expected unsafe path %q to be ignored, got %s", tc.info, s)
				}
				return
			}
			wantAttr := `data-file-path="` + tc.wantFilePath + `"`
			wantSpan := `<span class="ctx-codefile">` + tc.wantFilePath + `</span>`
			if !strings.Contains(s, wantAttr) {
				t.Fatalf("missing %q in %s", wantAttr, s)
			}
			if !strings.Contains(s, wantSpan) {
				t.Fatalf("missing %q in %s", wantSpan, s)
			}
		})
	}

	// HTML escaping check for characters like < > & inside otherwise valid relative path.
	mdEsc := "```go title=internal/api/a&b<c>.go\npackage main\n```\n"
	outEsc, _, err := RenderEditorialMarkdown(mdEsc)
	if err != nil {
		t.Fatalf("RenderEditorialMarkdown: %v", err)
	}
	sEsc := string(outEsc)
	if !strings.Contains(sEsc, `data-file-path="internal/api/a&amp;b&lt;c&gt;.go"`) {
		t.Fatalf("expected escaped data-file-path, got %s", sEsc)
	}
	if strings.Contains(sEsc, `<c>`) {
		t.Fatalf("unescaped tag leaked into HTML: %s", sEsc)
	}

	// Info-string without language when tokens[0] is title=/file=/path=.
	mdNoLang := "```title=internal/api/server.go\npackage api\n```\n"
	outNoLang, _, err := RenderEditorialMarkdown(mdNoLang)
	if err != nil {
		t.Fatalf("RenderEditorialMarkdown(no-lang): %v", err)
	}
	sNoLang := string(outNoLang)
	if !strings.Contains(sNoLang, `data-file-path="internal/api/server.go"`) {
		t.Fatalf("missing data-file-path for no-lang block: %s", sNoLang)
	}
	if !strings.Contains(sNoLang, `<span class="ctx-codefile">internal/api/server.go</span>`) {
		t.Fatalf("missing ctx-codefile for no-lang block: %s", sNoLang)
	}
	if !strings.Contains(sNoLang, `<span class="ctx-codelang">text</span>`) {
		t.Fatalf("expected fallback lang text for no-lang block: %s", sNoLang)
	}
	if strings.Contains(sNoLang, `data-lang="`) {
		t.Fatalf("no-lang block must not set data-lang attribute: %s", sNoLang)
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

func TestRenderEditorialDocumentRepeatedTitle(t *testing.T) {
	for _, heading := range []string{"# **Обзор** #", "Обзор\n====", "\n  # Обзор"} {
		html, _, err := RenderEditorialDocument(heading+"\n\n## Документ", map[string]bool{}, "Обзор")
		if err != nil || strings.Contains(string(html), "Обзор") || !strings.Contains(string(html), "Документ") {
			t.Fatalf("repeated title %q: %s (%v)", heading, html, err)
		}
	}
	html, _, err := RenderEditorialDocument("    # Обзор\n    команда", map[string]bool{}, "Обзор")
	if err != nil || !strings.Contains(string(html), "Обзор") || !strings.Contains(string(html), "команда") {
		t.Fatalf("indented code lost: %s (%v)", html, err)
	}
}
