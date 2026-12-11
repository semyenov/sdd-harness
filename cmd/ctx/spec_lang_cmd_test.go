package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpecLangCmd_GetSetAndErrors(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := "schema: spec-driven\ncanonical_capabilities:\n  - openspec-governance\n"
	if err := os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	cli := &CLI{out: &out, errOut: &bytes.Buffer{}}

	// Get when unset -> defaults to en.
	if err := (&SpecLangCmd{Dir: root}).Run(cli); err != nil {
		t.Fatalf("SpecLangCmd get unset: %v", err)
	}
	if !strings.Contains(out.String(), "по умолчанию: en") {
		t.Fatalf("unexpected unset output: %q", out.String())
	}

	// Set to ru.
	out.Reset()
	if err := (&SpecLangCmd{Dir: root, Language: "ru"}).Run(cli); err != nil {
		t.Fatalf("SpecLangCmd set ru: %v", err)
	}
	if !strings.Contains(out.String(), "ru") {
		t.Fatalf("unexpected set output: %q", out.String())
	}

	// Get in JSON mode.
	out.Reset()
	if err := (&SpecLangCmd{Dir: root, JSON: true}).Run(cli); err != nil {
		t.Fatalf("SpecLangCmd get json: %v", err)
	}
	var payload struct {
		Language          string `json:"language"`
		EffectiveLanguage string `json:"effective_language"`
		Updated           bool   `json:"updated"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal json: %v", err)
	}
	if payload.Language != "ru" || payload.EffectiveLanguage != "ru" || payload.Updated {
		t.Fatalf("unexpected json payload: %+v", payload)
	}

	// Switch to en preserves canonical_capabilities.
	out.Reset()
	if err := (&SpecLangCmd{Dir: root, Language: "en", JSON: true}).Run(cli); err != nil {
		t.Fatalf("SpecLangCmd set en: %v", err)
	}
	cfgRaw, err := os.ReadFile(filepath.Join(root, "openspec", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfgRaw), "language: en") || !strings.Contains(string(cfgRaw), "- openspec-governance") {
		t.Fatalf("unexpected config.yaml after switch:\n%s", string(cfgRaw))
	}

	// Invalid value fails.
	if err := (&SpecLangCmd{Dir: root, Language: "fr"}).Run(cli); err == nil {
		t.Fatalf("expected error for unsupported language fr")
	}
}

func TestSpecValidateCmd_EnforcesConfiguredLanguage(t *testing.T) {
	root := t.TempDir()
	specDir := filepath.Join(root, "openspec", "specs", "openspec-governance")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "openspec", "config.yaml"), []byte("schema: spec-driven\nlanguage: ru\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	enSpec := "# Capability: openspec-governance\n\n## Requirements\n\n### Requirement: Validate settings\nThe system SHALL validate configuration files.\n\n#### Scenario: Valid file\n- **GIVEN** a valid file exists\n- **WHEN** validation runs\n- **THEN** validation succeeds\n"
	if err := os.WriteFile(filepath.Join(specDir, "spec.md"), []byte(enSpec), 0o644); err != nil {
		t.Fatal(err)
	}

	cli := &CLI{out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}
	if err := (&SpecValidateCmd{Dir: root}).Run(cli); err == nil {
		t.Fatalf("expected SpecValidateCmd to fail on English spec under language=ru")
	}

	ruSpec := "# Capability: openspec-governance\n\n## Requirements\n\n### Requirement: Валидация конфигурации\nСистема SHALL проверять конфигурационный файл.\n\n#### Scenario: Корректный файл\n- **GIVEN** в репозитории есть корректный файл\n- **WHEN** запускается валидация\n- **THEN** проверка завершается успешно\n"
	if err := os.WriteFile(filepath.Join(specDir, "spec.md"), []byte(ruSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	cli.out = &bytes.Buffer{}
	cli.errOut = &bytes.Buffer{}
	if err := (&SpecValidateCmd{Dir: root}).Run(cli); err != nil {
		t.Fatalf("expected SpecValidateCmd to pass on Russian spec, got: %v", err)
	}
}

func TestInitCmd_LangFlag(t *testing.T) {
	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_SYSTEM=/dev/null",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "init")

	var out bytes.Buffer
	cli := &CLI{out: &out, errOut: &bytes.Buffer{}}
	cmd := &InitCmd{Dir: repo, Lang: "ru", Arch: true, Gitignore: true}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("InitCmd(--lang ru): %v", err)
	}
	if !strings.Contains(out.String(), "language=ru") {
		t.Fatalf("expected language=ru in stdout, got:\n%s", out.String())
	}
	if err := (&InitCmd{Dir: repo, Lang: "de"}).Run(cli); err == nil {
		t.Fatalf("expected InitCmd(--lang de) to fail")
	}
}
