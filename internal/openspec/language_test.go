package openspec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigLanguageNormalizationAndEffective(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Empty language -> backward-compatible effective "en".
	if err := os.WriteFile(filepath.Join(dir, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, issues := ValidateConfig(dir)
	if len(issues) != 0 {
		t.Fatalf("expected no config issues when language omitted, got %v", issues)
	}
	if cfg.Language != "" || cfg.EffectiveLanguage() != LanguageEN {
		t.Fatalf("unexpected empty language config: lang=%q eff=%q", cfg.Language, cfg.EffectiveLanguage())
	}

	// Mixed-case RU -> normalized "ru".
	if err := os.WriteFile(filepath.Join(dir, "openspec", "config.yaml"), []byte("schema: spec-driven\nlanguage: RU\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, issues = ValidateConfig(dir)
	if len(issues) != 0 {
		t.Fatalf("expected no config issues for language=RU, got %v", issues)
	}
	if cfg.Language != LanguageRU || cfg.EffectiveLanguage() != LanguageRU {
		t.Fatalf("expected ru/ru, got lang=%q eff=%q", cfg.Language, cfg.EffectiveLanguage())
	}

	// Unsupported language -> validation issue on openspec/config.yaml.
	if err := os.WriteFile(filepath.Join(dir, "openspec", "config.yaml"), []byte("schema: spec-driven\nlanguage: de\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, issues = ValidateConfig(dir)
	if len(issues) != 1 || issues[0].Path != "openspec/config.yaml" || !strings.Contains(issues[0].Message, "ru or en") {
		t.Fatalf("expected unsupported language issue, got %v", issues)
	}
}

func TestSetConfigLanguagePreservesExistingSections(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "openspec", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := "# Project OpenSpec config\nschema: spec-driven\n\ncanonical_capabilities:\n  - openspec-governance\n\nrules:\n  specs:\n    - \"Keep RFC 2119 verbs.\"\n"
	if err := os.WriteFile(cfgPath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := SetConfigLanguage(dir, "ru"); err != nil {
		t.Fatalf("SetConfigLanguage(ru): %v", err)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"# Project OpenSpec config", "schema: spec-driven", "language: ru", "canonical_capabilities:", "- openspec-governance", "Keep RFC 2119 verbs."} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q to be preserved in config.yaml:\n%s", want, text)
		}
	}

	// Switch to en updates existing line in place without duplicating language:.
	if err := SetConfigLanguage(dir, "EN"); err != nil {
		t.Fatalf("SetConfigLanguage(EN): %v", err)
	}
	raw, err = os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(raw), "language:") != 1 || !strings.Contains(string(raw), "language: en") {
		t.Fatalf("expected single language: en line, got:\n%s", string(raw))
	}

	// Unsupported value returns error without mutating file.
	if err := SetConfigLanguage(dir, "fr"); err == nil {
		t.Fatalf("expected error for unsupported language")
	}

	// Creating config.yaml when missing.
	freshDir := t.TempDir()
	if err := SetConfigLanguage(freshDir, "ru"); err != nil {
		t.Fatalf("SetConfigLanguage on fresh dir: %v", err)
	}
	cfg, err := LoadConfig(freshDir)
	if err != nil || cfg.Language != LanguageRU {
		t.Fatalf("expected loaded language=ru, got cfg=%+v err=%v", cfg, err)
	}
}

func TestValidateSpecLanguageAndRepoLanguages(t *testing.T) {
	ruSpec := `# Capability: openspec-governance

## ADDED Requirements

### Requirement: Валидация конфигурации OpenSpec
Система SHALL проверять файл ` + "`openspec/config.yaml`" + ` через ` + "`LoadConfig`" + ` и ` + "`HTTP`" + ` API OpenViking.

#### Scenario: Корректная загрузка параметров
- **GIVEN** в репозитории задан файл ` + "`openspec/config.yaml`" + `
- **WHEN** выполняется ` + "`ctx agent spec validate --dir .`" + `
- **THEN** валидатор возвращает успешный результат без ошибок
`
	enSpec := `# Capability: openspec-governance

## ADDED Requirements

### Requirement: Validate OpenSpec configuration
The system SHALL validate ` + "`openspec/config.yaml`" + ` and report invalid settings before archiving changes.

#### Scenario: Valid configuration succeeds
- **GIVEN** the repository contains a valid configuration file
- **WHEN** the user runs the validation command
- **THEN** the validator finishes without errors
`

	if issues := ValidateSpecLanguage("spec.md", ruSpec, LanguageRU); len(issues) != 0 {
		t.Fatalf("expected Russian spec to pass language=ru, got %v", issues)
	}
	if issues := ValidateSpecLanguage("spec.md", enSpec, LanguageRU); len(issues) == 0 {
		t.Fatalf("expected English spec to fail language=ru")
	}
	if issues := ValidateSpecLanguage("spec.md", enSpec, LanguageEN); len(issues) != 0 {
		t.Fatalf("expected English spec to pass language=en, got %v", issues)
	}
	if issues := ValidateSpecLanguage("spec.md", ruSpec, LanguageEN); len(issues) == 0 {
		t.Fatalf("expected Russian spec to fail language=en")
	}
	if issues := ValidateSpecLanguage("spec.md", enSpec, ""); len(issues) != 0 {
		t.Fatalf("expected empty language to skip check, got %v", issues)
	}

	// ValidateRepoLanguages checks baseline specs and active changes.
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "openspec", "specs", "openspec-governance"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "openspec", "config.yaml"), []byte("schema: spec-driven\nlanguage: ru\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "openspec", "specs", "openspec-governance", "spec.md"), []byte(enSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	if issues := ValidateRepoLanguages(repo, ""); len(issues) == 0 {
		t.Fatalf("expected ValidateRepoLanguages to catch English baseline spec under language=ru")
	}
	if err := os.WriteFile(filepath.Join(repo, "openspec", "specs", "openspec-governance", "spec.md"), []byte(ruSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	if issues := ValidateRepoLanguages(repo, ""); len(issues) != 0 {
		t.Fatalf("expected ValidateRepoLanguages to pass on Russian baseline spec, got %v", issues)
	}
}

func TestIsLocalizedScaffoldSpecPlaceholder(t *testing.T) {
	ruPlaceholder := `# Capability: openspec-governance

## ADDED Requirements

### Requirement: demo
Система SHALL реализовать demo в соответствии с данным изменением.

#### Scenario: Основной сценарий выполняется успешно
- **GIVEN** необходимые входные данные настроены
- **WHEN** выполняется сценарий openspec-governance
- **THEN** система формирует ожидаемый проверенный результат
`
	if !IsLocalizedScaffoldSpecPlaceholder(ruPlaceholder) {
		t.Fatalf("expected Russian scaffold placeholder to be detected")
	}
	edited := strings.ReplaceAll(ruPlaceholder, "Система SHALL реализовать demo в соответствии с данным изменением.", "Система SHALL проверять новый контракт.")
	if IsLocalizedScaffoldSpecPlaceholder(edited) {
		t.Fatalf("expected edited Russian spec not to match placeholder")
	}
}

func TestGenerateDiscoverDraftsRespectsLanguage(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "openspec", "config.yaml"), []byte("schema: spec-driven\nlanguage: ru\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := &DiscoverReport{
		RootDir:   repo,
		Languages: []LanguageStat{{Language: "go", Files: 3}},
		Modules:   []ModuleSummary{{Path: "internal/app", Files: 3}},
	}
	res, err := GenerateDiscoverDrafts(repo, rep, DiscoverDraftOptions{})
	if err != nil {
		t.Fatalf("GenerateDiscoverDrafts: %v", err)
	}
	if len(res.Written) != 2 {
		t.Fatalf("expected 2 written drafts, got %+v", res)
	}
	agentsRaw, err := os.ReadFile(filepath.Join(repo, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agentsRaw), "# Правила проекта") || !strings.Contains(string(agentsRaw), "## Верификация") {
		t.Fatalf("expected Russian AGENTS.md draft, got:\n%s", string(agentsRaw))
	}
}
