// Package ctxpaths centralizes canonical ~/.ctx user-home, config, credentials,
// daemon socket, log, state and personal source paths using Go stdlib only
// (safe for the <25 ms ctx hook fast-path).
package ctxpaths

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// DockerSocketPath is the default Unix socket path inside the agent-host container.
	DockerSocketPath = "/run/harness/harnessd.sock"
	// DockerStateDir is the default daemon state directory inside the agent-host container.
	DockerStateDir = "/run/harness"
	// LegacyHostSocketPath is the pre-unification host socket path used as a dial fallback.
	LegacyHostSocketPath = "/tmp/sdd-harnessd.sock"
	// MaxUnixSocketPathLen leaves safety headroom under the macOS 104-byte sockaddr_un.sun_path limit.
	MaxUnixSocketPathLen = 100
)

// HomeDir returns the canonical user CTX home directory: $CTX_HOME or ~/.ctx.
func HomeDir() (string, error) {
	if raw := strings.TrimSpace(os.Getenv("CTX_HOME")); raw != "" {
		return filepath.Clean(raw), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, ".ctx"), nil
}

// HomeDirFor returns <homeDir>/.ctx for an explicit home directory.
func HomeDirFor(userHome string) string {
	return filepath.Join(strings.TrimSpace(userHome), ".ctx")
}

// ConfigPath returns the canonical config path: $SDD_CONFIG_PATH or ~/.ctx/config.yaml.
func ConfigPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("SDD_CONFIG_PATH")); p != "" {
		return p, nil
	}
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "config.yaml"), nil
}

// LegacyConfigPaths returns ordered legacy fallback paths for reading pre-migration user configs.
func LegacyConfigPaths() []string {
	var out []string
	if home, err := HomeDir(); err == nil && home != "" {
		out = append(out, filepath.Join(home, "config.json"))
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		out = append(out, filepath.Join(xdg, "sdd-harness", "config.json"))
	}
	if userHome, err := os.UserHomeDir(); err == nil && userHome != "" {
		out = append(out, filepath.Join(userHome, ".config", "sdd-harness", "config.json"))
	}
	return dedupePaths(out)
}

// CredentialsPath returns the canonical credentials path with priority:
//  1. $SDD_CREDENTIALS_PATH
//  2. $CTX_HOME/credentials.json
//  3. $XDG_CONFIG_HOME/ctx/credentials.json
//  4. ~/.config/ctx/credentials.json
func CredentialsPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("SDD_CREDENTIALS_PATH")); p != "" {
		return p, nil
	}
	if ctxHome := strings.TrimSpace(os.Getenv("CTX_HOME")); ctxHome != "" {
		return filepath.Join(filepath.Clean(ctxHome), "credentials.json"), nil
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(filepath.Clean(xdg), "ctx", "credentials.json"), nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(userHome, ".config", "ctx", "credentials.json"), nil
}

// LegacyCredentialsPaths returns ordered legacy fallback paths for reading pre-migration credentials.
func LegacyCredentialsPaths() []string {
	var out []string
	if userHome, err := os.UserHomeDir(); err == nil && userHome != "" {
		out = append(out, filepath.Join(userHome, ".ctx", "credentials.json"))
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		out = append(out, filepath.Join(filepath.Clean(xdg), "sdd-harness", "credentials.json"))
	}
	if userHome, err := os.UserHomeDir(); err == nil && userHome != "" {
		out = append(out, filepath.Join(userHome, ".config", "sdd-harness", "credentials.json"))
	}
	return dedupePaths(out)
}

// StateDir returns the persistent daemon state directory (audit_spool, sse_cursor.json, recovery_snapshot.json):
// $SDD_HARNESS_STATE_DIR > /run/harness (when Docker socket exists) > ~/.ctx/state > /tmp/ctx-state-<uid>.
func StateDir() string {
	if raw := strings.TrimSpace(os.Getenv("SDD_HARNESS_STATE_DIR")); raw != "" {
		return filepath.Clean(raw)
	}
	if _, err := os.Stat(DockerSocketPath); err == nil {
		return DockerStateDir
	}
	if home, err := HomeDir(); err == nil && home != "" {
		return filepath.Join(home, "state")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("ctx-state-%d", os.Getuid()))
}

