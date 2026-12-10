package openspec

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createSampleGoRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/sampleapp\n\ngo 1.24\n",
		"cmd/sampleapp/main.go": `package main

import (
	"fmt"
	"example.com/sampleapp/internal/service"
)

func main() {
	fmt.Println(service.Greet("world"))
}
`,
		"internal/domain/domain.go": `package domain

type User struct {
	Name string
}
`,
		"internal/service/service.go": `package service

import "example.com/sampleapp/internal/domain"

func Greet(name string) string {
	u := domain.User{Name: name}
	return "hello " + u.Name
}
`,
		"internal/service/service_test.go": `package service

import "testing"

func TestGreet(t *testing.T) {
	if Greet("a") != "hello a" {
		t.Fatal("unexpected")
	}
}
`,
	}
	for rel, content := range files {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestGenerateDiscoverDrafts_PassesArchCheckAndIsDeterministic(t *testing.T) {
	root := createSampleGoRepo(t)

	rep, err := DiscoverRepository(context.Background(), root)
	if err != nil {
		t.Fatalf("DiscoverRepository: %v", err)
	}

	res, err := GenerateDiscoverDrafts(root, rep, DiscoverDraftOptions{})
	if err != nil {
		t.Fatalf("GenerateDiscoverDrafts: %v", err)
	}
	if len(res.Written) != 2 || len(res.Skipped) != 0 {
		t.Fatalf("unexpected result: written=%v skipped=%v", res.Written, res.Skipped)
	}

	archPath := filepath.Join(root, "openspec", "architecture.yaml")
	agentsPath := filepath.Join(root, "AGENTS.md")
	archRaw1, err := os.ReadFile(archPath)
	if err != nil {
		t.Fatalf("read architecture.yaml: %v", err)
	}
	agentsRaw1, err := os.ReadFile(agentsPath)
	if err != nil {
		t.Fatalf("read AGENTS.md: %v", err)
	}
	if !strings.Contains(string(agentsRaw1), "go test ./...") {
		t.Fatalf("expected verification command in AGENTS.md, got:\n%s", string(agentsRaw1))
	}

	checkRep, err := CheckArchitecture(context.Background(), root)
	if err != nil {
		t.Fatalf("CheckArchitecture failed on generated draft: %v", err)
	}
	if !checkRep.ManifestValid || len(checkRep.Violations) != 0 {
		t.Fatalf("expected CheckArchitecture valid with 0 violations, got valid=%v violations=%+v", checkRep.ManifestValid, checkRep.Violations)
	}

	// Re-run with Force: true and verify deterministic output.
	res2, err := GenerateDiscoverDrafts(root, rep, DiscoverDraftOptions{Force: true})
	if err != nil {
		t.Fatalf("GenerateDiscoverDrafts(force): %v", err)
	}
	if len(res2.Written) != 2 {
		t.Fatalf("expected 2 written on force, got: %v", res2.Written)
	}
	archRaw2, _ := os.ReadFile(archPath)
	agentsRaw2, _ := os.ReadFile(agentsPath)
	if !bytes.Equal(archRaw1, archRaw2) {
		t.Fatal("generated architecture.yaml is not deterministic")
	}
	if !bytes.Equal(agentsRaw1, agentsRaw2) {
		t.Fatal("generated AGENTS.md is not deterministic")
	}
}

func TestGenerateDiscoverDrafts_RespectsForce(t *testing.T) {
	root := createSampleGoRepo(t)
	archPath := filepath.Join(root, "openspec", "architecture.yaml")
	agentsPath := filepath.Join(root, "AGENTS.md")
	if err := os.MkdirAll(filepath.Dir(archPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archPath, []byte("custom-arch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentsPath, []byte("custom-agents\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := DiscoverRepository(context.Background(), root)
	if err != nil {
		t.Fatalf("DiscoverRepository: %v", err)
	}

	res, err := GenerateDiscoverDrafts(root, rep, DiscoverDraftOptions{Force: false})
	if err != nil {
		t.Fatalf("GenerateDiscoverDrafts: %v", err)
	}
	if len(res.Written) != 0 || len(res.Skipped) != 2 {
		t.Fatalf("expected 0 written and 2 skipped, got written=%v skipped=%v", res.Written, res.Skipped)
	}
	gotArch, _ := os.ReadFile(archPath)
	gotAgents, _ := os.ReadFile(agentsPath)
	if string(gotArch) != "custom-arch\n" || string(gotAgents) != "custom-agents\n" {
		t.Fatal("existing files were modified without --force")
	}
}
