package api

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

func isReservedBackendPath(p string) bool {
	if p == "/api" || strings.HasPrefix(p, "/api/") {
		return true
	}
	if p == "/mcp" || strings.HasPrefix(p, "/mcp/") {
		return true
	}
	if p == "/p" || strings.HasPrefix(p, "/p/") ||
		p == "/review" || strings.HasPrefix(p, "/review/") {
		return true
	}
	if p == "/health" || strings.HasPrefix(p, "/health/") ||
		p == "/docs" || strings.HasPrefix(p, "/docs/") ||
		strings.HasPrefix(p, "/openapi") ||
		p == "/schemas" || strings.HasPrefix(p, "/schemas/") {
		return true
	}
	return false
}

func writeJSONNotFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": http.StatusNotFound,
		"detail": "not found",
	})
}

func registerWebStaticRoutes(r chi.Router, webFS fs.FS) {
	if webFS == nil {
		return
	}
	// Убеждаемся, что index.html доступен.
	if _, err := fs.Stat(webFS, "index.html"); err != nil {
		return
	}

	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		cleanPath := path.Clean("/" + req.URL.Path)
		if isReservedBackendPath(cleanPath) {
			writeJSONNotFound(w)
			return
		}
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			writeJSONNotFound(w)
			return
		}

		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")

		clean := strings.TrimPrefix(cleanPath, "/")
		if clean != "" && clean != "." {
			if info, err := fs.Stat(webFS, clean); err == nil && !info.IsDir() {
				if strings.HasPrefix(clean, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				serveFSFile(w, req, webFS, clean, info.ModTime())
				return
			}
			// Не подменяем отсутствующие статические файлы (ассеты или файлы с расширением вроде /favicon.ico) на HTML.
			if strings.HasPrefix(clean, "assets/") || filepath.Ext(clean) != "" {
				http.NotFound(w, req)
				return
			}
		}

		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		serveFSFile(w, req, webFS, "index.html", time.Time{})
	})
}

func serveFSFile(w http.ResponseWriter, req *http.Request, webFS fs.FS, name string, modTime time.Time) {
	f, err := webFS.Open(name)
	if err != nil {
		http.NotFound(w, req)
		return
	}
	defer func() { _ = f.Close() }()

	if w.Header().Get("Content-Type") == "" {
		if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
	}

	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(w, req, name, modTime, rs)
		return
	}
	data, err := io.ReadAll(f)
	if err != nil {
		http.Error(w, "read asset failed", http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, req, name, modTime, bytes.NewReader(data))
}
