package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Version задается при сборке через -ldflags "-X main.Version=...".
var Version = "dev"

var (
	validDownloadFilePattern = regexp.MustCompile(`^(checksums\.txt|ctx-(darwin|linux)-(amd64|arm64)|ctx-windows-(amd64|arm64)\.exe|ctx-serve-(linux|darwin)-(amd64|arm64)|ctx-serve-windows-amd64\.exe)$`)
	validHostnamePattern     = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
)

func validateInstallHost(raw string) (string, bool) {
	if raw == "" || strings.TrimSpace(raw) != raw || len(raw) > 259 {
		return "", false
	}
	for i := range len(raw) {
		b := raw[i]
		if b <= 0x20 || b >= 0x7f {
			return "", false
		}
		if strings.ContainsRune("\"'`$;&|\\/@?#%<>(){}[] \t\r\n", rune(b)) {
			// '[' and ']' are only valid for bracketed IPv6 literals below.
			if b != '[' && b != ']' {
				return "", false
			}
		}
	}

	host := raw
	portStr := ""
	if strings.HasPrefix(raw, "[") {
		if strings.HasSuffix(raw, "]") {
			host = raw[1 : len(raw)-1]
		} else {
			h, p, err := net.SplitHostPort(raw)
			if err != nil || p == "" {
				return "", false
			}
			host, portStr = h, p
		}
		ip := net.ParseIP(host)
		if ip == nil || ip.To4() != nil || strings.Contains(host, "%") {
			return "", false
		}
	} else if strings.Contains(raw, ":") {
		h, p, err := net.SplitHostPort(raw)
		if err != nil || p == "" {
			return "", false
		}
		host, portStr = h, p
	}

	if portStr != "" {
		if len(portStr) > 5 {
			return "", false
		}
		for i := range len(portStr) {
			if portStr[i] < '0' || portStr[i] > '9' {
				return "", false
			}
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return "", false
		}
	}

	if !strings.HasPrefix(raw, "[") {
		if len(host) == 0 || len(host) > 253 {
			return "", false
		}
		if ip := net.ParseIP(host); ip != nil {
			if ip.To4() == nil {
				// Unbracketed IPv6 is invalid in a URL authority.
				return "", false
			}
		} else if !validHostnamePattern.MatchString(host) {
			return "", false
		}
	}

	return raw, true
}

func registerDistributionRoutes(r chi.Router, downloadsDir string) {
	dir := strings.TrimSpace(downloadsDir)

	r.Get("/api/v1/version", func(w http.ResponseWriter, _ *http.Request) {
		platforms := listDownloadPlatforms(dir)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version":             Version,
			"downloads_available": len(platforms) > 0,
			"platforms":           platforms,
		})
	})

	r.Get("/install.sh", func(w http.ResponseWriter, req *http.Request) {
		host, ok := validateInstallHost(req.Host)
		if !ok {
			http.Error(w, "invalid Host header", http.StatusBadRequest)
			return
		}
		scheme := "http"
		if req.TLS != nil || strings.EqualFold(req.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		origin := fmt.Sprintf("%s://%s", scheme, host)
		w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		_, _ = w.Write([]byte(renderInstallScript(origin)))
	})

	r.Get("/downloads/{file}", func(w http.ResponseWriter, req *http.Request) {
		if dir == "" {
			http.NotFound(w, req)
			return
		}
		name := chi.URLParam(req, "file")
		if !validDownloadFilePattern.MatchString(name) {
			http.Error(w, "invalid download artifact name", http.StatusBadRequest)
			return
		}
		absDir, err := filepath.Abs(dir)
		if err != nil {
			http.NotFound(w, req)
			return
		}
		fullPath := filepath.Clean(filepath.Join(absDir, name))
		if filepath.Dir(fullPath) != absDir {
			http.Error(w, "invalid download path", http.StatusBadRequest)
			return
		}
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() {
			http.NotFound(w, req)
			return
		}
		if name == "checksums.txt" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		} else {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		}
		http.ServeFile(w, req, fullPath)
	})
}

func listDownloadPlatforms(dir string) []string {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "ctx-") && !strings.HasPrefix(name, "ctx-serve-") && validDownloadFilePattern.MatchString(name) {
			out = append(out, strings.TrimPrefix(name, "ctx-"))
		}
	}
	sort.Strings(out)
	return out
}

func renderInstallScript(origin string) string {
	return fmt.Sprintf(`#!/usr/bin/env sh
set -eu

ORIGIN="${CTX_INSTALL_ORIGIN:-%s}"
INSTALL_DIR="${CTX_INSTALL_DIR:-$HOME/.local/bin}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
  darwin|linux) ;;
  *) echo "Unsupported OS: $OS" >&2; exit 1 ;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

ASSET="ctx-${OS}-${ARCH}"
TMPDIR="$(mktemp -d)"
trap 'rm -rf "$TMPDIR"' EXIT

echo "Downloading ${ASSET} from ${ORIGIN}/downloads ..."
curl -fsSL "${ORIGIN}/downloads/checksums.txt" -o "${TMPDIR}/checksums.txt"
curl -fsSL "${ORIGIN}/downloads/${ASSET}" -o "${TMPDIR}/${ASSET}"

EXPECTED="$(awk -v f="${ASSET}" '$2 == f || $2 == ("*" f) { print $1; exit }' "${TMPDIR}/checksums.txt")"
if [ -z "$EXPECTED" ]; then
  echo "Checksum for ${ASSET} not found in checksums.txt" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TMPDIR}/${ASSET}" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "${TMPDIR}/${ASSET}" | awk '{print $1}')"
else
  echo "sha256sum or shasum is required to verify download" >&2
  exit 1
fi

if [ "$ACTUAL" != "$EXPECTED" ]; then
  echo "SHA-256 mismatch for ${ASSET}: expected ${EXPECTED}, got ${ACTUAL}" >&2
  exit 1
fi

mkdir -p "$INSTALL_DIR"
chmod +x "${TMPDIR}/${ASSET}"
mv "${TMPDIR}/${ASSET}" "${INSTALL_DIR}/ctx"

echo "Installed ${INSTALL_DIR}/ctx (verified SHA-256: ${ACTUAL})"
case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *) echo "Add ${INSTALL_DIR} to your PATH, e.g.: export PATH=\"${INSTALL_DIR}:\$PATH\"" ;;
esac
echo "Next step: ${INSTALL_DIR}/ctx setup --url ${ORIGIN}"
`, origin)
}
