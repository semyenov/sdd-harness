package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func TestGitHubInstaller_InstallShAndFailClosedChecksum(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sh installer test runs on Unix")
	}
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	scriptPath := filepath.Join(repoRoot, "scripts", "install.sh")

	assetName := fmt.Sprintf("ctx-%s-%s", runtime.GOOS, runtime.GOARCH)
	payload := []byte("#!/bin/sh\necho ctx-mock-ok\n")
	sum := sha256.Sum256(payload)
	validChecksum := hex.EncodeToString(sum[:])

	var checksumBody atomic.Value
	checksumBody.Store(fmt.Sprintf("%s  %s\n", validChecksum, assetName))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/checksums.txt":
			_, _ = w.Write([]byte(checksumBody.Load().(string)))
		case "/" + assetName:
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. Valid SHA-256 -> succeeds and installs executable ctx.
	installDir := t.TempDir()
	cmd := exec.Command("sh", scriptPath)
	cmd.Env = append(os.Environ(),
		"CTX_BASE_URL="+srv.URL,
		"CTX_INSTALL_DIR="+installDir,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install.sh failed: %v\noutput: %s", err, string(out))
	}
	installedBin := filepath.Join(installDir, "ctx")
	info, err := os.Stat(installedBin)
	if err != nil {
		t.Fatalf("installed binary missing: %v", err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatalf("installed binary is not executable: mode=%v", info.Mode())
	}

	// 2. Mismatched SHA-256 -> fail-closed exit != 0 and binary NOT installed.
	checksumBody.Store(fmt.Sprintf("%s  %s\n", strings.Repeat("0", 64), assetName))
	badDir := t.TempDir()
	badCmd := exec.Command("sh", scriptPath)
	badCmd.Env = append(os.Environ(),
		"CTX_BASE_URL="+srv.URL,
		"CTX_INSTALL_DIR="+badDir,
	)
	badOut, err := badCmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected install.sh to fail on SHA-256 mismatch, output: %s", string(badOut))
	}
	if _, statErr := os.Stat(filepath.Join(badDir, "ctx")); !os.IsNotExist(statErr) {
		t.Fatalf("binary must not be installed on SHA-256 mismatch")
	}
}

func TestGitHubReleaseAndPagesConfiguration(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))

	checks := []struct {
		relPath string
		needles []string
	}{
		{
			relPath: "Makefile",
			needles: []string{
				"ctx-windows-amd64.exe",
				"ctx-windows-arm64.exe",
				"ctx-serve-windows-amd64.exe",
				"cp scripts/install.sh dist/$(VERSION)/install.sh",
				"cp scripts/install.ps1 dist/$(VERSION)/install.ps1",
			},
		},
		{
			relPath: filepath.Join(".github", "workflows", "release.yml"),
			needles: []string{
				"go vet ./...",
				"go test ./...",
				"workflow_dispatch",
				"install.sh",
				"install.ps1",
				"checksums.txt",
			},
		},
		{
			relPath: filepath.Join(".github", "workflows", "pages.yml"),
			needles: []string{
				"actions/configure-pages@v5",
				"actions/upload-pages-artifact@v3",
				"actions/deploy-pages@v4",
				"docs/site/index.html",
				"scripts/install.sh",
				"scripts/install.ps1",
			},
		},
		{
			relPath: filepath.Join("scripts", "install.ps1"),
			needles: []string{
				"Get-FileHash",
				"SHA256",
				"ctx-windows-$Arch.exe",
				"checksums.txt",
			},
		},
		{
			relPath: filepath.Join("docs", "site", "index.html"),
			needles: []string{
				"install.sh",
				"install.ps1",
			},
		},
	}

	for _, tc := range checks {
		data, err := os.ReadFile(filepath.Join(repoRoot, tc.relPath))
		if err != nil {
			t.Fatalf("read %s: %v", tc.relPath, err)
		}
		text := string(data)
		for _, needle := range tc.needles {
			if !strings.Contains(text, needle) {
				t.Fatalf("%s missing expected %q", tc.relPath, needle)
			}
		}
	}
}
