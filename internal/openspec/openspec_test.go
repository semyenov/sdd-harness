package openspec_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func TestValidateThisRepositoryOpenSpec(t *testing.T) {
	// Валидирует собственный каталог openspec/ репозитория sdd-harness.
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	issues := openspec.ValidateAllActive(repoRoot)
	if len(issues) != 0 {
		for _, is := range issues {
			t.Errorf("openspec issue: %s", is.String())
		}
	}
}

func TestValidateRejectsMalformedSpecAndArchivesValidChange(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "openspec", "changes", "add-demo", "specs", "demo"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "openspec", "changes", "add-demo", "proposal.md"), []byte("# Demo\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "openspec", "changes", "add-demo", "tasks.md"), []byte("- [ ] task 1\n"), 0o644)

	// Некорректная спецификация (нет глагола RFC 2119, нет Scenario).
	badSpec := "# Capability: demo\n\n## ADDED Requirements\n\n### Requirement: Weak\nDoes something.\n"
	specPath := filepath.Join(root, "openspec", "changes", "add-demo", "specs", "demo", "spec.md")
	_ = os.WriteFile(specPath, []byte(badSpec), 0o644)
	if issues := openspec.ValidateChange(root, "add-demo"); len(issues) < 2 {
		t.Fatalf("expected >=2 validation issues on bad spec, got %+v", issues)
	}

	// Корректная спецификация проходит проверку и чисто архивируется в openspec/specs/demo/spec.md.
	goodSpec := "# Capability: demo\n\n## ADDED Requirements\n\n### Requirement: Strong\nThe system SHALL greet users.\n\n#### Scenario: Greeting\n- **WHEN** called\n- **THEN** returns hello\n"
	_ = os.WriteFile(specPath, []byte(goodSpec), 0o644)
	if issues := openspec.ValidateChange(root, "add-demo"); len(issues) != 0 {
		t.Fatalf("expected valid spec, got issues: %+v", issues)
	}
	archived, err := openspec.ArchiveChange(root, "add-demo")
	if err != nil {
		t.Fatalf("ArchiveChange: %v", err)
	}
	if _, err := os.Stat(archived); err != nil {
		t.Fatalf("expected archived dir %s: %v", archived, err)
	}
	if _, err := os.Stat(filepath.Join(root, "openspec", "specs", "demo", "spec.md")); err != nil {
		t.Fatalf("expected merged baseline spec: %v", err)
	}
}

func TestChangeSpecBundleDeterministicHash(t *testing.T) {
	root := t.TempDir()
	specA := filepath.Join(root, "openspec", "changes", "demo", "specs", "alpha", "spec.md")
	specB := filepath.Join(root, "openspec", "changes", "demo", "specs", "beta", "spec.md")
	if err := os.MkdirAll(filepath.Dir(specA), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(specB), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(specA, []byte("# Alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(specB, []byte("# Beta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	body1, sha1, ok := openspec.ChangeSpecBundle(root, "demo")
	if !ok || sha1 == "" || body1 != "# Alpha\n\n---\n\n# Beta\n" {
		t.Fatalf("unexpected bundle: ok=%v sha=%q body=%q", ok, sha1, body1)
	}
	if err := os.WriteFile(specB, []byte("# Beta v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, sha2, ok := openspec.ChangeSpecBundle(root, "demo")
	if !ok || sha2 == sha1 {
		t.Fatalf("expected sha to change after spec edit: sha1=%q sha2=%q", sha1, sha2)
	}
}
