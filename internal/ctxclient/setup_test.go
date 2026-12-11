package ctxclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sddharness "github.com/sdd-harness/sdd-harness"
)

func TestSetupWorkstationDarwinAndLinux(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(home, ".config", "sdd-harness", "credentials.json"))
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

			res, err := SetupWorkstation(context.Background(), SetupOptions{
				HomeDir: home,
				GOOS:    goos,
				CtxBin:  "/usr/local/bin/ctx",
				URL:     "http://127.0.0.1:8799",
				Token:   "secret-test-token-123",
			})
			if err != nil {
				t.Fatalf("SetupWorkstation(%s): %v", goos, err)
			}
			if len(res.SkillSHA256) != 64 {
				t.Fatalf("expected 64-char skill sha256, got %q", res.SkillSHA256)
			}
			for _, dir := range res.SkillDirs {
				if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
					t.Fatalf("missing SKILL.md in %s: %v", dir, err)
				}
			}
			rulesRaw, err := os.ReadFile(res.CodexRulesPath)
			if err != nil {
				t.Fatalf("read codex rules: %v", err)
			}
			if !strings.Contains(string(rulesRaw), `prefix_rule(pattern=["ctx", "agent"], decision="allow")`) {
				t.Fatalf("unexpected codex rules:\n%s", string(rulesRaw))
			}
			svcRaw, err := os.ReadFile(res.ServicePath)
			if err != nil {
				t.Fatalf("read service file %s: %v", res.ServicePath, err)
			}
			svcText := string(svcRaw)
			if !strings.Contains(svcText, "daemon") || !strings.Contains(svcText, "run") {
				t.Fatalf("service file must run ctx daemon run:\n%s", svcText)
			}
			if strings.Contains(svcText, "secret-test-token-123") {
				t.Fatalf("service file must NEVER contain raw tokens")
			}
			if !strings.Contains(svcText, filepath.Join(home, ".local", "bin")) {
				t.Fatalf("service file must configure PATH with ~/.local/bin:\n%s", svcText)
			}
		})
	}
}

func TestSetupWorkstationServiceEnvAndCodexWake(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			home := t.TempDir()
			localBin := filepath.Join(home, ".local", "bin")
			if err := os.MkdirAll(localBin, 0o755); err != nil {
				t.Fatal(err)
			}
			fakeCodex := filepath.Join(localBin, "codex")
			if err := os.WriteFile(fakeCodex, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(home, ".config", "sdd-harness", "credentials.json"))
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

			res, err := SetupWorkstation(context.Background(), SetupOptions{
				HomeDir: home,
				GOOS:    goos,
				CtxBin:  filepath.Join(localBin, "ctx"),
				URL:     "http://127.0.0.1:8799",
				Token:   "secret-test-token-123",
			})
			if err != nil {
				t.Fatalf("SetupWorkstation(%s): %v", goos, err)
			}
			raw, err := os.ReadFile(res.ServicePath)
			if err != nil {
				t.Fatalf("read service file: %v", err)
			}
			text := string(raw)
			if strings.Contains(text, "secret-test-token-123") {
				t.Fatalf("service file leaked raw token:\n%s", text)
			}
			if !strings.Contains(text, "SDD_WAKE_CODEX_RESUME") || !strings.Contains(text, fakeCodex) {
				t.Fatalf("expected SDD_WAKE_CODEX_RESUME and SDD_WAKE_CODEX_BIN=%s in service file:\n%s", fakeCodex, text)
			}
			if goos == "darwin" && !strings.Contains(text, "/opt/homebrew/bin") {
				t.Fatalf("expected /opt/homebrew/bin in darwin LaunchAgent PATH:\n%s", text)
			}
		})
	}
}

func TestInitRepoHooksPortable(t *testing.T) {
	repo := initOneCmdTestRepo(t, "main", true)
	res, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo})
	if err != nil {
		t.Fatalf("InitRepoHooks: %v", err)
	}
	agyRaw, err := os.ReadFile(res.AgyHooksPath)
	if err != nil {
		t.Fatalf("read agy hooks: %v", err)
	}
	agyText := string(agyRaw)
	if !strings.Contains(agyText, "ctx hook --agent=agy --event=pre_tool") {
		t.Fatalf("expected portable ctx hook command in .agents/hooks.json:\n%s", agyText)
	}
	if strings.Contains(agyText, "/Users/") || strings.Contains(agyText, "/home/") {
		t.Fatalf("hooks.json must not contain hardcoded home paths:\n%s", agyText)
	}
	codexRaw, err := os.ReadFile(res.CodexHooksPath)
	if err != nil {
		t.Fatalf("read codex hooks: %v", err)
	}
	if !strings.Contains(string(codexRaw), "ctx hook --agent=codex --event=pre_tool") {
		t.Fatalf("expected portable ctx hook command in .codex/hooks.json")
	}
}

