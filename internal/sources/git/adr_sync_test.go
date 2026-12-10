package gitsource_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/security"
	gitsource "github.com/sdd-harness/sdd-harness/internal/sources/git"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestSyncParsesAndUpsertsADRs(t *testing.T) {
	ctx := context.Background()
	repoDir := t.TempDir()

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init", "-b", "main")
	if err := os.MkdirAll(filepath.Join(repoDir, "docs", "adr"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	adrContent := "---\nstatus: accepted\nscope: platform\nticket_key: CORE-42\n---\n# ADR-0001 Use PostgreSQL 17\n\nWe use PostgreSQL 17 as primary database.\n"
	if err := os.WriteFile(filepath.Join(repoDir, "docs", "adr", "0001-use-postgres.md"), []byte(adrContent), 0o644); err != nil {
		t.Fatalf("write adr: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "docs", "guide.md"), []byte("# Guide\nRegular doc.\n"), 0o644); err != nil {
		t.Fatalf("write guide: %v", err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "add adr and guide")

	mem := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}

	summary, err := gitsource.Sync(ctx, mem, nil, scanner, "src-adr", gitsource.Config{
		ProjectID: "proj-core",
		RepoName:  "org/core",
		LocalPath: repoDir,
		Branch:    "main",
	})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if summary.SyncedFiles != 2 {
		t.Fatalf("SyncedFiles = %d, want 2", summary.SyncedFiles)
	}
	if summary.SyncedADRs != 1 {
		t.Fatalf("SyncedADRs = %d, want 1", summary.SyncedADRs)
	}

	adrs, err := mem.ListADRs(ctx, contracts.ADRFilter{ProjectID: "proj-core"})
	if err != nil {
		t.Fatalf("ListADRs: %v", err)
	}
	if len(adrs) != 1 {
		t.Fatalf("expected 1 upserted ADR, got %d", len(adrs))
	}
	if adrs[0].Title != "ADR-0001 Use PostgreSQL 17" || adrs[0].Status != contracts.ADRStatusAccepted || adrs[0].TicketKey != "CORE-42" {
		t.Fatalf("unexpected ADR record: %+v", adrs[0])
	}
}
