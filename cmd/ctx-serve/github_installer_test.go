package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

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
				"scripts/gen_pages.go",
				"actions/upload-pages-artifact@v3",
				"actions/deploy-pages@v4",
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

	outDir := t.TempDir()
	if err := runGitHubPagesGenerator(t.Context(), repoRoot, repoRoot, outDir); err != nil {
		t.Fatalf("run GitHub Pages generator: %v", err)
	}
	if err := validateGitHubPagesArtifact(repoRoot, outDir); err != nil {
		t.Fatalf("validate generated GitHub Pages artifact: %v", err)
	}
}

func runGitHubPagesGenerator(ctx context.Context, cmdDir, rootDir, outDir string) error {
	cmd := exec.CommandContext(ctx, "go", "run", "./scripts/gen_pages.go", "-root", rootDir, "-out", outDir)
	cmd.Dir = cmdDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("go run ./scripts/gen_pages.go failed: %w\noutput: %s", err, string(out))
	}
	return nil
}

func validateGitHubPagesArtifact(repoRoot, outDir string) error {
	legacyIndex := filepath.Join(repoRoot, "docs", "site", "index.html")
	if _, err := os.Stat(legacyIndex); !os.IsNotExist(err) {
		if err == nil {
			return fmt.Errorf("legacy %s must be removed", filepath.Join("docs", "site", "index.html"))
		}
		return fmt.Errorf("legacy %s must be removed (stat err=%w)", filepath.Join("docs", "site", "index.html"), err)
	}

	indexBytes, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil {
		return fmt.Errorf("read generated index.html: %w", err)
	}
	indexHTML := string(indexBytes)
	for _, needle := range []string{"install.sh", "install.ps1"} {
		if !strings.Contains(indexHTML, needle) {
			return fmt.Errorf("generated index.html missing expected %q", needle)
		}
	}

	for _, scriptName := range []string{"install.sh", "install.ps1"} {
		srcPath := filepath.Join(repoRoot, "scripts", scriptName)
		srcBytes, err := os.ReadFile(srcPath)
		if err != nil {
			return fmt.Errorf("read source scripts/%s: %w", scriptName, err)
		}
		dstPath := filepath.Join(outDir, scriptName)
		dstBytes, err := os.ReadFile(dstPath)
		if err != nil {
			return fmt.Errorf("read generated %s: %w", scriptName, err)
		}
		if !bytes.Equal(srcBytes, dstBytes) {
			return fmt.Errorf("generated %s differs from scripts/%s", scriptName, scriptName)
		}
	}

	nojekyllInfo, err := os.Stat(filepath.Join(outDir, ".nojekyll"))
	if err != nil {
		return fmt.Errorf("stat generated .nojekyll: %w", err)
	}
	if nojekyllInfo.IsDir() {
		return errors.New("generated .nojekyll must be a file")
	}

	searchBytes, err := os.ReadFile(filepath.Join(outDir, "search-index.json"))
	if err != nil {
		return fmt.Errorf("read generated search-index.json: %w", err)
	}
	var searchEntries []map[string]any
	if err := json.Unmarshal(searchBytes, &searchEntries); err != nil {
		return fmt.Errorf("invalid generated search-index.json: %w", err)
	}
	if len(searchEntries) == 0 {
		return errors.New("generated search-index.json must not be empty")
	}
	return nil
}

