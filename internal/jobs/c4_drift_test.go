package jobs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func runGitForDriftTest(t *testing.T, dir string, args ...string) {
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

func TestRunSourceSyncDetectsContractDriftAndDeduplicatesEvents(t *testing.T) {
	ctx := context.Background()
	repoDir := t.TempDir()
	runGitForDriftTest(t, repoDir, "init")
	runGitForDriftTest(t, repoDir, "checkout", "-b", "main")

	specPath := filepath.Join(repoDir, "openspec", "specs", "payments-api", "spec.md")
	if err := os.MkdirAll(filepath.Dir(specPath), 0o755); err != nil {
		t.Fatalf("mkdir spec dir: %v", err)
	}
	v1Body := "# Capability: payments-api\n\n## Requirements\nInitial v1 contract.\n"
	if err := os.WriteFile(specPath, []byte(v1Body), 0o644); err != nil {
		t.Fatalf("write v1 spec: %v", err)
	}
	runGitForDriftTest(t, repoDir, "add", ".")
	runGitForDriftTest(t, repoDir, "commit", "-m", "initial contract v1")

	st := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}

	if _, err := st.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "acme/payments-core",
		DisplayName:   "Payments Core",
		DefaultBranch: "main",
		Kind:          "service",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository provider: %v", err)
	}
	if _, err := st.UpsertRepository(ctx, store.RepositoryRecord{
		RepoID:        "acme/checkout-web",
		DisplayName:   "Checkout Web",
		DefaultBranch: "main",
		Kind:          "web",
		Stack:         "go",
	}); err != nil {
		t.Fatalf("UpsertRepository consumer: %v", err)
	}

	v1SHA := store.HashBytes([]byte(v1Body))
	if err := st.ReplaceRepoDependencies(ctx, "acme/checkout-web", []store.RepoDependency{
		{
			ConsumerRepoID: "acme/checkout-web",
			ProviderRepoID: "acme/payments-core",
			ContractSlug:   "payments-api",
			PinnedSHA256:   v1SHA,
			Drifted:        false,
		},
	}); err != nil {
		t.Fatalf("ReplaceRepoDependencies: %v", err)
	}

	if err := st.UpsertSource(ctx, store.Source{
		ID:      "src-payments-core",
		Kind:    "git",
		Name:    "acme/payments-core",
		Enabled: true,
		Config: map[string]any{
			"repo_name":  "acme/payments-core",
			"local_path": repoDir,
			"branch":     "main",
		},
	}); err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}

	// 1. First sync matches pinned SHA -> no drift, no drift events.
	if err := RunSourceSyncByName(ctx, st, nil, scanner, "acme/payments-core"); err != nil {
		t.Fatalf("first RunSourceSyncByName: %v", err)
	}
	deps, err := st.ListRepoDependencies(ctx, "acme/checkout-web")
	if err != nil || len(deps) != 1 {
		t.Fatalf("ListRepoDependencies after first sync: deps=%v err=%v", deps, err)
	}
	if deps[0].Drifted {
		t.Fatalf("expected drifted=false after matching v1 sync")
	}

	// 2. Update contract spec in Git -> second sync detects CONTRACT DRIFT and emits 1 event.
	v2Body := "# Capability: payments-api\n\n## Requirements\nBreaking v2 contract update.\n"
	if err := os.WriteFile(specPath, []byte(v2Body), 0o644); err != nil {
		t.Fatalf("write v2 spec: %v", err)
	}
	runGitForDriftTest(t, repoDir, "add", ".")
	runGitForDriftTest(t, repoDir, "commit", "-m", "update contract v2")

	if err := RunSourceSyncByName(ctx, st, nil, scanner, "acme/payments-core"); err != nil {
		t.Fatalf("second RunSourceSyncByName: %v", err)
	}
	deps, err = st.ListRepoDependencies(ctx, "acme/checkout-web")
	if err != nil || len(deps) != 1 {
		t.Fatalf("ListRepoDependencies after second sync: deps=%v err=%v", deps, err)
	}
	if !deps[0].Drifted {
		t.Fatalf("expected drifted=true after contract SHA changed")
	}

	events, err := st.ListEventsSince(ctx, 0, 100)
	if err != nil {
		t.Fatalf("ListEventsSince: %v", err)
	}
	driftCount := 0
	for _, ev := range events {
		if ev.Kind == EventContractDriftDetected {
			driftCount++
		}
	}
	if driftCount != 1 {
		t.Fatalf("expected 1 contract_drift_detected event, got %d", driftCount)
	}

	// 3. Third sync with no new changes -> must NOT emit duplicate contract_drift_detected event.
	if err := RunSourceSyncByName(ctx, st, nil, scanner, "acme/payments-core"); err != nil {
		t.Fatalf("third RunSourceSyncByName: %v", err)
	}
	events, err = st.ListEventsSince(ctx, 0, 100)
	if err != nil {
		t.Fatalf("ListEventsSince after third sync: %v", err)
	}
	driftCount = 0
	for _, ev := range events {
		if ev.Kind == EventContractDriftDetected {
			driftCount++
		}
	}
	if driftCount != 1 {
		t.Fatalf("expected deduplicated contract_drift_detected count=1 after repeat sync, got %d", driftCount)
	}
}
