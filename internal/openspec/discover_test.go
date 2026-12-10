package openspec

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func writeDiscoverTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestInspectDiscoveryState_Classifications(t *testing.T) {
	t.Run("greenfield", func(t *testing.T) {
		dir := t.TempDir()
		writeDiscoverTestFile(t, dir, "README.md", "# Empty repo\n")

		st, err := InspectDiscoveryState(dir)
		if err != nil {
			t.Fatalf("InspectDiscoveryState: %v", err)
		}
		if st.Status != DiscoveryStatusGreenfield {
			t.Fatalf("got status %q, want %q", st.Status, DiscoveryStatusGreenfield)
		}
		if st.HasCode {
			t.Fatalf("expected HasCode=false")
		}
		if len(st.MissingArtifacts) != 0 {
			t.Fatalf("expected empty missing_artifacts, got %v", st.MissingArtifacts)
		}
	})

	t.Run("needs_discovery", func(t *testing.T) {
		dir := t.TempDir()
		writeDiscoverTestFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.26\n")
		writeDiscoverTestFile(t, dir, "cmd/app/main.go", "package main\nfunc main() {}\n")

		st, err := InspectDiscoveryState(dir)
		if err != nil {
			t.Fatalf("InspectDiscoveryState: %v", err)
		}
		if st.Status != DiscoveryStatusNeedsDiscovery {
			t.Fatalf("got status %q, want %q", st.Status, DiscoveryStatusNeedsDiscovery)
		}
		wantMissing := []string{ArchitectureManifestRelPath, "AGENTS.md", "openspec/specs/"}
		if !reflect.DeepEqual(st.MissingArtifacts, wantMissing) {
			t.Fatalf("got missing %v, want %v", st.MissingArtifacts, wantMissing)
		}
	})

	t.Run("partial", func(t *testing.T) {
		dir := t.TempDir()
		writeDiscoverTestFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.26\n")
		writeDiscoverTestFile(t, dir, "openspec/architecture.yaml", "schema_version: v1\n")

		st, err := InspectDiscoveryState(dir)
		if err != nil {
			t.Fatalf("InspectDiscoveryState: %v", err)
		}
		if st.Status != DiscoveryStatusPartial {
			t.Fatalf("got status %q, want %q", st.Status, DiscoveryStatusPartial)
		}
		wantMissing := []string{"AGENTS.md", "openspec/specs/"}
		if !reflect.DeepEqual(st.MissingArtifacts, wantMissing) {
			t.Fatalf("got missing %v, want %v", st.MissingArtifacts, wantMissing)
		}
	})

	t.Run("complete", func(t *testing.T) {
		dir := t.TempDir()
		writeDiscoverTestFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.26\n")
		writeDiscoverTestFile(t, dir, "openspec/architecture.yaml", "schema_version: v1\n")
		writeDiscoverTestFile(t, dir, "AGENTS.md", "# Rules\n")
		writeDiscoverTestFile(t, dir, "openspec/specs/core/spec.md", "# Capability: core\n")

		st, err := InspectDiscoveryState(dir)
		if err != nil {
			t.Fatalf("InspectDiscoveryState: %v", err)
		}
		if st.Status != DiscoveryStatusComplete {
			t.Fatalf("got status %q, want %q", st.Status, DiscoveryStatusComplete)
		}
		if st.BaselineSpecCount != 1 {
			t.Fatalf("got baseline_spec_count=%d, want 1", st.BaselineSpecCount)
		}
		if len(st.MissingArtifacts) != 0 {
			t.Fatalf("expected empty missing_artifacts, got %v", st.MissingArtifacts)
		}
	})
}

