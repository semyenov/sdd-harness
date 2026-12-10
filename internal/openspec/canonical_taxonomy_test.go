package openspec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCanonicalFixture(t *testing.T, root, configYAML, changeName, proposalMD, capName string) {
	t.Helper()
	if configYAML != "" {
		cfgPath := filepath.Join(root, "openspec", "config.yaml")
		if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfgPath, []byte(configYAML), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	changeDir := filepath.Join(root, "openspec", "changes", changeName)
	specDir := filepath.Join(changeDir, "specs", capName)
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte(proposalMD), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("- [ ] Task 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	specContent := "## ADDED Requirements\n\n### Requirement: Sample\nThe system SHALL work.\n\n#### Scenario: Works\n- **GIVEN** input\n- **WHEN** invoked\n- **THEN** it succeeds\n"
	if err := os.WriteFile(filepath.Join(specDir, "spec.md"), []byte(specContent), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestValidateChange_CanonicalCapabilities(t *testing.T) {
	const cfgYAML = "schema: spec-driven\ncanonical_capabilities:\n  - ctx-cli-and-home\n  - openspec-governance\n"

	t.Run("canonical capability passes", func(t *testing.T) {
		root := t.TempDir()
		writeCanonicalFixture(t, root, cfgYAML, "add-flag", "# Proposal\nWhy\n", "ctx-cli-and-home")
		issues := ValidateChange(root, "add-flag")
		if len(issues) != 0 {
			t.Fatalf("expected 0 issues, got: %v", issues)
		}
	})

	t.Run("non-canonical capability without opt-in fails", func(t *testing.T) {
		root := t.TempDir()
		writeCanonicalFixture(t, root, cfgYAML, "fix-typo", "# Proposal\nWhy\n", "fix-typo")
		issues := ValidateChange(root, "fix-typo")
		if len(issues) == 0 {
			t.Fatal("expected validation issue for non-canonical capability, got none")
		}
		found := false
		for _, is := range issues {
			if strings.Contains(is.Message, "canonical_capabilities") && strings.Contains(is.Message, "fix-typo") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected canonical_capabilities issue, got: %v", issues)
		}
	})

	t.Run("non-canonical capability with frontmatter new_capability passes", func(t *testing.T) {
		root := t.TempDir()
		proposal := "---\nnew_capability: true\n---\n# Proposal\nNew architectural domain.\n"
		writeCanonicalFixture(t, root, cfgYAML, "new-domain", proposal, "new-domain")
		issues := ValidateChange(root, "new-domain")
		if len(issues) != 0 {
			t.Fatalf("expected 0 issues with new_capability: true, got: %v", issues)
		}
	})

	t.Run("non-canonical capability with body directive new_capability passes", func(t *testing.T) {
		root := t.TempDir()
		proposal := "# Proposal\n\nnew_capability: true\n"
		writeCanonicalFixture(t, root, cfgYAML, "new-domain-body", proposal, "new-domain-body")
		issues := ValidateChange(root, "new-domain-body")
		if len(issues) != 0 {
			t.Fatalf("expected 0 issues with body new_capability: true, got: %v", issues)
		}
	})

	t.Run("existing legacy capability in openspec/specs remains valid", func(t *testing.T) {
		root := t.TempDir()
		legacyDir := filepath.Join(root, "openspec", "specs", "legacy-cap")
		if err := os.MkdirAll(legacyDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeCanonicalFixture(t, root, cfgYAML, "update-legacy", "# Proposal\nUpdate legacy.\n", "legacy-cap")
		issues := ValidateChange(root, "update-legacy")
		if len(issues) != 0 {
			t.Fatalf("expected 0 issues for existing legacy capability, got: %v", issues)
		}
	})

	t.Run("empty canonical_capabilities allows any capability", func(t *testing.T) {
		root := t.TempDir()
		writeCanonicalFixture(t, root, "schema: spec-driven\n", "any-change", "# Proposal\nWhy\n", "custom-cap")
		issues := ValidateChange(root, "any-change")
		if len(issues) != 0 {
			t.Fatalf("expected 0 issues when canonical_capabilities is empty, got: %v", issues)
		}
	})
}
