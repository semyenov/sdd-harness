package gitsource

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/security"
)

func initDryRunTestRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	runGit("add", ".")
	runGit("commit", "-m", "initial")
	return dir
}

func TestDryRunAllowlistCtxIgnoreSecretsAndPII(t *testing.T) {
	secretVal := "super_secret_bearer_token_9876543210abcdef"
	piiEmail := "ivan.petrov@example.com"
	piiPhone := "+7 (999) 555-44-33"
	repoDir := initDryRunTestRepo(t, map[string]string{
		".ctxignore":               "docs/private/\n",
		"README.md":                "# Service\n\nClean documentation.\n",
		"docs/contacts.md":         "# Contacts\n\nEmail: " + piiEmail + "\nPhone: " + piiPhone + "\n",
		"docs/private/internal.md": "# Internal\n\nShould be ignored by .ctxignore.\n",
		"docs/leaked.md":           "# Leaked\n\nAuthorization: Bearer " + secretVal + "\n",
		"notes/outside.md":         "# Outside\n\nNot in allowlist.\n",
		"src/main.go":              "package main\n",
	})

	sc, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}

	report, err := DryRun(context.Background(), sc, Config{
		RepoName:  "sample-repo",
		LocalPath: repoDir,
		Branch:    "main",
	})
	if err != nil {
		t.Fatalf("DryRun: %v", err)
	}

	if !report.CtxIgnoreActive {
		t.Fatal("expected CtxIgnoreActive=true")
	}
	if report.Summary.TotalMarkdown != 5 {
		t.Fatalf("expected 5 markdown files, got %d", report.Summary.TotalMarkdown)
	}
	if report.Summary.IncludedCount != 2 {
		t.Fatalf("expected 2 included files, got %d: %+v", report.Summary.IncludedCount, report.Included)
	}
	if report.Summary.ExcludedAllowlistCount != 1 || report.ExcludedByAllowlist[0] != "notes/outside.md" {
		t.Fatalf("unexpected ExcludedByAllowlist: %+v", report.ExcludedByAllowlist)
	}
	if report.Summary.ExcludedCtxIgnoreCount != 1 || report.ExcludedByCtxIgnore[0] != "docs/private/internal.md" {
		t.Fatalf("unexpected ExcludedByCtxIgnore: %+v", report.ExcludedByCtxIgnore)
	}
	if report.Summary.BlockedSecretCount != 1 || report.BlockedSecrets[0].Path != "docs/leaked.md" {
		t.Fatalf("unexpected BlockedSecrets: %+v", report.BlockedSecrets)
	}
	if report.Summary.PIIRedactedFilesCount != 1 || report.Summary.PIIRedactionsTotal != 2 {
		t.Fatalf("unexpected PII summary: %+v", report.Summary)
	}

	rawJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	jsonStr := string(rawJSON)
	for _, forbidden := range []string{secretVal, piiEmail, piiPhone} {
		if strings.Contains(jsonStr, forbidden) {
			t.Fatalf("sensitive value %q leaked into DryRunReport JSON", forbidden)
		}
	}
}

func TestDryRunFailClosedWithoutScanner(t *testing.T) {
	repoDir := initDryRunTestRepo(t, map[string]string{
		"README.md": "# Hello\n",
	})
	report, err := DryRun(context.Background(), nil, Config{
		LocalPath: repoDir,
	})
	if err == nil {
		t.Fatal("expected error when scanner is nil")
	}
	if !strings.Contains(err.Error(), "secret scanner unavailable") {
		t.Fatalf("unexpected error: %v", err)
	}
	if report != nil {
		t.Fatalf("expected nil report on fail-closed error, got %+v", report)
	}
}
