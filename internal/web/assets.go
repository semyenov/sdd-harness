package web

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Asset описывает один встроенный статический файл UI с content-hashed именем и ETag.
type Asset struct {
	Filename    string
	Path        string
	ContentType string
	ETag        string
	Body        []byte
}

// AssetSpec задает параметры регистрации встроенного ресурса.
type AssetSpec struct {
	BaseName    string
	Ext         string
	ContentType string
	EmbedPath   string
}

// AssetRegistry хранит реестр встроенных статических ассетов и обслуживает /assets/{file}.
type AssetRegistry struct {
	byFile map[string]Asset
}

// NewAssetRegistry строит реестр статических ресурсов из fs.ReadFileFS.
func NewAssetRegistry(fsys fs.ReadFileFS, specs ...AssetSpec) (*AssetRegistry, map[string]Asset) {
	byFile := make(map[string]Asset, len(specs))
	byBase := make(map[string]Asset, len(specs))
	for _, sp := range specs {
		raw, err := fsys.ReadFile(sp.EmbedPath)
		if err != nil {
			panic("embed asset read " + sp.EmbedPath + ": " + err.Error())
		}
		sum := sha256.Sum256(raw)
		fullHex := hex.EncodeToString(sum[:])
		filename := sp.BaseName + "." + fullHex[:12] + "." + sp.Ext
		asset := Asset{
			Filename:    filename,
			Path:        "/assets/" + filename,
			ContentType: sp.ContentType,
			ETag:        `"` + fullHex + `"`,
			Body:        raw,
		}
		byFile[filename] = asset
		byBase[sp.BaseName] = asset
	}
	return &AssetRegistry{byFile: byFile}, byBase
}

// RegisterRoutes регистрирует GET и HEAD обработчики /assets/{file}.
func (reg *AssetRegistry) RegisterRoutes(r chi.Router) {
	r.Get("/assets/{file}", reg.ServeHTTP)
	r.Head("/assets/{file}", reg.ServeHTTP)
}

// ServeHTTP отдает статический ассет с ETag, Cache-Control: immutable и поддержкой 304 Not Modified.
func (reg *AssetRegistry) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	file := chi.URLParam(req, "file")
	asset, ok := reg.byFile[file]
	if !ok {
		http.NotFound(w, req)
		return
	}

	w.Header().Set("Content-Type", asset.ContentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("ETag", asset.ETag)
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if IfNoneMatchMatches(strings.Join(req.Header.Values("If-None-Match"), ","), asset.ETag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.Header().Set("Content-Length", strconv.Itoa(len(asset.Body)))
	w.WriteHeader(http.StatusOK)
	if req.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(asset.Body)
}

// IfNoneMatchMatches проверяет совпадение заголовка If-None-Match с ETag (включая W/ и *).
func IfNoneMatchMatches(headerVal, etag string) bool {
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
