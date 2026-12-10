package api

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/web"
)

var uiEnhanceModuleFiles = []string{
	"templates/ui/00_core.js",
	"templates/ui/10_cmdk.js",
	"templates/ui/20_inbox_triage.js",
	"templates/ui/30_sse_refresh.js",
	"templates/ui/40_thread_and_toc.js",
	"templates/ui/50_annotations.js",
	"templates/ui/60_doc_ui.js",
	"templates/ui/70_notifications.js",
	"templates/ui/99_boot.js",
}

func buildUIEnhanceJS(fsys fs.ReadFileFS) ([]byte, error) {
	var buf bytes.Buffer
	for _, path := range uiEnhanceModuleFiles {
		part, err := fsys.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read ui_enhance module %s: %w", path, err)
		}
		if len(part) == 0 {
			return nil, fmt.Errorf("empty ui_enhance module %s", path)
		}
		buf.Write(part)
		if part[len(part)-1] != '\n' {
			buf.WriteByte('\n')
		}
	}
	if buf.Len() == 0 {
		return nil, errors.New("assembled ui_enhance bundle is empty")
	}
	return buf.Bytes(), nil
}

func mustBuildUIEnhanceJS(fsys fs.ReadFileFS) []byte {
	raw, err := buildUIEnhanceJS(fsys)
	if err != nil {
		panic("build ui_enhance.js: " + err.Error())
	}
	return raw
}

type uiEnhanceOverlayFS struct {
	fs.ReadFileFS
	bundle []byte
}

func (o uiEnhanceOverlayFS) ReadFile(name string) ([]byte, error) {
	if name == "templates/ui_enhance.js" {
		return o.bundle, nil
	}
	return o.ReadFileFS.ReadFile(name)
}

type staticAsset struct {
	filename    string
	path        string
	contentType string
	etag        string
	body        []byte
}

type uiAssetRegistry struct {
	registry   *web.AssetRegistry
	styles     staticAsset
	htmx       staticAsset
	idiomorph  staticAsset
	svgPanZoom staticAsset
	alpine     staticAsset
	uiEnhance  staticAsset
	byFile     map[string]staticAsset
}

var uiAssets = buildUIAssetRegistry()

func fromWebAsset(a web.Asset) staticAsset {
	return staticAsset{
		filename:    a.Filename,
		path:        a.Path,
		contentType: a.ContentType,
		etag:        a.ETag,
		body:        a.Body,
	}
}

func buildUIAssetRegistry() uiAssetRegistry {
	overlayFS := uiEnhanceOverlayFS{
		ReadFileFS: templateFS,
		bundle:     mustBuildUIEnhanceJS(templateFS),
	}
	reg, byBase := web.NewAssetRegistry(
		overlayFS,
		web.AssetSpec{BaseName: "styles", Ext: "css", ContentType: "text/css; charset=utf-8", EmbedPath: "templates/styles.css"},
		web.AssetSpec{BaseName: "htmx", Ext: "js", ContentType: "application/javascript; charset=utf-8", EmbedPath: "templates/htmx.min.js"},
		web.AssetSpec{BaseName: "idiomorph", Ext: "js", ContentType: "application/javascript; charset=utf-8", EmbedPath: "templates/idiomorph-ext.min.js"},
		web.AssetSpec{BaseName: "svg_pan_zoom", Ext: "js", ContentType: "application/javascript; charset=utf-8", EmbedPath: "templates/svg-pan-zoom.min.js"},
		web.AssetSpec{BaseName: "alpine", Ext: "js", ContentType: "application/javascript; charset=utf-8", EmbedPath: "templates/alpine.csp.min.js"},
		web.AssetSpec{BaseName: "ui_enhance", Ext: "js", ContentType: "application/javascript; charset=utf-8", EmbedPath: "templates/ui_enhance.js"},
	)
	styles := fromWebAsset(byBase["styles"])
	htmx := fromWebAsset(byBase["htmx"])
	idiomorph := fromWebAsset(byBase["idiomorph"])
	svgPanZoom := fromWebAsset(byBase["svg_pan_zoom"])
	alpine := fromWebAsset(byBase["alpine"])
	uiEnhance := fromWebAsset(byBase["ui_enhance"])
	return uiAssetRegistry{
		registry:   reg,
		styles:     styles,
		htmx:       htmx,
		idiomorph:  idiomorph,
		svgPanZoom: svgPanZoom,
		alpine:     alpine,
		uiEnhance:  uiEnhance,
		byFile: map[string]staticAsset{
			styles.filename:     styles,
			htmx.filename:       htmx,
			idiomorph.filename:  idiomorph,
			svgPanZoom.filename: svgPanZoom,
			alpine.filename:     alpine,
			uiEnhance.filename:  uiEnhance,
		},
	}
}

func (r uiAssetRegistry) viewPaths() views.AssetPaths {
	return views.AssetPaths{
		StylesPath:     r.styles.path,
		HTMXPath:       r.htmx.path,
		IdiomorphPath:  r.idiomorph.path,
		SvgPanZoomPath: r.svgPanZoom.path,
		AlpinePath:     r.alpine.path,
		UIEnhancePath:  r.uiEnhance.path,
	}
}

func registerStaticAssetRoutes(r chi.Router) {
	uiAssets.registry.RegisterRoutes(r)
	r.Get("/assets/ui/{file}", func(w http.ResponseWriter, req *http.Request) {
		name := strings.TrimSpace(chi.URLParam(req, "file"))
		if name == "" || path.Base(name) != name || !strings.HasSuffix(name, ".js") {
			http.NotFound(w, req)
			return
		}
		raw, err := templateFS.ReadFile("templates/ui/" + name)
		if err != nil {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	})
}

// UIEnhanceJS returns the assembled ui_enhance.js bundle for tests and diagnostics.
func UIEnhanceJS() string {
	return uiEnhanceJS
}
