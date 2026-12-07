package ctxclient_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func TestResolveLocalTokenLoopbackOnly(t *testing.T) {
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("CONTROL_PLANE_TOKEN", "")
	t.Setenv("AGENT_CONTROL_PLANE_TOKEN", "")

	repo := t.TempDir()
	envDir := filepath.Join(repo, "deploy", "docker")
	if err := os.MkdirAll(envDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envDir, ".env"), []byte("AGENT_CONTROL_PLANE_TOKEN=local-secret-123\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Loopback URLs получают локальный токен из deploy/docker/.env.
	if got := ctxclient.ResolveLocalToken("http://127.0.0.1:8799", "", repo); got != "local-secret-123" {
		t.Fatalf("expected loopback 127.0.0.1 to resolve .env token, got %q", got)
	}
	if got := ctxclient.ResolveLocalToken("http://localhost:8799", "", repo); got != "local-secret-123" {
		t.Fatalf("expected localhost to resolve .env token, got %q", got)
	}

	// Не-loopback URL никогда не получает локальный токен из .env.
	if got := ctxclient.ResolveLocalToken("https://cp.example.com", "", repo); got != "" {
		t.Fatalf("expected non-loopback URL not to load .env token, got %q", got)
	}

	// Явно переданный токен имеет высший приоритет даже для удаленного URL.
	if got := ctxclient.ResolveLocalToken("https://cp.example.com", "explicit-tok", repo); got != "explicit-tok" {
		t.Fatalf("expected explicit token to win, got %q", got)
	}
}
