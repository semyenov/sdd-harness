package openspec_test

import (
	"os"
	"path/filepath"
	"strings"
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

func TestArchiveChangeStructuralDeltaMerge(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "openspec", "specs", "demo"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "openspec", "changes", "evolve-demo", "specs", "demo"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "openspec", "changes", "evolve-demo", "proposal.md"), []byte("# Evolve\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "openspec", "changes", "evolve-demo", "tasks.md"), []byte("- [x] done\n"), 0o644)

	baseline := `# Capability: demo

## Requirements

### Requirement: Alpha
The system SHALL do old alpha.

#### Scenario: Old alpha
- **WHEN** old alpha runs
- **THEN** returns v1

### Requirement: Beta
The system SHALL do beta.

#### Scenario: Old beta
- **WHEN** beta runs
- **THEN** returns beta
`
	_ = os.WriteFile(filepath.Join(root, "openspec", "specs", "demo", "spec.md"), []byte(baseline), 0o644)

	delta := `# Capability: demo

## MODIFIED Requirements

### Requirement: Alpha
The system SHALL do new alpha v2.

#### Scenario: New alpha
- **WHEN** alpha runs
- **THEN** returns v2

## REMOVED Requirements

### Requirement: Beta
The system SHALL no longer do beta.

#### Scenario: Beta removed
- **WHEN** beta is invoked
- **THEN** it is absent

## ADDED Requirements

### Requirement: Gamma
The system SHALL provide gamma.

#### Scenario: Gamma works
- **WHEN** gamma runs
- **THEN** returns gamma
`
	_ = os.WriteFile(filepath.Join(root, "openspec", "changes", "evolve-demo", "specs", "demo", "spec.md"), []byte(delta), 0o644)

	if _, err := openspec.ArchiveChange(root, "evolve-demo"); err != nil {
		t.Fatalf("ArchiveChange: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "openspec", "specs", "demo", "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	merged := string(raw)
	if strings.Contains(merged, "## ADDED Requirements") || strings.Contains(merged, "## MODIFIED Requirements") || strings.Contains(merged, "## REMOVED Requirements") {
		t.Fatalf("merged baseline must not contain raw delta headers:\n%s", merged)
	}
	if strings.Contains(merged, "old alpha") || strings.Contains(merged, "### Requirement: Beta") {
		t.Fatalf("MODIFIED/REMOVED did not replace/remove old requirements:\n%s", merged)
	}
	if !strings.Contains(merged, "new alpha v2") || !strings.Contains(merged, "### Requirement: Gamma") {
		t.Fatalf("missing updated Alpha or added Gamma:\n%s", merged)
	}
	if strings.Count(merged, "# Capability: demo") != 1 || strings.Count(merged, "## Requirements") != 1 {
		t.Fatalf("expected single Capability and Requirements headings:\n%s", merged)
	}
	if issues := openspec.ValidateSpecMarkdown("openspec/specs/demo/spec.md", merged, false); len(issues) != 0 {
		t.Fatalf("merged baseline failed validation: %+v", issues)
	}
}

func TestNormalizeBaselineSpecsInRepository(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	specsDir := filepath.Join(repoRoot, "openspec", "specs")
	entries, err := os.ReadDir(specsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(specsDir, e.Name(), "spec.md")
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		norm := openspec.NormalizeBaselineSpec(string(raw), e.Name())
		for line := range strings.SplitSeq(norm, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "## ADDED Requirements" || trimmed == "## MODIFIED Requirements" || trimmed == "## REMOVED Requirements" {
				t.Fatalf("%s still contains raw delta heading %q after normalization", e.Name(), trimmed)
			}
		}
		if !strings.Contains(norm, "### Requirement:") {
			t.Fatalf("%s lost all requirements after normalization", e.Name())
		}
		if issues := openspec.ValidateSpecMarkdown("openspec/specs/"+e.Name()+"/spec.md", norm, false); len(issues) != 0 {
			t.Fatalf("%s failed ValidateSpecMarkdown after normalization: %+v", e.Name(), issues)
		}
	}
}

func TestNormalizeBaselineSpecCommonMarkFencesPreambleAndNonStickyRemove(t *testing.T) {
	raw := `# Capability: fenced

## Purpose

Preserved intro text with inline ` + "```code```" + ` snippet.

## Requirements

### Requirement: KeepMe
The system SHALL preserve tilde and nested backtick fences.

` + "~~~~markdown\n## REMOVED Requirements\n### Requirement: KeepMe\n~~~~" + `

` + "````markdown\n```\n### Requirement: FakeInsideNestedFence\n```\n````" + `

#### Scenario: Fences stay intact
- **WHEN** normalized
- **THEN** KeepMe remains intact

## REMOVED Requirements

### Requirement: NonExistent
The system SHALL remove NonExistent.

#### Scenario: Removed
- **WHEN** archived
- **THEN** removed

## Notes

### Requirement: AfterNonDeltaSection
The system SHALL NOT be deleted by a sticky REMOVE mode.

#### Scenario: Mode resets on H2
- **WHEN** normalized
- **THEN** AfterNonDeltaSection is kept
`
	norm := openspec.NormalizeBaselineSpec(raw, "fenced")
	if !strings.Contains(norm, "## Purpose") || !strings.Contains(norm, "Preserved intro text") {
		t.Fatalf("expected ## Purpose preamble to be preserved:\n%s", norm)
	}
	if !strings.Contains(norm, "### Requirement: KeepMe") || !strings.Contains(norm, "### Requirement: AfterNonDeltaSection") {
		t.Fatalf("expected KeepMe and AfterNonDeltaSection to survive normalization:\n%s", norm)
	}
	if strings.Contains(norm, "### Requirement: FakeInsideNestedFence\n\n####") {
		t.Fatalf("nested fence content must not become a separate requirement:\n%s", norm)
	}
	if issues := openspec.ValidateSpecMarkdown("openspec/specs/fenced/spec.md", norm, false); len(issues) != 0 {
		t.Fatalf("normalized fenced spec failed validation: %+v", issues)
	}
}

func TestMergeBaselineSpec3Way(t *testing.T) {
	base := `# Capability: tui-cli

## Requirements

### Requirement: Base Req
The system SHALL keep base behavior.

#### Scenario: Base works
- **WHEN** invoked
- **THEN** base works

### Requirement: Shared Req
The system SHALL do shared thing v1.

#### Scenario: Shared v1
- **WHEN** invoked
- **THEN** returns v1
`
	ours := `# Capability: tui-cli

## Requirements

### Requirement: Base Req
The system SHALL keep base behavior.

#### Scenario: Base works
- **WHEN** invoked
- **THEN** base works

### Requirement: Shared Req
The system SHALL do shared thing v1.

#### Scenario: Shared v1
- **WHEN** invoked
- **THEN** returns v1

### Requirement: Feature A
The system SHALL provide Feature A.

#### Scenario: Feature A works
- **WHEN** A is called
- **THEN** A succeeds
`
	theirs := `# Capability: tui-cli

## Requirements

### Requirement: Base Req
The system SHALL keep base behavior.

#### Scenario: Base works
- **WHEN** invoked
- **THEN** base works

### Requirement: Shared Req
The system SHALL do shared thing v2.

#### Scenario: Shared v2
- **WHEN** invoked
- **THEN** returns v2

### Requirement: Feature B
The system SHALL provide Feature B.

#### Scenario: Feature B works
- **WHEN** B is called
- **THEN** B succeeds
`

	// 1. Независимые ADDED требования + непересекающаяся правка Shared Req сливаются чисто.
	res, err := openspec.MergeBaselineSpec3Way(base, ours, theirs, "tui-cli")
	if err != nil {
		t.Fatalf("MergeBaselineSpec3Way: %v", err)
	}
	if !res.Clean {
		t.Fatalf("expected clean merge, got conflicts=%v", res.Conflicts)
	}
	for _, want := range []string{"### Requirement: Base Req", "### Requirement: Shared Req", "shared thing v2", "### Requirement: Feature A", "### Requirement: Feature B"} {
		if !strings.Contains(res.Merged, want) {
			t.Fatalf("expected %q in merged spec:\n%s", want, res.Merged)
		}
	}
	if issues := openspec.ValidateSpecMarkdown("openspec/specs/tui-cli/spec.md", res.Merged, false); len(issues) != 0 {
		t.Fatalf("merged spec failed ValidateSpecMarkdown: %+v", issues)
	}

	// 2. Идентичное добавление в обеих ветках дедуплицируется без конфликта.
	dupTheirs := ours
	resDup, err := openspec.MergeBaselineSpec3Way(base, ours, dupTheirs, "tui-cli")
	if err != nil || !resDup.Clean {
		t.Fatalf("expected clean dedup merge, got err=%v res=%+v", err, resDup)
	}
	if strings.Count(resDup.Merged, "### Requirement: Feature A") != 1 {
		t.Fatalf("expected Feature A deduplicated to 1 occurrence:\n%s", resDup.Merged)
	}

	// 3. Конфликтующие правки одного и того же Shared Req -> Clean=false с именем Shared Req.
	oursConflict := strings.ReplaceAll(ours, "shared thing v1", "shared thing ours-v3")
	resConflict, err := openspec.MergeBaselineSpec3Way(base, oursConflict, theirs, "tui-cli")
	if err != nil {
		t.Fatalf("MergeBaselineSpec3Way conflict: %v", err)
	}
	if resConflict.Clean {
		t.Fatalf("expected fail-closed conflict on Shared Req")
	}
	foundShared := false
	for _, c := range resConflict.Conflicts {
		if strings.Contains(c, "Shared Req") {
			foundShared = true
		}
	}
	if !foundShared {
		t.Fatalf("expected Shared Req in conflicts, got %v", resConflict.Conflicts)
	}

	// 4. Конфликт modify-vs-remove -> Clean=false с именем Shared Req.
	oursRemoved := `# Capability: tui-cli

## Requirements

### Requirement: Base Req
The system SHALL keep base behavior.

#### Scenario: Base works
- **WHEN** invoked
- **THEN** base works
`
	resModRem, err := openspec.MergeBaselineSpec3Way(base, oursRemoved, theirs, "tui-cli")
	if err != nil {
		t.Fatalf("MergeBaselineSpec3Way mod-vs-rem: %v", err)
	}
	if resModRem.Clean || len(resModRem.Conflicts) == 0 {
		t.Fatalf("expected fail-closed conflict on modify-vs-remove, got %+v", resModRem)
	}

	// 5. Полное удаление файла одной стороной vs добавление/изменение другой -> Clean=false (без воскрешения файла).
	resDelOurs, err := openspec.MergeBaselineSpec3Way(base, "", theirs, "tui-cli")
	if err != nil {
		t.Fatalf("MergeBaselineSpec3Way delete-vs-add (ours deleted): %v", err)
	}
	if resDelOurs.Clean || len(resDelOurs.Conflicts) == 0 {
		t.Fatalf("expected fail-closed conflict when ours deleted file and theirs modified/added, got %+v", resDelOurs)
	}
	resDelTheirs, err := openspec.MergeBaselineSpec3Way(base, ours, "", "tui-cli")
	if err != nil {
		t.Fatalf("MergeBaselineSpec3Way delete-vs-add (theirs deleted): %v", err)
	}
	if resDelTheirs.Clean || len(resDelTheirs.Conflicts) == 0 {
		t.Fatalf("expected fail-closed conflict when theirs deleted file and ours added, got %+v", resDelTheirs)
	}
}

func TestArchiveChangeSkipsUntouchedScaffoldPlaceholderWhenRealDeltaExists(t *testing.T) {
	root := t.TempDir()
	changeDir := filepath.Join(root, "openspec", "changes", "my-fix")
	for _, p := range []string{
		filepath.Join(changeDir, "specs", "my-fix"),
		filepath.Join(changeDir, "specs", "real-cap"),
	} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte("# Proposal\n\n## Why\nFix.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "design.md"), []byte("# Design\n\nSimple.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("# Tasks\n\n- [x] 1. Done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	placeholder := `# Capability: my-fix

## ADDED Requirements

### Requirement: my-fix
The system SHALL implement my-fix as specified in this change.

#### Scenario: Primary workflow succeeds
- **GIVEN** the required inputs are configured
- **WHEN** the my-fix workflow is executed
- **THEN** the system produces the expected verified result
`
	realDelta := `# Capability: real-cap

## ADDED Requirements

### Requirement: Real behavior
The system SHALL perform real behavior.

#### Scenario: Real behavior works
- **GIVEN** valid input
- **WHEN** invoked
- **THEN** returns real result
`
	if err := os.WriteFile(filepath.Join(changeDir, "specs", "my-fix", "spec.md"), []byte(placeholder), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "specs", "real-cap", "spec.md"), []byte(realDelta), 0o644); err != nil {
		t.Fatal(err)
	}

	if !openspec.IsScaffoldSpecPlaceholder(placeholder) {
		t.Fatalf("expected IsScaffoldSpecPlaceholder(placeholder)=true")
	}
	if openspec.IsScaffoldSpecPlaceholder(placeholder + "\n" + realDelta) {
		t.Fatalf("expected IsScaffoldSpecPlaceholder(mixed)=false")
	}

	if _, err := openspec.ArchiveChange(root, "my-fix"); err != nil {
		t.Fatalf("ArchiveChange failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "openspec", "specs", "real-cap", "spec.md")); err != nil {
		t.Fatalf("expected real-cap spec archived, got err: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "openspec", "specs", "my-fix", "spec.md")); !os.IsNotExist(err) {
		t.Fatalf("untouched scaffold placeholder must not be archived into openspec/specs/my-fix/spec.md")
	}
}

func TestValidateSpecMarkdownWordBoundaryWhenThen(t *testing.T) {
	badSpec := `# Capability: demo

## ADDED Requirements

### Requirement: Word boundary check
The system SHALL reject accidental substring matches.

#### Scenario: False positive check
- **GIVEN** a user tries to AUTHENTICATE WHENEVER requested
- The system processes it without actual clauses
`
	issues := openspec.ValidateSpecMarkdown("openspec/changes/demo/specs/demo/spec.md", badSpec, true)
	found := false
	for _, is := range issues {
		if strings.Contains(is.Message, "must include WHEN and THEN clauses") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected WHEN/THEN clause error for WHENEVER/AUTHENTICATE substrings, got %+v", issues)
	}

	goodSpec := `# Capability: demo

## ADDED Requirements

### Requirement: Word boundary check
The system SHALL accept real WHEN and THEN words.

#### Scenario: Real clauses
- **GIVEN** a valid user
- **when** the user logs in
- **then** access is granted
`
	if issues := openspec.ValidateSpecMarkdown("openspec/changes/demo/specs/demo/spec.md", goodSpec, true); len(issues) != 0 {
		t.Fatalf("expected valid spec with real WHEN/THEN clauses, got %+v", issues)
	}
}

func TestProposalAllowsNewCapabilitySkipsCodeFences(t *testing.T) {
	root := t.TempDir()
	changeDir := filepath.Join(root, "openspec", "changes", "fenced-optin")
	deltaDir := filepath.Join(changeDir, "specs", "custom-cap")
	if err := os.MkdirAll(deltaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "schema: spec-driven\ncanonical_capabilities:\n  - openspec-governance\n"
	if err := os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	proposalWithFencedExample := "# Proposal\n\nExample only:\n\n```yaml\nnew_capability: true\n```\n\n~~~yaml\nnew_capability: true\n~~~\n"
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte(proposalWithFencedExample), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("- [ ] task\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	delta := "# Capability: custom-cap\n\n## ADDED Requirements\n\n### Requirement: Demo\nThe system SHALL do demo.\n\n#### Scenario: Works\n- **GIVEN** input\n- **WHEN** run\n- **THEN** ok\n"
	if err := os.WriteFile(filepath.Join(deltaDir, "spec.md"), []byte(delta), 0o644); err != nil {
		t.Fatal(err)
	}

	issues := openspec.ValidateChange(root, "fenced-optin")
	found := false
	for _, is := range issues {
		if strings.Contains(is.Message, "not in canonical_capabilities") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected canonical_capabilities rejection when new_capability: true is only inside code fences, got %+v", issues)
	}
}

func TestValidateChangeName_RejectsTraversalAndReserved(t *testing.T) {
	root := t.TempDir()
	// Place a valid change-like structure outside openspec/changes/ to verify traversal cannot read or rename it.
	escapeDir := filepath.Join(root, "openspec", "specs")
	if err := os.MkdirAll(filepath.Join(escapeDir, "specs", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(escapeDir, "proposal.md"), []byte("# Escape\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(escapeDir, "tasks.md"), []byte("- [ ] task\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec := "## ADDED Requirements\n\n### Requirement: Escape\nThe system SHALL reject traversal.\n\n#### Scenario: Escaped\n- **GIVEN** a dir\n- **WHEN** read\n- **THEN** fail\n"
	if err := os.WriteFile(filepath.Join(escapeDir, "specs", "demo", "spec.md"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}

	badNames := []string{
		"../specs",
		"archive",
		"Archive",
		"ARCHIVE",
		".",
		"..",
		"nested/change",
		`win\change`,
	}
	for _, name := range badNames {
		issues := openspec.ValidateChange(root, name)
		if len(issues) == 0 {
			t.Fatalf("ValidateChange(%q) returned 0 issues, want rejection", name)
		}
		if !strings.Contains(strings.ToLower(issues[0].Message), "invalid change name") {
			t.Fatalf("ValidateChange(%q) issue = %+v, want invalid change name error before filesystem access", name, issues)
		}
		if _, err := openspec.ArchiveChange(root, name); err == nil {
			t.Fatalf("ArchiveChange(%q) succeeded, want error", name)
		}
		if _, _, ok := openspec.ChangeSpecBundle(root, name); ok {
			t.Fatalf("ChangeSpecBundle(%q) returned ok=true, want false", name)
		}
	}
	// Ensure escapeDir was not moved or removed by ArchiveChange("../specs").
	if _, err := os.Stat(filepath.Join(escapeDir, "proposal.md")); err != nil {
		t.Fatalf("escapeDir was mutated during rejected ArchiveChange: %v", err)
	}
}

func TestValidateChangeName_RejectsEmptyAndControlChars(t *testing.T) {
	root := t.TempDir()
	badNames := []string{
		"",
		"   ",
		"bad\x00name",
		"bad\nname",
		"bad\rname",
		"bad\tname",
		"bad\x1fname",
		"bad\x7fname",
		"bad\u0085name",
	}
	for _, name := range badNames {
		issues := openspec.ValidateChange(root, name)
		if len(issues) == 0 || !strings.Contains(strings.ToLower(issues[0].Message), "invalid change name") {
			t.Fatalf("ValidateChange(%q) = %+v, want invalid change name issue", name, issues)
		}
		if _, err := openspec.ArchiveChange(root, name); err == nil {
			t.Fatalf("ArchiveChange(%q) succeeded, want error", name)
		}
		if _, _, ok := openspec.ChangeSpecBundle(root, name); ok {
			t.Fatalf("ChangeSpecBundle(%q) returned ok=true, want false", name)
		}
	}
}

func TestValidateChangeName_AcceptsValidNames(t *testing.T) {
	root := t.TempDir()
	changeDir := filepath.Join(root, "openspec", "changes", "feat-valid-1")
	specDir := filepath.Join(changeDir, "specs", "openspec-governance")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte("# Proposal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("- [ ] task\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	delta := "# Capability: openspec-governance\n\n## ADDED Requirements\n\n### Requirement: Valid\nThe system SHALL accept valid names.\n\n#### Scenario: Accepted\n- **GIVEN** valid name\n- **WHEN** validated\n- **THEN** passes\n"
	if err := os.WriteFile(filepath.Join(specDir, "spec.md"), []byte(delta), 0o644); err != nil {
		t.Fatal(err)
	}

	if issues := openspec.ValidateChange(root, "feat-valid-1"); len(issues) != 0 {
		t.Fatalf("ValidateChange(feat-valid-1) unexpected issues: %+v", issues)
	}
	body, sum, ok := openspec.ChangeSpecBundle(root, "feat-valid-1")
	if !ok || body == "" || len(sum) != 64 {
		t.Fatalf("ChangeSpecBundle(feat-valid-1) = (len=%d, sum=%q, ok=%v), want valid bundle", len(body), sum, ok)
	}
}

func TestValidateChangeDir_RejectsSymlink(t *testing.T) {
	root := t.TempDir()
	escapeDir := filepath.Join(root, "openspec", "specs")
	if err := os.MkdirAll(filepath.Join(escapeDir, "specs", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(escapeDir, "proposal.md"), []byte("# Escape\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(escapeDir, "tasks.md"), []byte("- [ ] task\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec := "## ADDED Requirements\n\n### Requirement: Escape\nThe system SHALL reject symlinks.\n\n#### Scenario: Symlink\n- **GIVEN** a symlink\n- **WHEN** read\n- **THEN** fail\n"
	if err := os.WriteFile(filepath.Join(escapeDir, "specs", "demo", "spec.md"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}

	changesDir := filepath.Join(root, "openspec", "changes")
	if err := os.MkdirAll(changesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "specs"), filepath.Join(changesDir, "evil")); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	issues := openspec.ValidateChange(root, "evil")
	if len(issues) == 0 || !strings.Contains(strings.ToLower(issues[0].Message), "symlink") {
		t.Fatalf("ValidateChange(evil symlink) = %+v, want symlink rejection", issues)
	}
	if _, err := openspec.ArchiveChange(root, "evil"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "symlink") {
		t.Fatalf("ArchiveChange(evil symlink) err = %v, want symlink rejection", err)
	}
	if _, _, ok := openspec.ChangeSpecBundle(root, "evil"); ok {
		t.Fatal("ChangeSpecBundle(evil symlink) returned ok=true, want false")
	}
	if _, err := os.Stat(filepath.Join(escapeDir, "proposal.md")); err != nil {
		t.Fatalf("symlink target was mutated: %v", err)
	}
}
