package openspec

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseArchitecture_ContainerIDAndSpecs(t *testing.T) {
	raw := []byte(`schema_version: v1
repo_id: org/demo
kind: platform
stack: go
containers:
  - id: ctx-cli
    kind: cli
    stack: go
components:
  - id: harness
    container_id: ctx-cli
    packages:
      - internal/harness/...
    specs:
      - c3-write-scope
      - auth
      - c3-write-scope
`)
	m, err := ParseArchitecture(raw)
	if err != nil {
		t.Fatalf("ParseArchitecture: %v", err)
	}
	if len(m.Components) != 1 {
		t.Fatalf("expected 1 component, got %d", len(m.Components))
	}
	c3 := m.Components[0]
	if c3.ContainerID != "ctx-cli" {
		t.Fatalf("expected container_id ctx-cli, got %q", c3.ContainerID)
	}
	if len(c3.Specs) != 2 || c3.Specs[0] != "auth" || c3.Specs[1] != "c3-write-scope" {
		t.Fatalf("expected deduplicated sorted specs [auth c3-write-scope], got %v", c3.Specs)
	}
}

func TestValidateArchitecture_UnknownContainerID(t *testing.T) {
	raw := []byte(`schema_version: v1
repo_id: org/demo
kind: platform
stack: go
containers:
  - id: ctx-cli
    kind: cli
components:
  - id: harness
    container_id: missing-container
    packages:
      - internal/harness
`)
	_, err := ParseArchitecture(raw)
	if err == nil || !strings.Contains(err.Error(), "unknown container_id") {
		t.Fatalf("expected unknown container_id error, got %v", err)
	}
}

func TestParseArchitecture_RustStackAndCargoDetect(t *testing.T) {
	raw := []byte(`schema_version: v1
repo_id: org/rust-svc
kind: service
stack: rust
containers:
  - id: worker
    kind: service
    stack: rust
components:
  - id: core
    container_id: worker
    packages:
      - src/...
`)
	m, err := ParseArchitecture(raw)
	if err != nil {
		t.Fatalf("ParseArchitecture(rust): %v", err)
	}
	if m.Stack != "rust" {
		t.Fatalf("expected stack rust, got %q", m.Stack)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("[package]\nname = \"demo\"\n"), 0o600); err != nil {
		t.Fatalf("write Cargo.toml: %v", err)
	}
	gen, err := GenerateArchitectureManifest(context.Background(), dir)
	if err != nil {
		t.Fatalf("GenerateArchitectureManifest: %v", err)
	}
	if gen.Stack != "rust" {
		t.Fatalf("expected detected stack rust, got %q", gen.Stack)
	}
}
