package api

import (
	"github.com/go-chi/chi/v5"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
	"github.com/sdd-harness/sdd-harness/internal/web"
)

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
	reg, byBase := web.NewAssetRegistry(
		templateFS,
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
}