func TestDiscoverRepository_FullScanAndSecretExclusion(t *testing.T) {
	dir := t.TempDir()
	writeDiscoverTestFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.26\n\nrequire github.com/jackc/pgx/v5 v5.7.0\n")
	writeDiscoverTestFile(t, dir, "cmd/app/main.go", "package main\nfunc main() {}\n")
	writeDiscoverTestFile(t, dir, "internal/store/store.go", "package store\n")
	writeDiscoverTestFile(t, dir, "internal/store/store_test.go", "package store\n")
	writeDiscoverTestFile(t, dir, "internal/store/migrations/001.sql", "CREATE TABLE t (id int);\n")
	writeDiscoverTestFile(t, dir, "Makefile", "test:\n\tgo test ./...\ncheck:\n\tgo vet ./...\n")
	writeDiscoverTestFile(t, dir, ".github/workflows/ci.yml", "name: CI\n")
	writeDiscoverTestFile(t, dir, ".harness/checks.json", "{}\n")

	// Secret files and ignored dirs that MUST NOT be read or leaked.
	secretToken := "SUPER_SECRET_TOKEN_DO_NOT_LEAK_987654"
	writeDiscoverTestFile(t, dir, ".env", "API_KEY="+secretToken+"\n")
	writeDiscoverTestFile(t, dir, ".env.local", "DB_PASS="+secretToken+"\n")
	writeDiscoverTestFile(t, dir, "credentials.json", `{"token":"`+secretToken+`"}`)
	writeDiscoverTestFile(t, dir, "private.key", secretToken)
	writeDiscoverTestFile(t, dir, "node_modules/pkg/index.js", "console.log('ignored')\n")

	rep1, err := DiscoverRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("DiscoverRepository 1: %v", err)
	}
	rep2, err := DiscoverRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("DiscoverRepository 2: %v", err)
	}
	if !reflect.DeepEqual(rep1, rep2) {
		t.Fatalf("DiscoverRepository is not deterministic")
	}

	if rep1.State.Status != DiscoveryStatusNeedsDiscovery {
		t.Fatalf("got status %q, want %q", rep1.State.Status, DiscoveryStatusNeedsDiscovery)
	}
	if len(rep1.Languages) == 0 || rep1.Languages[0].Language != "go" {
		t.Fatalf("expected primary language go, got %+v", rep1.Languages)
	}
	if !slices.Contains(rep1.Entrypoints, "cmd/app/main.go") {
		t.Fatalf("expected entrypoint cmd/app/main.go, got %v", rep1.Entrypoints)
	}
	if !slices.Contains(rep1.DatabaseMigrations, "internal/store/migrations") {
		t.Fatalf("expected migration dir internal/store/migrations, got %v", rep1.DatabaseMigrations)
	}
	if !slices.Contains(rep1.CIConfigs, ".github/workflows/ci.yml") || !slices.Contains(rep1.CIConfigs, ".harness/checks.json") {
		t.Fatalf("expected CI configs, got %v", rep1.CIConfigs)
	}
	if !slices.Contains(rep1.Tests.Commands, "make test") || !slices.Contains(rep1.Tests.Commands, "go test ./...") {
		t.Fatalf("expected test commands, got %v", rep1.Tests.Commands)
	}
	if rep1.Tests.TestFiles != 1 {
		t.Fatalf("expected 1 test file, got %d", rep1.Tests.TestFiles)
	}
	if !slices.Contains(rep1.Integrations, "postgres") {
		t.Fatalf("expected postgres integration, got %v", rep1.Integrations)
	}
	for _, l := range rep1.Languages {
		if l.Language == "javascript" {
			t.Fatalf("node_modules should be ignored, got languages %+v", rep1.Languages)
		}
	}

	rawJSON, err := json.Marshal(rep1)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	md := FormatDiscoverMarkdown(rep1)
	if strings.Contains(string(rawJSON), secretToken) || strings.Contains(md, secretToken) {
		t.Fatalf("secret leaked into report output")
	}
	if !strings.Contains(md, "# Brownfield Discovery Report") || !strings.Contains(md, "needs_discovery") {
		t.Fatalf("unexpected markdown output:\n%s", md)
	}
}

