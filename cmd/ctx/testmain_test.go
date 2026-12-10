package main

import (
	"os"
	"strings"
	"testing"
)

const isolatedTestControlPlaneURL = "http://127.0.0.1:1"

// TestMain изолирует все CLI-тесты cmd/ctx от реального ~/.config/sdd-harness и живого control-plane (127.0.0.1:8799),
// чтобы прогоны `go test ./cmd/ctx/...` никогда не создавали мусорных задач в локальной БД разработчика.
func TestMain(m *testing.M) {
	tmpHome, err := os.MkdirTemp("", "sdd-ctx-cli-test-home-*")
	if err == nil {
		_ = os.Setenv("HOME", tmpHome)
		_ = os.Setenv("CTX_HOME", tmpHome+"/.ctx")
		_ = os.Setenv("XDG_CONFIG_HOME", tmpHome)
	}
	for _, k := range []string{
		"SDD_CONFIG_PATH",
		"SDD_CREDENTIALS_PATH",
		"SDD_HARNESS_SOCK",
		"SDD_HARNESS_STATE_DIR",
		"SDD_SOURCES_STATE_DIR",
		"OWA_COOKIES_PATH",
		"SDD_AUTH_TOKEN",
		"SDD_TOKEN",
		"SDD_API_KEY",
		"SDD_ACTOR_ID",
	} {
		_ = os.Setenv(k, "")
	}
	_ = os.Setenv("CONTROL_PLANE_URL", isolatedTestControlPlaneURL)
	_ = os.Setenv("SDD_CONTROL_PLANE_URL", isolatedTestControlPlaneURL)
	code := m.Run()
	if tmpHome != "" {
		_ = os.RemoveAll(tmpHome)
	}
	os.Exit(code)
}

func TestEnvironmentIsolatedFromLiveControlPlane(t *testing.T) {
	if got := strings.TrimSpace(os.Getenv("CONTROL_PLANE_URL")); got != isolatedTestControlPlaneURL {
		t.Fatalf("expected isolated CONTROL_PLANE_URL=%q, got %q", isolatedTestControlPlaneURL, got)
	}
	if got := strings.TrimSpace(os.Getenv("SDD_CONTROL_PLANE_URL")); got != isolatedTestControlPlaneURL {
		t.Fatalf("expected isolated SDD_CONTROL_PLANE_URL=%q, got %q", isolatedTestControlPlaneURL, got)
	}
	if home := os.Getenv("HOME"); !strings.Contains(home, "sdd-ctx-cli-test-home-") {
		t.Fatalf("expected isolated temp HOME, got %q", home)
	}
}