func TestGitHubPagesArtifactValidation_FailClosed(t *testing.T) {
	setupFixture := func(t *testing.T) (string, string) {
		t.Helper()
		repoDir := t.TempDir()
		outDir := t.TempDir()

		writeFile := func(path, content string) {
			t.Helper()
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", path, err)
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatalf("write %s: %v", path, err)
			}
		}

		writeFile(filepath.Join(repoDir, "scripts", "install.sh"), "#!/bin/sh\necho ok\n")
		writeFile(filepath.Join(repoDir, "scripts", "install.ps1"), "Write-Host ok\n")
		writeFile(filepath.Join(outDir, "index.html"), "<html>install.sh and install.ps1</html>")
		writeFile(filepath.Join(outDir, "install.sh"), "#!/bin/sh\necho ok\n")
		writeFile(filepath.Join(outDir, "install.ps1"), "Write-Host ok\n")
		writeFile(filepath.Join(outDir, ".nojekyll"), "")
		writeFile(filepath.Join(outDir, "search-index.json"), `[{"title":"Overview","url":"docs/why-ctx.html"}]`)
		return repoDir, outDir
	}

	t.Run("valid fixture passes", func(t *testing.T) {
		repoDir, outDir := setupFixture(t)
		if err := validateGitHubPagesArtifact(repoDir, outDir); err != nil {
			t.Fatalf("expected valid fixture to pass, got: %v", err)
		}
	})

	t.Run("legacy docs/site/index.html fails closed", func(t *testing.T) {
		repoDir, outDir := setupFixture(t)
		legacyPath := filepath.Join(repoDir, "docs", "site", "index.html")
		if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
			t.Fatalf("mkdir legacy dir: %v", err)
		}
		if err := os.WriteFile(legacyPath, []byte("legacy"), 0o644); err != nil {
			t.Fatalf("write legacy index: %v", err)
		}
		if err := validateGitHubPagesArtifact(repoDir, outDir); err == nil {
			t.Fatalf("expected error when legacy docs/site/index.html exists")
		}
	})

	t.Run("missing install.sh reference in index.html fails closed", func(t *testing.T) {
		repoDir, outDir := setupFixture(t)
		if err := os.WriteFile(filepath.Join(outDir, "index.html"), []byte("<html>only install.ps1</html>"), 0o644); err != nil {
			t.Fatalf("overwrite index.html: %v", err)
		}
		if err := validateGitHubPagesArtifact(repoDir, outDir); err == nil {
			t.Fatalf("expected error when generated index.html misses install.sh")
		}
	})

	t.Run("missing copied install.ps1 fails closed", func(t *testing.T) {
		repoDir, outDir := setupFixture(t)
		if err := os.Remove(filepath.Join(outDir, "install.ps1")); err != nil {
			t.Fatalf("remove install.ps1: %v", err)
		}
		if err := validateGitHubPagesArtifact(repoDir, outDir); err == nil {
			t.Fatalf("expected error when generated install.ps1 is missing")
		}
	})

	t.Run("mismatched install.sh content fails closed", func(t *testing.T) {
		repoDir, outDir := setupFixture(t)
		if err := os.WriteFile(filepath.Join(outDir, "install.sh"), []byte("#!/bin/sh\necho tampered\n"), 0o644); err != nil {
			t.Fatalf("overwrite install.sh: %v", err)
		}
		if err := validateGitHubPagesArtifact(repoDir, outDir); err == nil {
			t.Fatalf("expected error when generated install.sh diverges from scripts/install.sh")
		}
	})

	t.Run("empty search-index.json fails closed", func(t *testing.T) {
		repoDir, outDir := setupFixture(t)
		if err := os.WriteFile(filepath.Join(outDir, "search-index.json"), []byte("[]"), 0o644); err != nil {
			t.Fatalf("overwrite search-index.json: %v", err)
		}
		if err := validateGitHubPagesArtifact(repoDir, outDir); err == nil {
			t.Fatalf("expected error when generated search-index.json is empty")
		}
	})

	t.Run("generator failure on broken root fails closed", func(t *testing.T) {
		realRepoRoot := filepath.Clean(filepath.Join("..", ".."))
		emptyRoot := t.TempDir()
		outDir := t.TempDir()
		if err := runGitHubPagesGenerator(t.Context(), realRepoRoot, emptyRoot, outDir); err == nil {
			t.Fatalf("expected generator error when root dir lacks required docs")
		}
	})
}
