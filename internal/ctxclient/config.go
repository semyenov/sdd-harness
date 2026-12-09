package ctxclient

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/renameio/v2"
	kjson "github.com/knadh/koanf/parsers/json"
	kyaml "github.com/knadh/koanf/parsers/yaml"
	kenv "github.com/knadh/koanf/providers/env/v2"
	kfile "github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
	"github.com/sdd-harness/sdd-harness/internal/ctxpaths"
	"gopkg.in/yaml.v3"
)

const (
	// DefaultControlPlaneURL -- единый локальный базовый URL control-plane для CLI и Makefile.
	DefaultControlPlaneURL = "http://127.0.0.1:8799"
	// DefaultAgent -- встроенный интерактивный CLI-агент по умолчанию.
	DefaultAgent = "agy"
)

// DaemonWakeConfig хранит несекретные настройки проактивного пробуждения агентов в CTX Daemon.
type DaemonWakeConfig struct {
	CodexResume bool   `json:"codex_resume,omitempty" yaml:"codex_resume,omitempty" koanf:"codex_resume"`
	CodexBin    string `json:"codex_bin,omitempty" yaml:"codex_bin,omitempty" koanf:"codex_bin"`
	AgyURL      string `json:"agy_url,omitempty" yaml:"agy_url,omitempty" koanf:"agy_url"`
	Command     string `json:"command,omitempty" yaml:"command,omitempty" koanf:"command"`
}

// DaemonUserConfig хранит несекретные настройки локального CTX Daemon.
type DaemonUserConfig struct {
	DesktopNotify *bool            `json:"desktop_notify,omitempty" yaml:"desktop_notify,omitempty" koanf:"desktop_notify"`
	Wake          DaemonWakeConfig `json:"wake,omitempty" yaml:"wake,omitempty" koanf:"wake"`
}

// UserConfig хранит локальные UX- и daemon-настройки разработчика без секретов.
// Bearer-токены, API-ключи и другие секреты намеренно исключены и НИКОГДА не должны сохраняться здесь.
type UserConfig struct {
	DefaultAgent      string           `json:"default_agent,omitempty" yaml:"default_agent,omitempty" koanf:"default_agent"`
	ControlPlaneURL   string           `json:"control_plane_url,omitempty" yaml:"control_plane_url,omitempty" koanf:"control_plane_url"`
	WorktreeParentDir string           `json:"worktree_parent_dir,omitempty" yaml:"worktree_parent_dir,omitempty" koanf:"worktree_parent_dir"`
	ActorID           string           `json:"actor_id,omitempty" yaml:"actor_id,omitempty" koanf:"actor_id"`
	Daemon            DaemonUserConfig `json:"daemon,omitempty" yaml:"daemon,omitempty" koanf:"daemon"`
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

// UserConfigPath возвращает путь к единому файлу конфигурации:
// $SDD_CONFIG_PATH > $CTX_HOME/config.yaml > ~/.ctx/config.yaml.
func UserConfigPath() (string, error) {
	return ctxpaths.ConfigPath()
}

func parserForConfigPath(path string) koanf.Parser {
	if strings.EqualFold(filepath.Ext(path), ".json") {
		return kjson.Parser()
	}
	return kyaml.Parser()
}

func loadConfigFileInto(k *koanf.Koanf, path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("read user config %s: %w", path, err)
	}
	if info.IsDir() {
		return false, fmt.Errorf("read user config %s: path is a directory", path)
	}
	if err := k.Load(kfile.Provider(path), parserForConfigPath(path)); err != nil {
		return true, fmt.Errorf("parse user config %s: %w", path, err)
	}
	return true, nil
}

func mergeConfigFromKoanf(cfg UserConfig, k *koanf.Koanf) (UserConfig, error) {
	var parsed UserConfig
	if err := k.Unmarshal("", &parsed); err != nil {
		return cfg, fmt.Errorf("unmarshal user config: %w", err)
	}
	if IsValidAgent(parsed.DefaultAgent) {
		cfg.DefaultAgent = strings.TrimSpace(parsed.DefaultAgent)
	}
	if u := strings.TrimSpace(parsed.ControlPlaneURL); u != "" {
		cfg.ControlPlaneURL = u
	}
	if d := strings.TrimSpace(parsed.WorktreeParentDir); d != "" {
		cfg.WorktreeParentDir = d
	}
	if a := strings.TrimSpace(parsed.ActorID); a != "" {
		cfg.ActorID = a
	}
	if parsed.Daemon.DesktopNotify != nil {
		v := *parsed.Daemon.DesktopNotify
		cfg.Daemon.DesktopNotify = &v
	}
	if parsed.Daemon.Wake.CodexResume {
		cfg.Daemon.Wake.CodexResume = true
	}
	if v := strings.TrimSpace(parsed.Daemon.Wake.CodexBin); v != "" {
		cfg.Daemon.Wake.CodexBin = v
	}
	if v := strings.TrimSpace(parsed.Daemon.Wake.AgyURL); v != "" {
		cfg.Daemon.Wake.AgyURL = v
	}
	if v := strings.TrimSpace(parsed.Daemon.Wake.Command); v != "" {
		cfg.Daemon.Wake.Command = v
	}
	return cfg, nil
}

