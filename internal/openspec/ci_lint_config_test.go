package openspec_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func TestGolangciLintV2Config(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, ".golangci.yml"))
	if err != nil {
		t.Fatalf("read .golangci.yml: %v", err)
	}

	var cfg struct {
		Version string `yaml:"version"`
		Linters struct {
			Default    string   `yaml:"default"`
			Enable     []string `yaml:"enable"`
			Exclusions struct {
				Generated string   `yaml:"generated"`
				Paths     []string `yaml:"paths"`
			} `yaml:"exclusions"`
		} `yaml:"linters"`
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("unmarshal .golangci.yml: %v", err)
	}

	if cfg.Version != "2" {
		t.Fatalf("expected .golangci.yml version \"2\", got %q", cfg.Version)
	}
	if cfg.Linters.Exclusions.Generated != "strict" {
		t.Fatalf("expected linters.exclusions.generated=strict, got %q", cfg.Linters.Exclusions.Generated)
	}

	for _, linter := range []string{"bodyclose", "errorlint", "gosec", "misspell", "revive", "unconvert"} {
		if !slices.Contains(cfg.Linters.Enable, linter) {
			t.Errorf("expected linter %q to be enabled in .golangci.yml", linter)
		}
	}

	for _, wantPath := range []string{".*_templ\\.go$", "^internal/hubclient/client_gen\\.go$", "^internal/store/sqlc/", "^internal/store/dbgen/"} {
		if !slices.Contains(cfg.Linters.Exclusions.Paths, wantPath) {
			t.Errorf("expected generated path exclusion %q in .golangci.yml, got %v", wantPath, cfg.Linters.Exclusions.Paths)
		}
	}
}

func TestMakefileLintTargetAndMissingToolDiagnostic(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	content := string(raw)

	for _, needle := range []string{"lint:", "$(GOLANGCI_LINT) run ./...", "govulncheck", "$(GO) test -race -tags pagesgen ./scripts"} {
		if !strings.Contains(content, needle) {
			t.Errorf("Makefile missing expected lint snippet %q", needle)
		}
	}

	cmd := exec.Command("make", "lint", "GOLANGCI_LINT=nonexistent-golangci-lint-bin")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected make lint with missing golangci-lint to fail, got exit 0; output:\n%s", string(out))
	}
	if !strings.Contains(string(out), "golangci-lint not found") {
		t.Errorf("expected helpful diagnostic when golangci-lint is missing, got:\n%s", string(out))
	}
}

func TestGitHubActionsCIWorkflow(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("read .github/workflows/ci.yml: %v", err)
	}

	var wf struct {
		Name string `yaml:"name"`
		On   struct {
			Push struct {
				Branches []string `yaml:"branches"`
			} `yaml:"push"`
			PullRequest struct {
				Branches []string `yaml:"branches"`
			} `yaml:"pull_request"`
		} `yaml:"on"`
		Permissions map[string]string `yaml:"permissions"`
		Concurrency struct {
			Group            string `yaml:"group"`
			CancelInProgress bool   `yaml:"cancel-in-progress"`
		} `yaml:"concurrency"`
		Jobs map[string]any `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatalf("unmarshal .github/workflows/ci.yml: %v", err)
	}

	if !slices.Contains(wf.On.Push.Branches, "main") {
		t.Errorf("expected push trigger on main, got %v", wf.On.Push.Branches)
	}
	if !slices.Contains(wf.On.PullRequest.Branches, "main") {
		t.Errorf("expected pull_request trigger on main, got %v", wf.On.PullRequest.Branches)
	}
	if wf.Permissions["contents"] != "read" || len(wf.Permissions) != 1 {
		t.Errorf("expected minimal permissions contents: read, got %v", wf.Permissions)
	}
	if !wf.Concurrency.CancelInProgress || !strings.Contains(wf.Concurrency.Group, "github.ref") {
		t.Errorf("expected concurrency with cancel-in-progress: true and github.ref, got %+v", wf.Concurrency)
	}
	for _, job := range []string{"test-and-spec", "lint", "vulncheck"} {
		if _, ok := wf.Jobs[job]; !ok {
			t.Errorf("expected job %q in .github/workflows/ci.yml", job)
		}
	}

	text := string(raw)
	for _, needle := range []string{
		"go-version-file: go.mod",
		"go vet ./...",
		"go test -race ./...",
		"go test -race -tags pagesgen ./scripts",
		"go run ./cmd/ctx spec validate --dir .",
		"go run ./cmd/ctx agent arch check --dir .",
		"golangci/golangci-lint-action",
		"govulncheck",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf(".github/workflows/ci.yml missing expected step/setting %q", needle)
		}
	}
}
