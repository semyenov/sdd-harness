package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestOpenVikingHeaderAntiSpoofingAndInactiveActorFailClosed(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()

	_ = mem.UpsertActor(ctx, store.Actor{ID: "dev-1", Name: "Dev 1", Role: contracts.RoleMember, TokenHash: store.HashToken("dev-tok"), Active: true})
	_ = mem.UpsertActor(ctx, store.Actor{ID: "disabled-1", Name: "Disabled", Role: contracts.RoleMember, TokenHash: store.HashToken("disabled-tok"), Active: false})

	var mu sync.Mutex
	var seenUser, seenRole string
	ovSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenUser = r.Header.Get("X-OpenViking-User")
		seenRole = r.Header.Get("X-OpenViking-Role")
		mu.Unlock()
		_, _ = w.Write([]byte(`{"status":"ok","result":{"resources":[]}}`))
	}))
	defer ovSrv.Close()

	ovClient := openviking.NewClient(ovSrv.URL, "ov-secret")
	defer ovClient.CloseIdleConnections()

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := NewRouter(Dependencies{Repo: mem, OV: ovClient, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Клиент пытается подделать X-OpenViking-User/Role: admin -> сервер срезает и подставляет dev-1/user.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/search?q=demo&mode=hybrid", nil)
	req.Header.Set("Authorization", "Bearer dev-tok")
	req.Header.Set("X-OpenViking-User", "admin")
	req.Header.Set("X-OpenViking-Role", "admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/search status=%d, want 200", resp.StatusCode)
	}
	mu.Lock()
	gotUser, gotRole := seenUser, seenRole
	mu.Unlock()
	if gotUser != "dev-1" || gotRole != "user" {
		t.Fatalf("expected server-injected dev-1/user, got %q/%q", gotUser, gotRole)
	}

	// 2. Неактивный актор отклоняется fail-closed (401).
	reqDisabled, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/search?q=demo", nil)
	reqDisabled.Header.Set("Authorization", "Bearer disabled-tok")
	respDisabled, err := http.DefaultClient.Do(reqDisabled)
	if err != nil {
		t.Fatal(err)
	}
	_ = respDisabled.Body.Close()
	if respDisabled.StatusCode != http.StatusUnauthorized {
		t.Fatalf("inactive actor status=%d, want 401", respDisabled.StatusCode)
	}
}

func TestDockerConfigsIsolateAgentHostFromOpenViking(t *testing.T) {
	root := filepath.Join("..", "..")
	composeRaw, err := os.ReadFile(filepath.Join(root, "deploy", "docker", "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	compose := string(composeRaw)
	if !strings.Contains(compose, "cp-internal:") || !strings.Contains(compose, "internal: true") {
		t.Fatalf("docker-compose.yml missing internal cp-internal network")
	}
	if strings.Contains(compose, "OPENVIKING_MCP_URL") {
		t.Fatalf("docker-compose.yml must not expose OPENVIKING_MCP_URL to agent-host")
	}

	fastComposeRaw, err := os.ReadFile(filepath.Join(root, "deploy", "docker", "docker-compose.fast.yml"))
	if err != nil {
		t.Fatal(err)
	}
	fastCompose := string(fastComposeRaw)
	if !strings.Contains(fastCompose, "host.docker.internal:host-gateway") ||
		!strings.Contains(fastCompose, "- cp-internal") ||
		!strings.Contains(fastCompose, "- ov-egress") {
		t.Fatalf("docker-compose.fast.yml must wire openviking to host.docker.internal via ov-egress and keep cp-internal")
	}
	if strings.Contains(fastCompose, "- sdd-net") {
		t.Fatalf("docker-compose.fast.yml must not attach openviking to sdd-net")
	}

	codexConfRaw, err := os.ReadFile(filepath.Join(root, "deploy", "docker", "openviking.codex.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(codexConfRaw), "http://host.docker.internal:11434/v1") {
		t.Fatalf("openviking.codex.conf must point embeddings to host.docker.internal:11434/v1")
	}

	ovConfRaw, err := os.ReadFile(filepath.Join(root, "deploy", "docker", "openviking.conf.template"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ovConfRaw), "llm-proxy") {
		t.Fatalf("openviking.conf.template must route embedding/vlm through llm-proxy")
	}

	for _, name := range []string{"agy-mcp-config.json", "codex-config.toml", "pigo-config.json"} {
		raw, err := os.ReadFile(filepath.Join(root, "deploy", "docker", "configs", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if strings.Contains(string(raw), "openviking:1933") {
			t.Fatalf("%s must not point agent-host directly to openviking:1933", name)
		}
		if !strings.Contains(string(raw), "ctx-serve:8080/mcp") {
			t.Fatalf("%s must keep ctx-serve MCP endpoint", name)
		}
		if strings.Contains(string(raw), "sdd-control-plane") {
			t.Fatalf("%s must not use legacy sdd-control-plane alias", name)
		}
	}
}
