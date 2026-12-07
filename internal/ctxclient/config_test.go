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
