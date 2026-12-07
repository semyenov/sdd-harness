package ctxclient

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultControlPlaneURL -- единый локальный базовый URL control-plane для CLI и Makefile.
	DefaultControlPlaneURL = "http://127.0.0.1:8799"
	// DefaultAgent -- встроенный интерактивный CLI-агент по умолчанию.
	DefaultAgent = "agy"
)

// UserConfig хранит локальные UX-настройки разработчика без секретов.
// Bearer-токены, API-ключи и другие секреты намеренно исключены и НИКОГДА не должны сохраняться здесь.
type UserConfig struct {
	DefaultAgent      string `json:"default_agent,omitempty"`
	ControlPlaneURL   string `json:"control_plane_url,omitempty"`
	WorktreeParentDir string `json:"worktree_parent_dir,omitempty"`
}

// DefaultUserConfig возвращает встроенные UX-настройки по умолчанию.
func DefaultUserConfig() UserConfig {
	return UserConfig{
		DefaultAgent:    DefaultAgent,
		ControlPlaneURL: DefaultControlPlaneURL,
	}
}

// IsValidAgent сообщает, является ли agent одним из поддерживаемых интерактивных CLI-агентов.
func IsValidAgent(agent string) bool {
	switch strings.TrimSpace(agent) {
	case "agy", "codex", "pigo":
		return true
	default:
		return false
	}
}

// UserConfigPath возвращает путь к локальному файлу конфигурации: сначала SDD_CONFIG_PATH,
// затем XDG_CONFIG_HOME/sdd-harness/config.json, затем ~/.config/sdd-harness/config.json.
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

// LoadUserConfig читает локальные UX-настройки без секретов с диска, дополняя отсутствующие поля
// встроенными значениями по умолчанию. Отсутствующие файлы возвращают значения по умолчанию без ошибки.
// Поврежденные или нечитаемые файлы все равно возвращают безопасные значения по умолчанию вместе с некритичной ошибкой.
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

// ResolveUserConfig вычисляет итоговые UX-настройки без секретов со строгим приоритетом:
// явные переопределения флагов > переменные окружения (CONTROL_PLANE_URL, SDD_DEFAULT_AGENT,
// SDD_WORKTREE_PARENT_DIR) > сохраненный файл конфигурации > встроенные значения по умолчанию.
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

// SaveUserConfig сохраняет UX-настройки без секретов по вычисленному пути конфигурации.
// Валидирует default_agent и никогда не записывает токены или секреты.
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
