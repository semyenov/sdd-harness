package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

type staticAsset struct {
	filename    string
	path        string
	contentType string
	etag        string
	body        []byte
}

type uiAssetRegistry struct {
	styles    staticAsset
	htmx      staticAsset
	uiEnhance staticAsset
	byFile    map[string]staticAsset
}

var uiAssets = buildUIAssetRegistry()

func buildUIAssetRegistry() uiAssetRegistry {
	styles := newEmbeddedAsset("styles", "css", "text/css; charset=utf-8", "templates/styles.css")
	htmx := newEmbeddedAsset("htmx", "js", "application/javascript; charset=utf-8", "templates/htmx.min.js")
	uiEnhance := newEmbeddedAsset("ui_enhance", "js", "application/javascript; charset=utf-8", "templates/ui_enhance.js")

	return uiAssetRegistry{
		styles:    styles,
		htmx:      htmx,
		uiEnhance: uiEnhance,
		byFile: map[string]staticAsset{
			styles.filename:    styles,
			htmx.filename:      htmx,
			uiEnhance.filename: uiEnhance,
		},
	}
}

func newEmbeddedAsset(baseName, ext, contentType, embedPath string) staticAsset {
	raw, err := templateFS.ReadFile(embedPath)
	if err != nil {
		panic("embed asset read " + embedPath + ": " + err.Error())
	}
	sum := sha256.Sum256(raw)
	fullHex := hex.EncodeToString(sum[:])
	filename := baseName + "." + fullHex[:12] + "." + ext
	return staticAsset{
		filename:    filename,
		path:        "/assets/" + filename,
		contentType: contentType,
		etag:        `"` + fullHex + `"`,
		body:        raw,
	}
}

func registerStaticAssetRoutes(r chi.Router) {
	r.Get("/assets/{file}", handleStaticAsset)
	r.Head("/assets/{file}", handleStaticAsset)
}

func handleStaticAsset(w http.ResponseWriter, req *http.Request) {
	file := chi.URLParam(req, "file")
	asset, ok := uiAssets.byFile[file]
	if !ok {
		http.NotFound(w, req)
		return
	}

	w.Header().Set("Content-Type", asset.contentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("ETag", asset.etag)
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if ifNoneMatchMatches(strings.Join(req.Header.Values("If-None-Match"), ","), asset.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.Header().Set("Content-Length", strconv.Itoa(len(asset.body)))
	w.WriteHeader(http.StatusOK)
	if req.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(asset.body)
}

func ifNoneMatchMatches(headerVal, etag string) bool {
	headerVal = strings.TrimSpace(headerVal)
	if headerVal == "" {
		return false
	}
	if headerVal == "*" {
		return true
	}
	target := strings.TrimPrefix(etag, "W/")
	for _, part := range strings.Split(headerVal, ",") {
		cand := strings.TrimSpace(part)
		if cand == "" {
			continue
		}
		if cand == "*" || cand == etag || strings.TrimPrefix(cand, "W/") == target {
			return true
		}
	}
	return false
}