func TestUpgradeBinarySHA256Verification(t *testing.T) {
	newBin := []byte("#!/bin/sh\necho new-ctx-v2\n")
	sum := sha256.Sum256(newBin)
	goodSHA := hex.EncodeToString(sum[:])

	tampered := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"v2.0.0","downloads_available":true,"platforms":["darwin-arm64"]}`))
		case "/downloads/checksums.txt":
			if tampered {
				_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  ctx-darwin-arm64\n"))
			} else {
				_, _ = fmt.Fprintf(w, "%s  ctx-darwin-arm64\n", goodSHA)
			}
		case "/downloads/ctx-darwin-arm64":
			_, _ = w.Write(newBin)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	target := filepath.Join(t.TempDir(), "ctx")
	if err := os.WriteFile(target, []byte("old-ctx-v1"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Tampered checksum -> fail-closed, old binary untouched.
	tampered = true
	if _, err := UpgradeBinary(context.Background(), UpgradeOptions{
		BaseURL:        ts.URL,
		CurrentVersion: "v1.0.0",
		TargetPath:     target,
		GOOS:           "darwin",
		GOARCH:         "arm64",
	}); err == nil {
		t.Fatalf("expected SHA-256 mismatch error")
	}
	afterBad, _ := os.ReadFile(target)
	if string(afterBad) != "old-ctx-v1" {
		t.Fatalf("old binary must remain untouched on checksum failure, got %q", string(afterBad))
	}

	// 2. Valid checksum -> atomic replace succeeds.
	tampered = false
	res, err := UpgradeBinary(context.Background(), UpgradeOptions{
		BaseURL:        ts.URL,
		CurrentVersion: "v1.0.0",
		TargetPath:     target,
		GOOS:           "darwin",
		GOARCH:         "arm64",
	})
	if err != nil {
		t.Fatalf("UpgradeBinary valid: %v", err)
	}
	if !res.Updated || res.SHA256 != goodSHA {
		t.Fatalf("unexpected upgrade result: %+v", res)
	}
	afterGood, _ := os.ReadFile(target)
	if string(afterGood) != string(newBin) {
		t.Fatalf("binary was not replaced")
	}
}

func TestSetupConfiguresMCPPreservingExisting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(home, ".config", "ctx", "credentials.json"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	agyMCP := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(agyMCP), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agyMCP, []byte(`{"mcpServers":{"openviking":{"serverUrl":"http://127.0.0.1:2033/mcp"},"sdd-control-plane":{"serverUrl":"http://old/mcp"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := SetupWorkstation(context.Background(), SetupOptions{
		HomeDir:       home,
		GOOS:          "darwin",
		CtxBin:        "/usr/local/bin/ctx",
		URL:           "http://127.0.0.1:8799",
		Token:         "tok-mcp-1",
		SkipDaemonSvc: true,
	})
	if err != nil {
		t.Fatalf("SetupWorkstation: %v", err)
	}
	if !strings.HasSuffix(res.CodexRulesPath, filepath.Join(".codex", "rules", "ctx.rules")) {
		t.Fatalf("expected ctx.rules path, got %q", res.CodexRulesPath)
	}
	agyRaw, err := os.ReadFile(res.AgyMCPPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agyRaw), "openviking") || !strings.Contains(string(agyRaw), `"ctx"`) || strings.Contains(string(agyRaw), "sdd-control-plane") || !strings.Contains(string(agyRaw), "http://127.0.0.1:8799/mcp") {
		t.Fatalf("mcp_config.json must preserve openviking, add ctx, and remove legacy sdd-control-plane:\n%s", string(agyRaw))
	}
	codexRaw, err := os.ReadFile(res.CodexMCPPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(codexRaw), "[mcp_servers.ctx]") {
		t.Fatalf("codex config.toml missing managed [mcp_servers.ctx] block:\n%s", string(codexRaw))
	}
}

func TestInitLocalExcludeAndCleanStaleGitLocks(t *testing.T) {
	repo := initOneCmdTestRepo(t, "main", true)
	gitDir := filepath.Join(repo, ".git")
	if err := os.MkdirAll(filepath.Join(gitDir, "worktrees", "wt-1"), 0o755); err != nil {
		t.Fatal(err)
	}

	// LocalOnly init -> writes .git/info/exclude idempotently.
	res, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo, LocalOnly: true})
	if err != nil {
		t.Fatalf("InitRepoHooks local: %v", err)
	}
	if _, err := InitRepoHooks(context.Background(), InitRepoOptions{RepoDir: repo, LocalOnly: true}); err != nil {
		t.Fatalf("InitRepoHooks local second pass: %v", err)
	}
	exRaw, err := os.ReadFile(res.ExcludePath)
	if err != nil {
		t.Fatalf("read exclude: %v", err)
	}
	if strings.Count(string(exRaw), ".agents/hooks.json") != 1 || strings.Count(string(exRaw), ".codex/hooks.json") != 1 {
		t.Fatalf("expected idempotent exclude entries, got:\n%s", string(exRaw))
	}

	// Stale 0-byte lock vs fresh 0-byte lock.
	staleLock := filepath.Join(gitDir, "worktrees", "wt-1", "index.lock")
	freshLock := filepath.Join(gitDir, "index.lock")
	if err := os.WriteFile(staleLock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(freshLock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-20 * time.Minute)
	if err := os.Chtimes(staleLock, old, old); err != nil {
		t.Fatal(err)
	}
	removed, err := CleanStaleGitLocks(repo, 10*time.Minute)
	if err != nil {
		t.Fatalf("CleanStaleGitLocks: %v", err)
	}
	if len(removed) != 1 || removed[0] != staleLock {
		t.Fatalf("expected only stale lock removed, got %v", removed)
	}
	if _, err := os.Stat(freshLock); err != nil {
		t.Fatalf("fresh lock must not be removed: %v", err)
	}
}