func parseEnvBool(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

func loadUserConfigKoanf(repoDir string) (*koanf.Koanf, error) {
	k := koanf.New(".")
	path, err := UserConfigPath()
	if err != nil {
		return k, err
	}
	var warnErr error
	loaded, err := loadConfigFileInto(k, path)
	if err != nil {
		warnErr = err
	}
	// Прозрачный read-fallback со старых путей (~/.config/sdd-harness/config.json),
	// если $SDD_CONFIG_PATH не задан явно и новый ~/.ctx/config.yaml еще не создан.
	if !loaded && warnErr == nil && strings.TrimSpace(os.Getenv("SDD_CONFIG_PATH")) == "" {
		for _, legacy := range ctxpaths.LegacyConfigPaths() {
			if legacy == path {
				continue
			}
			ok, legErr := loadConfigFileInto(k, legacy)
			if legErr != nil {
				warnErr = legErr
				break
			}
			if ok {
				break
			}
		}
	}
	// Опциональный проектный оверрайд <repo>/.ctx/config.yaml (если отличается от глобального).
	if rd := strings.TrimSpace(repoDir); rd != "" {
		projCfg := filepath.Join(rd, ".ctx", "config.yaml")
		if filepath.Clean(projCfg) != filepath.Clean(path) {
			if _, pErr := loadConfigFileInto(k, projCfg); pErr != nil && warnErr == nil {
				warnErr = pErr
			}
		}
	}
	return k, warnErr
}

// LoadUserConfig читает локальные UX- и daemon-настройки без секретов с диска, дополняя отсутствующие поля
// встроенными значениями по умолчанию. Отсутствующие файлы возвращают значения по умолчанию без ошибки.
// Поврежденные или нечитаемые файлы все равно возвращают безопасные значения по умолчанию вместе с некритичной ошибкой.
func LoadUserConfig() (UserConfig, error) {
	return LoadUserConfigForDir("")
}

// LoadUserConfigForDir загружает глобальный ~/.ctx/config.yaml с опциональным наложением <repoDir>/.ctx/config.yaml.
func LoadUserConfigForDir(repoDir string) (UserConfig, error) {
	cfg := DefaultUserConfig()
	k, warnErr := loadUserConfigKoanf(repoDir)
	if warnErr != nil {
		return cfg, warnErr
	}
	merged, err := mergeConfigFromKoanf(cfg, k)
	if err != nil {
		return cfg, err
	}
	return merged, nil
}

// ResolveUserConfig вычисляет итоговые настройки без секретов со строгим приоритетом:
// явные переопределения флагов > переменные окружения > сохраненный файл конфигурации > значения по умолчанию.
func ResolveUserConfig(overrides UserConfig) (UserConfig, error) {
	return ResolveUserConfigForDir("", overrides)
}

// ResolveUserConfigForDir вычисляет итоговые настройки с учетом проектного <repoDir>/.ctx/config.yaml.
func ResolveUserConfigForDir(repoDir string, overrides UserConfig) (UserConfig, error) {
	cfg := DefaultUserConfig()
	k, warnErr := loadUserConfigKoanf(repoDir)
	if warnErr == nil {
		if merged, err := mergeConfigFromKoanf(cfg, k); err == nil {
			cfg = merged
		} else {
			warnErr = err
		}
	}

	envK := koanf.New(".")
	_ = envK.Load(kenv.Provider(".", kenv.Opt{
		TransformFunc: func(key, val string) (string, any) {
			v := strings.TrimSpace(val)
			if v == "" {
				return "", nil
			}
			switch key {
			case "SDD_DEFAULT_AGENT", "CTX_DEFAULT_AGENT":
				if IsValidAgent(v) {
					return "default_agent", v
				}
			case "CONTROL_PLANE_URL", "CTX_URL":
				return "control_plane_url", v
			case "SDD_WORKTREE_PARENT_DIR", "CTX_WORKTREE_PARENT_DIR":
				return "worktree_parent_dir", v
			case "SDD_ACTOR_ID", "CTX_ACTOR_ID":
				return "actor_id", v
			case "SDD_DESKTOP_NOTIFY", "CTX_DESKTOP_NOTIFY":
				if b, ok := parseEnvBool(v); ok {
					return "daemon.desktop_notify", b
				}
			case "SDD_WAKE_CODEX_RESUME", "CTX_WAKE_CODEX_RESUME":
				if b, ok := parseEnvBool(v); ok {
					return "daemon.wake.codex_resume", b
				}
			case "SDD_WAKE_CODEX_BIN", "CTX_WAKE_CODEX_BIN":
				return "daemon.wake.codex_bin", v
			case "SDD_WAKE_AGY_URL", "CTX_WAKE_AGY_URL":
				return "daemon.wake.agy_url", v
			case "SDD_WAKE_CMD", "CTX_WAKE_CMD":
				return "daemon.wake.command", v
			}
			return "", nil
		},
	}), nil)
	// Если задан явный SDD_WAKE_CODEX_RESUME=0 в env, он должен перекрыть true из файла.
	if envK.Exists("daemon.wake.codex_resume") {
		cfg.Daemon.Wake.CodexResume = envK.Bool("daemon.wake.codex_resume")
	}
	if merged, err := mergeConfigFromKoanf(cfg, envK); err == nil {
		cfg = merged
	}
	// CONTROL_PLANE_URL / SDD_* сохраняют приоритет над альтернативными CTX_* при одновременной установке.
	if envURL := strings.TrimSpace(os.Getenv("CONTROL_PLANE_URL")); envURL != "" {
		cfg.ControlPlaneURL = envURL
	}
	if envAgent := strings.TrimSpace(os.Getenv("SDD_DEFAULT_AGENT")); IsValidAgent(envAgent) {
		cfg.DefaultAgent = envAgent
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
	if flagActor := strings.TrimSpace(overrides.ActorID); flagActor != "" {
		cfg.ActorID = flagActor
	}
	if overrides.Daemon.DesktopNotify != nil {
		v := *overrides.Daemon.DesktopNotify
		cfg.Daemon.DesktopNotify = &v
	}
	if overrides.Daemon.Wake.CodexResume {
		cfg.Daemon.Wake.CodexResume = true
	}
	if v := strings.TrimSpace(overrides.Daemon.Wake.CodexBin); v != "" {
		cfg.Daemon.Wake.CodexBin = v
	}
	if v := strings.TrimSpace(overrides.Daemon.Wake.AgyURL); v != "" {
		cfg.Daemon.Wake.AgyURL = v
	}
	if v := strings.TrimSpace(overrides.Daemon.Wake.Command); v != "" {
		cfg.Daemon.Wake.Command = v
	}
	return cfg, warnErr
}

// SaveUserConfig атомарно сохраняет настройки без секретов в config.yaml (или JSON при явном .json пути)
// с правами 0600 в каталог 0700. Никогда не записывает токены или секреты.
func SaveUserConfig(cfg UserConfig) error {
	clean := UserConfig{
		ControlPlaneURL:   strings.TrimSpace(cfg.ControlPlaneURL),
		WorktreeParentDir: strings.TrimSpace(cfg.WorktreeParentDir),
		ActorID:           strings.TrimSpace(cfg.ActorID),
		Daemon: DaemonUserConfig{
			Wake: DaemonWakeConfig{
				CodexResume: cfg.Daemon.Wake.CodexResume,
				CodexBin:    strings.TrimSpace(cfg.Daemon.Wake.CodexBin),
				AgyURL:      strings.TrimSpace(cfg.Daemon.Wake.AgyURL),
				Command:     strings.TrimSpace(cfg.Daemon.Wake.Command),
			},
		},
	}
	if cfg.Daemon.DesktopNotify != nil {
		v := *cfg.Daemon.DesktopNotify
		clean.Daemon.DesktopNotify = &v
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
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	if dirInfo, err := os.Lstat(dir); err == nil && dirInfo.Mode()&os.ModeSticky == 0 && ctxpaths.IsManagedHomeDir(dir) {
		_ = os.Chmod(dir, 0o700)
	}

	var raw []byte
	if strings.EqualFold(filepath.Ext(path), ".json") {
		raw, err = json.MarshalIndent(clean, "", "  ")
		if err != nil {
			return err
		}
		raw = append(raw, '\n')
	} else {
		raw, err = yaml.Marshal(clean)
		if err != nil {
			return err
		}
	}
	return renameio.WriteFile(path, raw, 0o600)
}