func TestDiscoverRepository_GoASTSymbolGraph(t *testing.T) {
	dir := t.TempDir()
	writeDiscoverTestFile(t, dir, "go.mod", "module example.com/astdemo\n\ngo 1.26\n")
	writeDiscoverTestFile(t, dir, "internal/billing/service.go", `package billing

type Store interface {
	Save() error
}

type Invoice struct {
	ID string
}

type Currency string

type unexportedHelper struct{}

func NewInvoice(id string) Invoice { return Invoice{ID: id} }

func (i Invoice) MethodIgnoredAsTopLevel() {}

func privateFunc() {}
`)
	writeDiscoverTestFile(t, dir, "internal/billing/service_test.go", `package billing

type TestOnlyExported struct{}
func TestSomething() {}
`)
	// Broken Go file must be skipped safely.
	writeDiscoverTestFile(t, dir, "internal/broken/bad.go", "package broken\nfunc (\n")

	rep, err := DiscoverRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("DiscoverRepository: %v", err)
	}
	if len(rep.SymbolGraph) != 1 {
		t.Fatalf("expected 1 package in SymbolGraph, got %+v", rep.SymbolGraph)
	}
	pkg := rep.SymbolGraph[0]
	if pkg.Dir != "internal/billing" || pkg.Package != "billing" {
		t.Fatalf("unexpected package entry: %+v", pkg)
	}
	want := []SymbolEntry{
		{Name: "Store", Kind: "interface"},
		{Name: "Invoice", Kind: "struct"},
		{Name: "Currency", Kind: "type"},
		{Name: "NewInvoice", Kind: "func"},
	}
	if len(pkg.Symbols) != len(want) {
		t.Fatalf("expected %d symbols %+v, got %+v", len(want), want, pkg.Symbols)
	}
	for i := range want {
		if pkg.Symbols[i] != want[i] {
			t.Fatalf("symbol[%d]: want %+v, got %+v", i, want[i], pkg.Symbols[i])
		}
	}
	md := FormatDiscoverMarkdown(rep)
	if !strings.Contains(md, "## Go AST Symbol Graph") || !strings.Contains(md, "Store (interface)") {
		t.Fatalf("expected symbol graph section in markdown:\n%s", md)
	}
}

func TestDiscoverRepository_GoASTSymbolGraphLimits(t *testing.T) {
	dir := t.TempDir()
	writeDiscoverTestFile(t, dir, "go.mod", "module example.com/astlimits\n\ngo 1.26\n")

	// 30 packages (> maxASTPackagesInReport=25), one with 20 symbols (> maxASTSymbolsPerPackage=15).
	for i := 0; i < 30; i++ {
		pkgDir := filepath.Join("internal", "pkg"+string(rune('a'+i/10))+string(rune('0'+i%10)))
		var sb strings.Builder
		sb.WriteString("package p\n")
		sb.WriteString("type ExportedIface interface{}\n")
		if i == 0 {
			for j := 0; j < 20; j++ {
				sb.WriteString("func ExportedFunc" + string(rune('A'+j)) + "() {}\n")
			}
		}
		writeDiscoverTestFile(t, dir, filepath.Join(pkgDir, "code.go"), sb.String())
	}

	rep, err := DiscoverRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("DiscoverRepository: %v", err)
	}
	if len(rep.SymbolGraph) != maxASTPackagesInReport {
		t.Fatalf("expected %d packages (capped), got %d", maxASTPackagesInReport, len(rep.SymbolGraph))
	}
	if len(rep.SymbolGraph[0].Symbols) != maxASTSymbolsPerPackage {
		t.Fatalf("expected %d symbols (capped), got %d", maxASTSymbolsPerPackage, len(rep.SymbolGraph[0].Symbols))
	}
	if rep.SymbolGraph[0].Symbols[0].Kind != "interface" {
		t.Fatalf("expected interface prioritized first, got %+v", rep.SymbolGraph[0].Symbols[0])
	}
}
