package ctxclient

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultControlPlaneURL -- единый локальный базовый URL control-plane для CLI, TUI и Makefile.
	DefaultControlPlaneURL = "http://127.0.0.1:8799"
	// DefaultAgent -- встроенный интерактивный CLI-агент по умолчанию.
	DefaultAgent = "agy"

	// Роли управляемых репозиториев для мультирепозиторных портфелей SDD.
	RepoRoleAnalytics    = "analytics"
	RepoRoleArchitecture = "architecture"
	RepoRoleCode         = "code"
)

// ManagedRepo описывает один локальный репозиторий без секретов, управляемый ctx tui.
type ManagedRepo struct {
	Name           string `json:"name"`
	Path           string `json:"path"`
	Role           string `json:"role"` // analytics | architecture | code
	DefaultBaseRef string `json:"default_base_ref,omitempty"`
}

// WorkspaceConfig хранит опциональную локальную конфигурацию управляемого портфеля репозиториев
// по пути <repo>/.harness/workspace.json (никогда не хранит токены и секреты).
type WorkspaceConfig struct {
	ManagedRepos []ManagedRepo `json:"managed_repos,omitempty"`
}

// UserConfig хранит локальные UX-настройки разработчика без секретов.
// Bearer-токены, API-ключи и другие секреты намеренно исключены и НИКОГДА не должны сохраняться здесь.
type UserConfig struct {
	DefaultAgent      string        `json:"default_agent,omitempty"`
	ControlPlaneURL   string        `json:"control_plane_url,omitempty"`
	WorktreeParentDir string        `json:"worktree_parent_dir,omitempty"`
	ManagedRepos      []ManagedRepo `json:"managed_repos,omitempty"`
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

// IsValidRepoRole сообщает, является ли role поддерживаемой ролью управляемого репозитория.
func IsValidRepoRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case RepoRoleAnalytics, RepoRoleArchitecture, RepoRoleCode:
		return true
	default:
		return false
	}
}

// NormalizeManagedRepo валидирует и нормализует запись ManagedRepo.
func NormalizeManagedRepo(r ManagedRepo) (ManagedRepo, error) {
	p := strings.TrimSpace(r.Path)
	if p == "" {
		return ManagedRepo{}, fmt.Errorf("managed repo path is required")
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~/"))
		}
	}
	p = canonicalPath(p)
	role := strings.ToLower(strings.TrimSpace(r.Role))
	if role == "" {
		role = RepoRoleCode
	}
	if !IsValidRepoRole(role) {
		return ManagedRepo{}, fmt.Errorf("unsupported managed repo role %q (expected analytics, architecture, or code)", r.Role)
	}
	name := strings.TrimSpace(r.Name)
	if name == "" {
		name = filepath.Base(p)
	}
	return ManagedRepo{
		Name:           name,
		Path:           p,
		Role:           role,
		DefaultBaseRef: strings.TrimSpace(r.DefaultBaseRef),
	}, nil
}

// sanitizeManagedRepos нормализует и дедуплицирует управляемые репозитории по каноническому пути.
func sanitizeManagedRepos(in []ManagedRepo) []ManagedRepo {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]int, len(in))
	var out []ManagedRepo
	for _, raw := range in {
		norm, err := NormalizeManagedRepo(raw)
		if err != nil {
			continue
		}
		if idx, exists := seen[norm.Path]; exists {
			out[idx] = norm
			continue
		}
		seen[norm.Path] = len(out)
		out = append(out, norm)
	}
	return out
}

// UpsertManagedRepo добавляет или обновляет запись управляемого репозитория по каноническому пути.
func UpsertManagedRepo(repos []ManagedRepo, entry ManagedRepo) ([]ManagedRepo, error) {
	norm, err := NormalizeManagedRepo(entry)
	if err != nil {
		return nil, err
	}
	out := append([]ManagedRepo(nil), sanitizeManagedRepos(repos)...)
	for i := range out {
		if canonicalPath(out[i].Path) == norm.Path {
			out[i] = norm
			return out, nil
		}
	}
	return append(out, norm), nil
}

