package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestSDD101Wave3_CLICanonicalURLsMatchWebUI(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))

	ctx := context.Background()
	mem := store.NewMemoryStore()
	tok := "tok-cli-wave3"
	if err := mem.UpsertActor(ctx, store.Actor{
		ID:        "dev-1",
		Name:      "Dev One",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken(tok),
		Active:    true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "payments/ledger",
		ProjectID:     "payments",
		RepoSlug:      "ledger",
		DisplayName:   "Ledger",
		DefaultBranch: "main",
	}); err != nil {
		t.Fatal(err)
	}
	specRec, _, err := mem.UpsertSpecForRepo(ctx, "payments/ledger", "checkout-api", "Checkout API", "", store.HashBytes([]byte("spec v1")), "contract")
	if err != nil {
		t.Fatal(err)
	}
	taskRec, err := mem.CreateTask(ctx, store.CreateTaskInput{
		ProjectKey: "payments",
		TicketKey:  "SDD-25",
		Title:      "CLI Canonical URL Task",
		SpecID:     specRec.ID,
		CreatedBy:  "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	router, _ := api.NewRouter(api.Dependencies{Repo: mem, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	workDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workDir, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "openspec", "architecture.yaml"), []byte("repo_id: payments/ledger\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fetchCopyURL := func(webPath string) string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, ts.URL+webPath, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", webPath, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", webPath, resp.StatusCode)
		}
		needle := `data-copy-url="`
		idx := strings.Index(string(raw), needle)
		if idx < 0 {
			t.Fatalf("GET %s missing data-copy-url", webPath)
		}
		rest := string(raw)[idx+len(needle):]
		end := strings.IndexByte(rest, '"')
		if end < 0 {
			t.Fatalf("GET %s malformed data-copy-url", webPath)
		}
		return rest[:end]
	}

	// 1. ctx agent page create -> matches Web UI data-copy-url.
	var stdout, stderr bytes.Buffer
	if err := runCLI([]string{
		"--url", ts.URL, "--token", tok,
		"agent", "page", "create",
		"--dir", workDir,
		"--task-id", taskRec.ID,
		"--title", "CLI Page",
		"--body", "Approve?",
		"--mode", "confirm",
		"--option", "ok:Approve",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("agent page create: %v\nstderr=%s", err, stderr.String())
	}
	var pageOut struct {
		ID       string `json:"id"`
		PagePath string `json:"page_path"`
		PageURL  string `json:"page_url"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &pageOut); err != nil {
		t.Fatalf("decode page create: %v (%s)", err, stdout.String())
	}
	wantPagePath := "/payments/pages/" + pageOut.ID
	if pageOut.PagePath != wantPagePath || pageOut.PageURL != ts.URL+wantPagePath {
		t.Fatalf("page create path=%q url=%q, want %q", pageOut.PagePath, pageOut.PageURL, ts.URL+wantPagePath)
	}
	if uiCopy := fetchCopyURL(wantPagePath); uiCopy != pageOut.PagePath {
		t.Fatalf("Web UI data-copy-url=%q != CLI page_path=%q", uiCopy, pageOut.PagePath)
	}

	// 2. ctx agent mail send -> matches Web UI task data-copy-url.
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", ts.URL, "--token", tok,
		"agent", "mail", "send",
		"--dir", workDir,
		"--task-id", taskRec.ID,
		"--kind", "question",
		"--body", "Need decision on schema.",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("agent mail send: %v\nstderr=%s", err, stderr.String())
	}
	var mailOut struct {
		ThreadPath  string `json:"thread_path"`
		ThreadURL   string `json:"thread_url"`
		MessagePath string `json:"message_path"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &mailOut); err != nil {
		t.Fatalf("decode mail send: %v (%s)", err, stdout.String())
	}
	if mailOut.ThreadPath != "/payments/tasks/SDD-25" || mailOut.ThreadURL != ts.URL+"/payments/tasks/SDD-25" {
		t.Fatalf("mail send thread_path=%q thread_url=%q", mailOut.ThreadPath, mailOut.ThreadURL)
	}
	if uiCopy := fetchCopyURL("/payments/tasks/SDD-25"); uiCopy != mailOut.ThreadPath {
		t.Fatalf("Web UI task data-copy-url=%q != CLI thread_path=%q", uiCopy, mailOut.ThreadPath)
	}

	// 3. ctx agent spec get --json & text -> spec_url matches Web UI spec data-copy-url.
	t.Chdir(workDir)
	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", ts.URL, "--token", tok,
		"agent", "spec", "get", "checkout-api",
		"--json",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("agent spec get --json: %v\nstderr=%s", err, stderr.String())
	}
	var specOut struct {
		SpecURL string `json:"spec_url"`
		Spec    struct {
			WebURL string `json:"web_url"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &specOut); err != nil {
		t.Fatalf("decode spec get: %v (%s)", err, stdout.String())
	}
	wantSpecPath := "/payments/ledger/specs/checkout-api"
	if specOut.SpecURL != ts.URL+wantSpecPath {
		t.Fatalf("spec get spec_url=%q, want %q", specOut.SpecURL, ts.URL+wantSpecPath)
	}
	if uiCopy := fetchCopyURL(wantSpecPath); ts.URL+uiCopy != specOut.SpecURL {
		t.Fatalf("Web UI spec data-copy-url=%q != CLI spec_url=%q", ts.URL+uiCopy, specOut.SpecURL)
	}

	stdout.Reset()
	stderr.Reset()
	if err := runCLI([]string{
		"--url", ts.URL, "--token", tok,
		"agent", "spec", "get", "checkout-api",
	}, nil, &stdout, &stderr); err != nil {
		t.Fatalf("agent spec get text: %v\nstderr=%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Ссылка: "+ts.URL+wantSpecPath) {
		t.Fatalf("spec get text output missing canonical link:\n%s", stdout.String())
	}
}

func TestSDD101Wave3_CtxOpenScopedAndGlobalSections(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("CONTROL_PLANE_URL", "https://ctx.internal")

	repoDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoDir, "openspec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "openspec", "architecture.yaml"), []byte("repo_id: payments/ledger\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"auto repo tasks", []string{"open", "tasks", "--dir", repoDir, "--print-only"}, "https://ctx.internal/payments/ledger/tasks"},
		{"auto repo specs", []string{"open", "specs", "--dir", repoDir, "--print-only"}, "https://ctx.internal/payments/ledger/specs"},
		{"auto repo adrs", []string{"open", "adrs", "--dir", repoDir, "--print-only"}, "https://ctx.internal/payments/ledger/adrs"},
		{"auto project timeline", []string{"open", "timeline", "--dir", repoDir, "--print-only"}, "https://ctx.internal/payments/timeline"},
		{"global inbox ignores repo", []string{"open", "inbox", "--dir", repoDir, "--print-only"}, "https://ctx.internal/inbox"},
		{"global projects ignores repo", []string{"open", "projects", "--dir", repoDir, "--print-only"}, "https://ctx.internal/projects"},
		{"global team ignores repo", []string{"open", "team", "--dir", repoDir, "--print-only"}, "https://ctx.internal/team"},
		{"explicit project scope", []string{"open", "tasks", "--project", "payments", "--print-only"}, "https://ctx.internal/payments/tasks"},
		{"all-repos flat fallback", []string{"open", "tasks", "--dir", repoDir, "--all-repos", "--print-only"}, "https://ctx.internal/tasks"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if err := runCLI(tc.args, nil, &stdout, &stderr); err != nil {
				t.Fatalf("ctx %v failed: %v\nstderr=%s", tc.args, err, stderr.String())
			}
			if got := strings.TrimSpace(stdout.String()); got != tc.want {
				t.Fatalf("ctx %v = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}

func TestSDD101Wave3_CLIMCPFailClosedURLValidation(t *testing.T) {
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("SDD_CREDENTIALS_PATH", filepath.Join(t.TempDir(), "credentials.json"))
	t.Setenv("SDD_CONFIG_PATH", filepath.Join(t.TempDir(), "config.json"))

	badCases := [][]string{
		{"--url", "javascript:alert(1)", "open", "tasks", "--print-only"},
		{"--url", "https://user:pass@ctx.internal", "open", "tasks", "--print-only"},
		{"--url", "https://ctx.internal", "open", "tasks", "--project", "inbox", "--print-only"},
		{"--url", "https://ctx.internal", "open", "tasks", "--repo", "../evil", "--print-only"},
		{"--url", "https://ctx.internal", "open", "nonexistent", "--print-only"},
	}
	for _, args := range badCases {
		var stdout, stderr bytes.Buffer
		if err := runCLI(args, nil, &stdout, &stderr); err == nil {
			t.Fatalf("expected error for ctx %v, got stdout=%q", args, stdout.String())
		}
	}
}
