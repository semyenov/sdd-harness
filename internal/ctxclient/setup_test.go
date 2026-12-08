package ctxclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		})
	}
}

func TestInitRepoHooksPortable(t *testing.T) {
	repo := t.TempDir()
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