// DaemonSocketPath returns the canonical Unix socket path for CTX Daemon to listen on:
// $SDD_HARNESS_SOCK > /run/harness/harnessd.sock (if present) > ~/.ctx/daemon.sock (when <=100 bytes)
// > /tmp/ctx-<uid>.sock (macOS 104-byte sun_path safety fallback).
func DaemonSocketPath() string {
	if raw := strings.TrimSpace(os.Getenv("SDD_HARNESS_SOCK")); raw != "" {
		return filepath.Clean(raw)
	}
	if _, err := os.Stat(DockerSocketPath); err == nil {
		return DockerSocketPath
	}
	if home, err := HomeDir(); err == nil && home != "" {
		candidate := filepath.Join(home, "daemon.sock")
		if len(candidate) <= MaxUnixSocketPathLen {
			return candidate
		}
	}
	return shortTempSocketPath()
}

// DialSocketPath returns the Unix socket path for ctx hook / CLI clients to connect to.
// If $SDD_HARNESS_SOCK is unset and the canonical socket does not exist yet while the legacy
// /tmp/sdd-harnessd.sock is present, it falls back to the legacy socket to avoid split-brain during upgrades.
func DialSocketPath() string {
	if raw := strings.TrimSpace(os.Getenv("SDD_HARNESS_SOCK")); raw != "" {
		return filepath.Clean(raw)
	}
	if _, err := os.Stat(DockerSocketPath); err == nil {
		return DockerSocketPath
	}
	primary := DaemonSocketPath()
	if _, err := os.Stat(primary); err == nil {
		return primary
	}
	if _, err := os.Stat(LegacyHostSocketPath); err == nil {
		return LegacyHostSocketPath
	}
	return primary
}

// DaemonLogPath returns the canonical rotating daemon log path: ~/.ctx/daemon.log.
func DaemonLogPath() string {
	if home, err := HomeDir(); err == nil && home != "" {
		return filepath.Join(home, "daemon.log")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("ctx-daemon-%d.log", os.Getuid()))
}

// DaemonLogPathFor returns <userHome>/.ctx/daemon.log for an explicit user home directory.
func DaemonLogPathFor(userHome string) string {
	return filepath.Join(HomeDirFor(userHome), "daemon.log")
}

// SourcesDir returns the canonical local personal sources archive directory:
// $SDD_SOURCES_STATE_DIR > ~/.ctx/sources (with read-fallback to legacy ~/.local/state/sdd-harness/sources).
func SourcesDir() string {
	if raw := strings.TrimSpace(os.Getenv("SDD_SOURCES_STATE_DIR")); raw != "" {
		return filepath.Clean(raw)
	}
	if home, err := HomeDir(); err == nil && home != "" {
		return filepath.Join(home, "sources")
	}
	return filepath.Join(os.TempDir(), "ctx-sources-"+strconv.Itoa(os.Getuid()))
}

// LegacySourcesDir returns the pre-migration personal sources directory (~/.local/state/sdd-harness/sources).
func LegacySourcesDir() string {
	if userHome, err := os.UserHomeDir(); err == nil && userHome != "" {
		return filepath.Join(userHome, ".local", "state", "sdd-harness", "sources")
	}
	return ""
}

// OWACookiesPath returns the OWA cookie jar path: $OWA_COOKIES_PATH > ~/.ctx/owa-cookies.txt.
func OWACookiesPath() string {
	if raw := strings.TrimSpace(os.Getenv("OWA_COOKIES_PATH")); raw != "" {
		return filepath.Clean(raw)
	}
	if home, err := HomeDir(); err == nil && home != "" {
		return filepath.Join(home, "owa-cookies.txt")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("ctx-owa-cookies-%d.txt", os.Getuid()))
}

// IsManagedHomeDir reports whether dir is a canonical CTX or legacy sdd-harness private directory
// whose mode should be enforced to 0700.
func IsManagedHomeDir(dir string) bool {
	base := filepath.Base(filepath.Clean(dir))
	return base == ".ctx" || base == "ctx" || base == "sdd-harness" || base == "state" || base == "sources"
}

func shortTempSocketPath() string {
	return filepath.Join("/tmp", fmt.Sprintf("ctx-%d.sock", os.Getuid()))
}

func dedupePaths(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, p := range in {
		clean := filepath.Clean(strings.TrimSpace(p))
		if clean == "" || clean == "." || seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}
