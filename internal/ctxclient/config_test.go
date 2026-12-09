package ctxclient_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func TestUserConfigLoadSavePrecedenceAndNoSecrets(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "sdd-harness", "config.json")
	t.Setenv("SDD_CONFIG_PATH", cfgPath)
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("SDD_DEFAULT_AGENT", "")
	t.Setenv("SDD_WORKTREE_PARENT_DIR", "")
	t.Setenv("CONTROL_PLANE_TOKEN", "super-secret-token-never-persist")

	// Отсутствующий файл конфигурации возвращает встроенные значения по умолчанию без ошибки.
	cfg, err := ctxclient.LoadUserConfig()
	if err != nil {
		t.Fatalf("expected nil error for missing config, got %v", err)
	}
	if cfg.DefaultAgent != ctxclient.DefaultAgent || cfg.ControlPlaneURL != ctxclient.DefaultControlPlaneURL {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	// Сохраняем пользовательские настройки и проверяем повторную загрузку + отсутствие утечки секретов.
	err = ctxclient.SaveUserConfig(ctxclient.UserConfig{
		DefaultAgent:      "pigo",
		ControlPlaneURL:   "http://127.0.0.1:9999",
		WorktreeParentDir: "/tmp/wt-parent",
	})
	if err != nil {
		t.Fatalf("SaveUserConfig: %v", err)
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), "super-secret-token-never-persist") || strings.Contains(strings.ToLower(string(raw)), "token") {
		t.Fatalf("config file must never contain tokens or secrets: %s", string(raw))
	}

	loaded, err := ctxclient.LoadUserConfig()
	if err != nil {
		t.Fatalf("LoadUserConfig: %v", err)
	}
	if loaded.DefaultAgent != "pigo" || loaded.ControlPlaneURL != "http://127.0.0.1:9999" || loaded.WorktreeParentDir != "/tmp/wt-parent" {
		t.Fatalf("unexpected loaded config: %+v", loaded)
	}

	// Приоритет: flag > env > config > default.
	t.Setenv("CONTROL_PLANE_URL", "http://127.0.0.1:7777")
	t.Setenv("SDD_DEFAULT_AGENT", "codex")
	resolvedEnv, err := ctxclient.ResolveUserConfig(ctxclient.UserConfig{})
	if err != nil {
		t.Fatalf("ResolveUserConfig(env): %v", err)
	}
	if resolvedEnv.ControlPlaneURL != "http://127.0.0.1:7777" || resolvedEnv.DefaultAgent != "codex" || resolvedEnv.WorktreeParentDir != "/tmp/wt-parent" {
		t.Fatalf("expected env to override file while preserving worktree dir, got %+v", resolvedEnv)
	}

	resolvedFlag, err := ctxclient.ResolveUserConfig(ctxclient.UserConfig{
		DefaultAgent:    "agy",
		ControlPlaneURL: "http://127.0.0.1:8888",
	})
	if err != nil {
		t.Fatalf("ResolveUserConfig(flag): %v", err)
	}
	if resolvedFlag.DefaultAgent != "agy" || resolvedFlag.ControlPlaneURL != "http://127.0.0.1:8888" {
		t.Fatalf("expected flags to override env, got %+v", resolvedFlag)
	}

	// Поврежденная конфигурация безопасно откатывается к значениям по умолчанию с некритичной ошибкой.
	if err := os.WriteFile(cfgPath, []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	fallback, err := ctxclient.LoadUserConfig()
	if err == nil {
		t.Fatalf("expected non-fatal parse warning for corrupt config")
	}
	if fallback.DefaultAgent != ctxclient.DefaultAgent || fallback.ControlPlaneURL != ctxclient.DefaultControlPlaneURL {
		t.Fatalf("expected built-in defaults on corrupt config, got %+v", fallback)
	}

	// Устаревшее поле managed_repos в существующем config.json безопасно игнорируется.
	legacyJSON := `{"default_agent":"codex","control_plane_url":"http://127.0.0.1:8799","worktree_parent_dir":"/tmp/wt","managed_repos":[{"name":"old","path":"/tmp/old","role":"code"}]}`
	if err := os.WriteFile(cfgPath, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	compat, err := ctxclient.LoadUserConfig()
	if err != nil {
		t.Fatalf("expected legacy config with managed_repos to load without error, got %v", err)
	}
	if compat.DefaultAgent != "codex" || compat.WorktreeParentDir != "/tmp/wt" {
		t.Fatalf("unexpected compat config: %+v", compat)
	}

	// Недопустимый агент отклоняется при сохранении.
	if err := ctxclient.SaveUserConfig(ctxclient.UserConfig{DefaultAgent: "unknown"}); err == nil {
		t.Fatalf("expected error for unsupported agent")
	}
}

func TestUnifiedYAMLConfigLayersDaemonWakeAndAtomic0600(t *testing.T) {
	ctxHome := filepath.Join(t.TempDir(), ".ctx")
	t.Setenv("CTX_HOME", ctxHome)
	t.Setenv("SDD_CONFIG_PATH", "")
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("CTX_URL", "")
	t.Setenv("SDD_DEFAULT_AGENT", "")
	t.Setenv("SDD_WAKE_CODEX_RESUME", "")
	t.Setenv("SDD_WAKE_CODEX_BIN", "")

	notifyOff := false
	if err := ctxclient.SaveUserConfig(ctxclient.UserConfig{
		DefaultAgent:    "codex",
		ControlPlaneURL: "http://global:8799",
		ActorID:         "dev-1",
		Daemon: ctxclient.DaemonUserConfig{
			DesktopNotify: &notifyOff,
			Wake: ctxclient.DaemonWakeConfig{
				CodexResume: true,
				CodexBin:    "/opt/homebrew/bin/codex",
			},
		},
	}); err != nil {
		t.Fatalf("SaveUserConfig YAML: %v", err)
	}

	yamlPath := filepath.Join(ctxHome, "config.yaml")
	info, err := os.Stat(yamlPath)
	if err != nil {
		t.Fatalf("stat config.yaml: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions on config.yaml, got %04o", info.Mode().Perm())
	}

	// Project-level override in <repo>/.ctx/config.yaml + env override on URL.
	repoDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoDir, ".ctx"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".ctx", "config.yaml"), []byte("default_agent: agy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONTROL_PLANE_URL", "http://env:8799")

	resolved, err := ctxclient.ResolveUserConfigForDir(repoDir, ctxclient.UserConfig{})
	if err != nil {
		t.Fatalf("ResolveUserConfigForDir: %v", err)
	}
	if resolved.ControlPlaneURL != "http://env:8799" {
		t.Fatalf("expected env URL override, got %q", resolved.ControlPlaneURL)
	}
	if resolved.DefaultAgent != "agy" {
		t.Fatalf("expected repo .ctx/config.yaml to override default_agent to agy, got %q", resolved.DefaultAgent)
	}
	if !resolved.Daemon.Wake.CodexResume || resolved.Daemon.Wake.CodexBin != "/opt/homebrew/bin/codex" {
		t.Fatalf("expected daemon.wake preserved from global config.yaml, got %+v", resolved.Daemon.Wake)
	}
	if resolved.Daemon.DesktopNotify == nil || *resolved.Daemon.DesktopNotify {
		t.Fatalf("expected daemon.desktop_notify=false from global config.yaml, got %v", resolved.Daemon.DesktopNotify)
	}
}