// RemoveManagedRepo удаляет управляемый репозиторий, совпадающий по пути.
func RemoveManagedRepo(repos []ManagedRepo, path string) []ManagedRepo {
	target := canonicalPath(path)
	var out []ManagedRepo
	for _, r := range repos {
		if canonicalPath(r.Path) == target {
			continue
		}
		out = append(out, r)
	}
	return out
}

// WorkspaceConfigPath возвращает <repoDir>/.harness/workspace.json.
func WorkspaceConfigPath(repoDir string) string {
	return filepath.Join(repoDir, ".harness", "workspace.json")
}

// LoadWorkspaceConfig читает опциональный .harness/workspace.json из repoDir.
// Отсутствующие файлы возвращают пустой WorkspaceConfig без ошибки.
func LoadWorkspaceConfig(repoDir string) (WorkspaceConfig, error) {
	if strings.TrimSpace(repoDir) == "" {
		return WorkspaceConfig{}, nil
	}
	p := WorkspaceConfigPath(repoDir)
	raw, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return WorkspaceConfig{}, nil
		}
		return WorkspaceConfig{}, fmt.Errorf("read workspace config %s: %w", p, err)
	}
	var cfg WorkspaceConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return WorkspaceConfig{}, fmt.Errorf("parse workspace config %s: %w", p, err)
	}
	cfg.ManagedRepos = sanitizeManagedRepos(cfg.ManagedRepos)
	return cfg, nil
}

// SaveWorkspaceConfig записывает .harness/workspace.json без секретов внутрь repoDir.
func SaveWorkspaceConfig(repoDir string, cfg WorkspaceConfig) error {
	if strings.TrimSpace(repoDir) == "" {
		return fmt.Errorf("repo directory is required")
	}
	clean := WorkspaceConfig{
		ManagedRepos: sanitizeManagedRepos(cfg.ManagedRepos),
	}
	p := WorkspaceConfigPath(repoDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return fmt.Errorf("create .harness dir: %w", err)
	}
	raw, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(raw, '\n'), 0o644)
}

// ResolveManagedRepos объединяет UserConfig.ManagedRepos и ManagedRepos из .harness/workspace.json,
// гарантируя присутствие текущего репозитория (с ролью code по умолчанию, если его нет в списке).
func ResolveManagedRepos(repoDir string, userCfg UserConfig) []ManagedRepo {
	var merged []ManagedRepo
	merged = append(merged, userCfg.ManagedRepos...)
	if strings.TrimSpace(repoDir) != "" {
		if wsCfg, err := LoadWorkspaceConfig(repoDir); err == nil {
			merged = append(merged, wsCfg.ManagedRepos...)
		}
	}
	result := sanitizeManagedRepos(merged)
	if strings.TrimSpace(repoDir) != "" {
		curPath := canonicalPath(repoDir)
		found := false
		for _, r := range result {
			if canonicalPath(r.Path) == curPath {
				found = true
				break
			}
		}
		if !found {
			cur := ManagedRepo{
				Name: filepath.Base(curPath),
				Path: curPath,
				Role: RepoRoleCode,
			}
			result = append([]ManagedRepo{cur}, result...)
		}
	}
	return result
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
	if len(disk.ManagedRepos) > 0 {
		cfg.ManagedRepos = sanitizeManagedRepos(disk.ManagedRepos)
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
	if len(overrides.ManagedRepos) > 0 {
		cfg.ManagedRepos = sanitizeManagedRepos(overrides.ManagedRepos)
	}
	return cfg, warnErr
}

// SaveUserConfig сохраняет UX-настройки без секретов по вычисленному пути конфигурации.
// Валидирует default_agent и никогда не записывает токены или секреты.
func SaveUserConfig(cfg UserConfig) error {
	clean := UserConfig{
		ControlPlaneURL:   strings.TrimSpace(cfg.ControlPlaneURL),
		WorktreeParentDir: strings.TrimSpace(cfg.WorktreeParentDir),
		ManagedRepos:      sanitizeManagedRepos(cfg.ManagedRepos),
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