func TestInstallEmbeddedSkillsRecursiveReferencesAndSymlink(t *testing.T) {
	sub, err := sddharness.EmbeddedSkillFS()
	if err != nil {
		t.Fatalf("EmbeddedSkillFS: %v", err)
	}
	refBytes, err := fs.ReadFile(sub, "references/cli-and-ops.md")
	if err != nil {
		t.Fatalf("expected references/cli-and-ops.md in EmbeddedSkillFS: %v", err)
	}
	if len(strings.TrimSpace(string(refBytes))) == 0 {
		t.Fatalf("expected non-empty references/cli-and-ops.md in EmbeddedSkillFS")
	}

	// Verify EmbeddedSkillSHA256 includes subdirectory files (differs from top-level-only hash).
	sha, err := sddharness.EmbeddedSkillSHA256()
	if err != nil {
		t.Fatalf("EmbeddedSkillSHA256: %v", err)
	}
	topEntries, err := fs.ReadDir(sub, ".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	hTop := sha256.New()
	for _, e := range topEntries {
		if e.IsDir() {
			continue
		}
		raw, err := fs.ReadFile(sub, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		hTop.Write([]byte(e.Name()))
		hTop.Write([]byte{0})
		hTop.Write(raw)
		hTop.Write([]byte{0})
	}
	topOnlySHA := hex.EncodeToString(hTop.Sum(nil))
	if sha == topOnlySHA {
		t.Fatalf("EmbeddedSkillSHA256 must hash nested references/ files recursively, got top-level-only hash %s", sha)
	}

	home := t.TempDir()
	// Create a dev symlink for codex skills/ctx that must be preserved when force=false.
	devTarget := t.TempDir()
	codexSkillDst := filepath.Join(home, ".codex", "skills", "ctx")
	if err := os.MkdirAll(filepath.Dir(codexSkillDst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(devTarget, codexSkillDst); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	gotSHA, _, _, err := InstallEmbeddedSkills(home, false)
	if err != nil {
		t.Fatalf("InstallEmbeddedSkills: %v", err)
	}
	if gotSHA != sha {
		t.Fatalf("expected sha %s, got %s", sha, gotSHA)
	}

	// Dev symlink must remain untouched.
	info, err := os.Lstat(codexSkillDst)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected codex dev symlink to be preserved, info=%v err=%v", info, err)
	}

	// agy and pi-go dirs must have references/cli-and-ops.md and .sdd-skill-sha256.
	for _, dir := range []string{
		filepath.Join(home, ".gemini", "config", "skills", "ctx"),
		filepath.Join(home, ".pi-go", "skills", "ctx"),
	} {
		dstRef := filepath.Join(dir, "references", "cli-and-ops.md")
		gotRef, err := os.ReadFile(dstRef)
		if err != nil {
			t.Fatalf("expected %s to be installed recursively: %v", dstRef, err)
		}
		if string(gotRef) != string(refBytes) {
			t.Fatalf("content mismatch in %s", dstRef)
		}
		shaRaw, err := os.ReadFile(filepath.Join(dir, ".sdd-skill-sha256"))
		if err != nil {
			t.Fatalf("read .sdd-skill-sha256 in %s: %v", dir, err)
		}
		if strings.TrimSpace(string(shaRaw)) != sha {
			t.Fatalf("expected .sdd-skill-sha256=%s, got %q", sha, string(shaRaw))
		}
	}
}
