package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	gitsource "github.com/sdd-harness/sdd-harness/internal/sources/git"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func initRepoSourceTestGitRepo(t *testing.T, files map[string]string) string {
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

func TestRepoAddListSyncCLI(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())

	repoDir := initRepoSourceTestGitRepo(t, map[string]string{
		"README.md": "# Demo\n",
	})

	var gotUpsert ctxclient.UpsertSourceRequest
	var gotSync ctxclient.SyncSourcesRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sources":
			if r.Header.Get("Authorization") == "Bearer user-token" {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"detail": "admin role required"})
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&gotUpsert)
			_ = json.NewEncoder(w).Encode(store.Source{
				ID: "src-1", Name: gotUpsert.Name, Kind: gotUpsert.Kind, Config: gotUpsert.Config, Enabled: true,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/sources":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sources": []store.Source{
					{ID: "src-1", Name: "my-repo", Kind: "git", Enabled: true, Config: map[string]any{"local_path": repoDir, "branch": "main"}},
					{ID: "src-2", Name: "wiki", Kind: "confluence_dc", Enabled: true, Config: map[string]any{}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sources/sync":
			gotSync = ctxclient.SyncSourcesRequest{}
			_ = json.NewDecoder(r.Body).Decode(&gotSync)
			_ = json.NewEncoder(w).Encode(ctxclient.SyncSourcesResult{Queued: true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. ctx repo add с параметрами по умолчанию
	var out bytes.Buffer
	cli := &CLI{URL: srv.URL, Token: "admin-token", out: &out, errOut: &bytes.Buffer{}}
	addCmd := &RepoAddCmd{Path: repoDir, Branch: "HEAD"}
	if err := addCmd.Run(cli); err != nil {
		t.Fatalf("RepoAddCmd default: %v", err)
	}
	if gotUpsert.Kind != "git" || gotUpsert.Name != filepath.Base(repoDir) {
		t.Fatalf("unexpected upsert payload: %+v", gotUpsert)
	}

	// 2. ctx repo add с кастомным allowlist и --sync-now
	out.Reset()
	addCustom := &RepoAddCmd{
		Path:      repoDir,
		Name:      "custom-src",
		Branch:    "main",
		Allowlist: []string{"docs/", "README.md"},
		SyncNow:   true,
	}
	if err := addCustom.Run(cli); err != nil {
		t.Fatalf("RepoAddCmd custom: %v", err)
	}
	if gotUpsert.Name != "custom-src" || !gotUpsert.SyncNow {
		t.Fatalf("unexpected custom upsert: %+v", gotUpsert)
	}

	// 3. Отказ 403 при отсутствии прав администратора
	nonAdminCLI := &CLI{URL: srv.URL, Token: "user-token", out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}
	if err := addCmd.Run(nonAdminCLI); err == nil || !strings.Contains(err.Error(), "администратора") {
		t.Fatalf("expected admin permission error, got %v", err)
	}

	// 4. ctx repo list (фильтр git по умолчанию и --json)
	out.Reset()
	listCmd := &RepoListCmd{Kind: "git", JSON: true}
	if err := listCmd.Run(cli); err != nil {
		t.Fatalf("RepoListCmd: %v", err)
	}
	var listResp struct {
		Sources []store.Source `json:"sources"`
	}
	if err := json.Unmarshal(out.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list json: %v", err)
	}
	if len(listResp.Sources) != 1 || listResp.Sources[0].Name != "my-repo" {
		t.Fatalf("expected only git source, got %+v", listResp.Sources)
	}

	// 5. ctx repo sync <name> и ctx repo sync (все)
	out.Reset()
	if err := (&RepoSyncCmd{Name: "my-repo"}).Run(cli); err != nil {
		t.Fatalf("RepoSyncCmd named: %v", err)
	}
	if gotSync.SourceName != "my-repo" {
		t.Fatalf("expected source_name=my-repo, got %+v", gotSync)
	}
	out.Reset()
	if err := (&RepoSyncCmd{}).Run(cli); err != nil {
		t.Fatalf("RepoSyncCmd all: %v", err)
	}
	if gotSync.SourceName != "" {
		t.Fatalf("expected empty source_name for sync all, got %+v", gotSync)
	}
}

func TestRepoDryRunCLINoNetworkAndNoLeaks(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())

	secretVal := "super_secret_token_cli_dry_run_1234567890"
	piiEmail := "alice.smith@example.com"
	repoDir := initRepoSourceTestGitRepo(t, map[string]string{
		".ctxignore":            "docs/ignore_me.md\n",
		"README.md":             "# Clean\n",
		"docs/pii.md":           "# PII\n\nContact: " + piiEmail + "\n",
		"docs/ignore_me.md":     "# Ignored\n",
		"docs/secret.md":        "# Secret\n\nAuthorization: Bearer " + secretVal + "\n",
		"extra/not_allowed.md":  "# Outside\n",
	})

	// URL указывает на заведомо недоступный адрес -- --dry-run не должен делать HTTP-запросы.
	var out bytes.Buffer
	var errOut bytes.Buffer
	cli := &CLI{URL: "http://127.0.0.1:1", Token: "unused", out: &out, errOut: &errOut}

	cmd := &RepoSyncCmd{Path: repoDir, DryRun: true, JSON: true}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("RepoSyncCmd --dry-run --json: %v", err)
	}
	var report gitsource.DryRunReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal dry-run json: %v", err)
	}
	if report.Summary.IncludedCount != 2 || report.Summary.BlockedSecretCount != 1 || report.Summary.ExcludedCtxIgnoreCount != 1 || report.Summary.ExcludedAllowlistCount != 1 {
		t.Fatalf("unexpected dry-run summary: %+v", report.Summary)
	}
	for _, leak := range []string{secretVal, piiEmail} {
		if strings.Contains(out.String(), leak) || strings.Contains(errOut.String(), leak) {
			t.Fatalf("sensitive value %q leaked in CLI output", leak)
		}
	}
}
