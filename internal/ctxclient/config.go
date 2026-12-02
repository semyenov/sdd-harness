package ctxclient

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultControlPlaneURL is the unified local control-plane base URL across CLI, TUI, and Makefile.
	DefaultControlPlaneURL = "http://127.0.0.1:8799"
	// DefaultAgent is the built-in default interactive agent CLI.
	DefaultAgent = "agy"
)

// UserConfig stores non-secret local developer UX preferences.
// Bearer tokens, API keys, and other secrets are intentionally excluded and MUST NEVER be persisted here.
type UserConfig struct {
	DefaultAgent      string `json:"default_agent,omitempty"`
	ControlPlaneURL   string `json:"control_plane_url,omitempty"`
	WorktreeParentDir string `json:"worktree_parent_dir,omitempty"`
}

// DefaultUserConfig returns the built-in UX defaults.
func DefaultUserConfig() UserConfig {
	return UserConfig{
		DefaultAgent:    DefaultAgent,
		ControlPlaneURL: DefaultControlPlaneURL,
	}
}

// IsValidAgent reports whether agent is one of the supported interactive agent CLIs.
func IsValidAgent(agent string) bool {
	switch strings.TrimSpace(agent) {
	case "agy", "codex", "pigo":
		return true
	default:
		return false
	}
}

// UserConfigPath returns the local configuration file path, honoring SDD_CONFIG_PATH
// first, then XDG_CONFIG_HOME/sdd-harness/config.json, then ~/.config/sdd-harness/config.json.
func UserConfigPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("SDD_CONFIG_PATH")); p != "" {
		return p, nil
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "sdd-harness", "config.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, ".config", "sdd-harness", "config.json"), nil
}

// LoadUserConfig reads non-secret local UX preferences from disk, merging missing fields
// with built-in defaults. Missing files return built-in defaults with a nil error.
// Corrupt or unreadable files still return safe built-in defaults alongside a non-fatal error.
func LoadUserConfig() (UserConfig, error) {
	cfg := DefaultUserConfig()
	path, err := UserConfigPath()
	if err != nil {
		return cfg, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("read user config %s: %w", path, err)
	}
	var disk UserConfig
	if err := json.Unmarshal(raw, &disk); err != nil {
		return cfg, fmt.Errorf("parse user config %s: %w", path, err)
	}
	if IsValidAgent(disk.DefaultAgent) {
		cfg.DefaultAgent = strings.TrimSpace(disk.DefaultAgent)
	}
	if u := strings.TrimSpace(disk.ControlPlaneURL); u != "" {
		cfg.ControlPlaneURL = u
	}
	if d := strings.TrimSpace(disk.WorktreeParentDir); d != "" {
		cfg.WorktreeParentDir = d
	}
	return cfg, nil
}

// ResolveUserConfig resolves effective non-secret UX preferences with strict precedence:
// explicit flag overrides > environment variables (CONTROL_PLANE_URL, SDD_DEFAULT_AGENT,
// SDD_WORKTREE_PARENT_DIR) > saved config file > built-in defaults.
func ResolveUserConfig(overrides UserConfig) (UserConfig, error) {
	cfg, warnErr := LoadUserConfig()

	if envAgent := strings.TrimSpace(os.Getenv("SDD_DEFAULT_AGENT")); IsValidAgent(envAgent) {
		cfg.DefaultAgent = envAgent
	}
	if envURL := strings.TrimSpace(os.Getenv("CONTROL_PLANE_URL")); envURL != "" {
		cfg.ControlPlaneURL = envURL
	}
	if envDir := strings.TrimSpace(os.Getenv("SDD_WORKTREE_PARENT_DIR")); envDir != "" {
		cfg.WorktreeParentDir = envDir
	}

	if flagAgent := strings.TrimSpace(overrides.DefaultAgent); flagAgent != "" {
		if !IsValidAgent(flagAgent) {
			return cfg, fmt.Errorf("unsupported agent %q (expected agy, codex, or pigo)", flagAgent)
		}
		cfg.DefaultAgent = flagAgent
	}
	if flagURL := strings.TrimSpace(overrides.ControlPlaneURL); flagURL != "" {
		cfg.ControlPlaneURL = flagURL
	}
	if flagDir := strings.TrimSpace(overrides.WorktreeParentDir); flagDir != "" {
		cfg.WorktreeParentDir = flagDir
	}
	return cfg, warnErr
}

// SaveUserConfig persists non-secret UX preferences to the resolved config path.
// It validates default_agent and never writes tokens or secrets.
func SaveUserConfig(cfg UserConfig) error {
	clean := UserConfig{
		ControlPlaneURL:   strings.TrimSpace(cfg.ControlPlaneURL),
		WorktreeParentDir: strings.TrimSpace(cfg.WorktreeParentDir),
	}
	if a := strings.TrimSpace(cfg.DefaultAgent); a != "" {
		if !IsValidAgent(a) {
			return fmt.Errorf("unsupported agent %q (expected agy, codex, or pigo)", a)
		}
		clean.DefaultAgent = a
	} else {
		clean.DefaultAgent = DefaultAgent
	}
	if clean.ControlPlaneURL == "" {
		clean.ControlPlaneURL = DefaultControlPlaneURL
	}

	path, err := UserConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	raw, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(path, raw, 0o600)
}
