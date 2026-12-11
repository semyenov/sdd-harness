package ctxclient

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func TestScaffoldOpenSpecChangeWithLang_RUAndEN(t *testing.T) {
	// 1. language: ru in config.yaml -> Russian templates.
	ruRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ruRoot, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "schema: spec-driven\nlanguage: ru\ncanonical_capabilities:\n  - openspec-governance\n"
	if err := os.WriteFile(filepath.Join(ruRoot, "openspec", "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	changeDir, err := ScaffoldOpenSpecChange(ruRoot, "ru-demo", "", "Тестовая фича", "Проверка русского каркаса")
	if err != nil {
		t.Fatalf("ScaffoldOpenSpecChange(ru): %v", err)
	}
	proposalRaw, err := os.ReadFile(filepath.Join(changeDir, "proposal.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(proposalRaw), "# Предложение: Тестовая фича") {
		t.Fatalf("expected Russian proposal header, got:\n%s", string(proposalRaw))
	}
	specRaw, err := os.ReadFile(filepath.Join(changeDir, "specs", "openspec-governance", "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !openspec.IsLocalizedScaffoldSpecPlaceholder(string(specRaw)) {
		t.Fatalf("expected Russian spec placeholder to be detected:\n%s", string(specRaw))
	}
	if !IsScaffoldPlaceholder(&OpenSpecChangeInfo{Name: "ru-demo", Dir: changeDir}) {
		t.Fatalf("expected ctxclient.IsScaffoldPlaceholder to detect Russian scaffold")
	}

	// 2. Omitted language -> English templates by default.
	enRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(enRoot, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(enRoot, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	enDir, err := ScaffoldOpenSpecChange(enRoot, "en-demo", "demo-cap", "Demo Feature", "Check English scaffold")
	if err != nil {
		t.Fatalf("ScaffoldOpenSpecChange(en): %v", err)
	}
	enSpecRaw, err := os.ReadFile(filepath.Join(enDir, "specs", "demo-cap", "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !openspec.IsScaffoldSpecPlaceholder(string(enSpecRaw)) {
		t.Fatalf("expected English spec placeholder to be detected:\n%s", string(enSpecRaw))
	}

	// 3. Explicit langOverride="ru" overrides omitted config language.
	overrideDir, err := ScaffoldOpenSpecChangeWithLang(enRoot, "ru-override", "demo-cap", "Переопределение", "Явный русский", "ru")
	if err != nil {
		t.Fatalf("ScaffoldOpenSpecChangeWithLang(override=ru): %v", err)
	}
	ovSpecRaw, err := os.ReadFile(filepath.Join(overrideDir, "specs", "demo-cap", "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !openspec.IsLocalizedScaffoldSpecPlaceholder(string(ovSpecRaw)) {
		t.Fatalf("expected Russian override placeholder:\n%s", string(ovSpecRaw))
	}

	// 4. Unsupported langOverride fails fast.
	if _, err := ScaffoldOpenSpecChangeWithLang(enRoot, "bad-lang", "demo-cap", "Bad", "Bad", "es"); err == nil {
		t.Fatalf("expected error on unsupported langOverride")
	}
}

func TestInitRepoHooks_LanguageOption(t *testing.T) {
	// 1. Fresh repo with Language="ru".
	repo := initOneCmdTestRepo(t, "main", true)
	res, err := InitRepoHooks(context.Background(), InitRepoOptions{
		RepoDir:  repo,
		Language: "ru",
	})
	if err != nil {
		t.Fatalf("InitRepoHooks(--lang ru): %v", err)
	}
	if res.Language != openspec.LanguageRU {
		t.Fatalf("expected result.Language=ru, got %q", res.Language)
	}
	cfgRaw, err := os.ReadFile(filepath.Join(repo, "openspec", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfgRaw), "language: ru") {
		t.Fatalf("expected language: ru in config.yaml:\n%s", string(cfgRaw))
	}

	// 2. Existing config.yaml with extra sections updated without --force.
	customCfg := "schema: spec-driven\nbase_branch: main\ncanonical_capabilities:\n  - openspec-governance\n"
	if err := os.WriteFile(filepath.Join(repo, "openspec", "config.yaml"), []byte(customCfg), 0o644); err != nil {
		t.Fatal(err)
	}
	resDry, err := InitRepoHooks(context.Background(), InitRepoOptions{
		RepoDir:  repo,
		Language: "ru",
		DryRun:   true,
	})
	if err != nil {
		t.Fatalf("InitRepoHooks(dry-run): %v", err)
	}
	if stepStatus(t, resDry, "openspec_config") != InitStepPlanned {
		t.Fatalf("expected openspec_config planned in dry-run, got %s", stepStatus(t, resDry, "openspec_config"))
	}

	resUpd, err := InitRepoHooks(context.Background(), InitRepoOptions{
		RepoDir:  repo,
		Language: "ru",
	})
	if err != nil {
		t.Fatalf("InitRepoHooks(update lang): %v", err)
	}
	if stepStatus(t, resUpd, "openspec_config") != InitStepUpdated {
		t.Fatalf("expected openspec_config updated, got %s", stepStatus(t, resUpd, "openspec_config"))
	}
	updatedCfg, err := os.ReadFile(filepath.Join(repo, "openspec", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(updatedCfg), "language: ru") || !strings.Contains(string(updatedCfg), "- openspec-governance") {
		t.Fatalf("expected language updated and canonical_capabilities preserved:\n%s", string(updatedCfg))
	}

	// 3. Unsupported language fails before creating openspec/config.yaml.
	badRepo := initOneCmdTestRepo(t, "main", true)
	if _, err := InitRepoHooks(context.Background(), InitRepoOptions{
		RepoDir:  badRepo,
		Language: "fr",
	}); err == nil {
		t.Fatalf("expected error for unsupported language=fr")
	}
	if _, err := os.Stat(filepath.Join(badRepo, "openspec", "config.yaml")); !os.IsNotExist(err) {
		t.Fatalf("expected no config.yaml created when language validation fails")
	}
}

func TestStartFeature_LanguageOverride(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	repo := initOneCmdTestRepo(t, "main", true)
	parentDir := filepath.Join(t.TempDir(), "wt")

	res, err := StartFeature(context.Background(), nil, StartFeatureOptions{
		Repo:      repo,
		Name:      "localized-feature",
		Why:       "Проверка локализации",
		Language:  "ru",
		ParentDir: parentDir,
		Actor:     "dev-test",
	})
	if err != nil {
		t.Fatalf("StartFeature(--lang ru): %v", err)
	}
	proposalRaw, err := os.ReadFile(filepath.Join(res.ChangeDir, "proposal.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(proposalRaw), "# Предложение:") {
		t.Fatalf("expected Russian proposal in worktree, got:\n%s", string(proposalRaw))
	}
}
