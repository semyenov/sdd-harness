package ctxpaths

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCanonicalPathsUnderCTXHomeAndLongHomeSocketFallback(t *testing.T) {
	t.Setenv("SDD_CONFIG_PATH", "")
	t.Setenv("SDD_CREDENTIALS_PATH", "")
	t.Setenv("SDD_HARNESS_SOCK", "")
	t.Setenv("SDD_HARNESS_STATE_DIR", "")
	t.Setenv("SDD_SOURCES_STATE_DIR", "")
	t.Setenv("OWA_COOKIES_PATH", "")

	// 1. Short CTX_HOME: every file and socket lives inside CTX_HOME.
	shortHome := "/tmp/u/.ctx"
	t.Setenv("CTX_HOME", shortHome)

	cfg, err := ConfigPath()
	if err != nil || cfg != filepath.Join(shortHome, "config.yaml") {
		t.Fatalf("ConfigPath: got %q err=%v", cfg, err)
	}
	creds, err := CredentialsPath()
	if err != nil || creds != filepath.Join(shortHome, "credentials.json") {
		t.Fatalf("CredentialsPath: got %q err=%v", creds, err)
	}
	if got := StateDir(); got != filepath.Join(shortHome, "state") {
		t.Fatalf("StateDir: got %q", got)
	}
	if got := DaemonSocketPath(); got != filepath.Join(shortHome, "daemon.sock") {
		t.Fatalf("DaemonSocketPath (short): got %q", got)
	}
	if got := DaemonLogPath(); got != filepath.Join(shortHome, "daemon.log") {
		t.Fatalf("DaemonLogPath: got %q", got)
	}
	if got := SourcesDir(); got != filepath.Join(shortHome, "sources") {
		t.Fatalf("SourcesDir: got %q", got)
	}
	if got := OWACookiesPath(); got != filepath.Join(shortHome, "owa-cookies.txt") {
		t.Fatalf("OWACookiesPath: got %q", got)
	}

	// 2. Long CTX_HOME (>100 bytes): socket safely falls back to /tmp/ctx-<uid>.sock.
	longHome := "/tmp/" + strings.Repeat("a", 95) + "/.ctx"
	t.Setenv("CTX_HOME", longHome)

	sock := DaemonSocketPath()
	if len(sock) > MaxUnixSocketPathLen {
		t.Fatalf("expected socket path <= %d bytes for long CTX_HOME, got %d (%q)", MaxUnixSocketPathLen, len(sock), sock)
	}
	if !strings.HasPrefix(sock, "/tmp/ctx-") || !strings.HasSuffix(sock, ".sock") {
		t.Fatalf("expected /tmp/ctx-<uid>.sock fallback, got %q", sock)
	}
	// Persistent state dir still uses CTX_HOME even when socket falls back to /tmp.
	if got := StateDir(); got != filepath.Join(longHome, "state") {
		t.Fatalf("StateDir (long home): got %q", got)
	}
}

func TestExplicitEnvOverridesTakePrecedence(t *testing.T) {
	t.Setenv("CTX_HOME", "/tmp/ignored/.ctx")
	t.Setenv("SDD_CONFIG_PATH", "/tmp/custom-cfg.json")
	t.Setenv("SDD_CREDENTIALS_PATH", "/tmp/custom-creds.json")
	t.Setenv("SDD_HARNESS_SOCK", "/tmp/custom.sock")
	t.Setenv("SDD_HARNESS_STATE_DIR", "/tmp/custom-state")
	t.Setenv("SDD_SOURCES_STATE_DIR", "/tmp/custom-sources")
	t.Setenv("OWA_COOKIES_PATH", "/tmp/custom-owa.txt")

	if got, _ := ConfigPath(); got != "/tmp/custom-cfg.json" {
		t.Fatalf("ConfigPath override: %q", got)
	}
	if got, _ := CredentialsPath(); got != "/tmp/custom-creds.json" {
		t.Fatalf("CredentialsPath override: %q", got)
	}
	if got := DaemonSocketPath(); got != "/tmp/custom.sock" {
		t.Fatalf("DaemonSocketPath override: %q", got)
	}
	if got := DialSocketPath(); got != "/tmp/custom.sock" {
		t.Fatalf("DialSocketPath override: %q", got)
	}
	if got := StateDir(); got != "/tmp/custom-state" {
		t.Fatalf("StateDir override: %q", got)
	}
	if got := SourcesDir(); got != "/tmp/custom-sources" {
		t.Fatalf("SourcesDir override: %q", got)
	}
	if got := OWACookiesPath(); got != "/tmp/custom-owa.txt" {
		t.Fatalf("OWACookiesPath override: %q", got)
	}
}

func TestCredentialsPathPrecedenceAndLegacyFallbacks(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("SDD_CREDENTIALS_PATH", "")
	t.Setenv("CTX_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	// Default canonical path: ~/.config/ctx/credentials.json
	got, err := CredentialsPath()
	wantDefault := filepath.Join(fakeHome, ".config", "ctx", "credentials.json")
	if err != nil || got != wantDefault {
		t.Fatalf("default CredentialsPath: got %q err=%v, want %q", got, err, wantDefault)
	}

	// Legacy fallbacks include ~/.ctx/credentials.json and ~/.config/sdd-harness/credentials.json
	legacy := LegacyCredentialsPaths()
	wantCtxLegacy := filepath.Join(fakeHome, ".ctx", "credentials.json")
	wantSddLegacy := filepath.Join(fakeHome, ".config", "sdd-harness", "credentials.json")
	if len(legacy) < 2 || legacy[0] != wantCtxLegacy || legacy[1] != wantSddLegacy {
		t.Fatalf("LegacyCredentialsPaths: got %v, want [%q %q]", legacy, wantCtxLegacy, wantSddLegacy)
	}

	// XDG_CONFIG_HOME overrides default ~/.config
	xdgDir := filepath.Join(fakeHome, "xdg-cfg")
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	got, err = CredentialsPath()
	wantXDG := filepath.Join(xdgDir, "ctx", "credentials.json")
	if err != nil || got != wantXDG {
		t.Fatalf("XDG CredentialsPath: got %q err=%v, want %q", got, err, wantXDG)
	}

	// CTX_HOME overrides XDG_CONFIG_HOME (hermetic tests & containers)
	ctxHome := filepath.Join(fakeHome, "isolated-ctx")
	t.Setenv("CTX_HOME", ctxHome)
	got, err = CredentialsPath()
	wantCTX := filepath.Join(ctxHome, "credentials.json")
	if err != nil || got != wantCTX {
		t.Fatalf("CTX_HOME CredentialsPath: got %q err=%v, want %q", got, err, wantCTX)
	}

	// SDD_CREDENTIALS_PATH overrides everything
	explicit := filepath.Join(fakeHome, "explicit-creds.json")
	t.Setenv("SDD_CREDENTIALS_PATH", explicit)
	got, err = CredentialsPath()
	if err != nil || got != explicit {
		t.Fatalf("SDD_CREDENTIALS_PATH CredentialsPath: got %q err=%v, want %q", got, err, explicit)
	}
}
