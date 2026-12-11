package ctxclient_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func initPrecheckTestRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	repo := t.TempDir()
	runFinishGit(t, repo, "init", "-b", "main")
	runFinishGit(t, repo, "config", "user.name", "Test User")
	runFinishGit(t, repo, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "README.md")
	runFinishGit(t, repo, "commit", "-m", "chore: init")
	return repo
}

func assertMainWorktreeCleanAtHead(t *testing.T, repo, wantHead string) {
	t.Helper()
	headNow, err := ctxclient.GitHeadSHA(context.Background(), repo)
	if err != nil || headNow != wantHead {
		t.Fatalf("expected main HEAD unchanged (%s), got %s (err=%v)", wantHead, headNow, err)
	}
	dirtyMain, err := ctxclient.GitStatus(context.Background(), repo)
	if err != nil {
		t.Fatalf("GitStatus(main): %v", err)
	}
	for _, entry := range dirtyMain {
		if entry.Untracked && strings.HasPrefix(entry.Path, ".worktrees/") {
			continue
		}
		t.Fatalf("expected main worktree clean, found unexpected entry: %+v", entry)
	}
	if _, statErr := os.Stat(filepath.Join(repo, ".git", "MERGE_HEAD")); !os.IsNotExist(statErr) {
		t.Fatalf("expected no MERGE_HEAD in main worktree")
	}
}

func TestFinishChangeMergeTreePrecheckAbortsBeforeArchiveOnConflict(t *testing.T) {
	repo := initPrecheckTestRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\n\nconst Version = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/app.go")
	runFinishGit(t, repo, "commit", "-m", "chore: add internal/app.go")

	wt := startFinishFeature(t, repo, "precheck-conflict")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "precheck-conflict"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "internal", "app.go"), []byte("package internal\n\nconst Version = 2 // feat\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, wt, "add", "internal/app.go")
	runFinishGit(t, wt, "commit", "-m", "feat: update app.go")

	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "precheck-conflict"); err != nil {
		t.Fatalf("phase review: %v", err)
	}
	sessBefore, err := ctxclient.LoadSessionBinding(wt)
	if err != nil || sessBefore == nil {
		t.Fatalf("LoadSessionBinding before: %v", err)
	}
	wtHeadBefore, err := ctxclient.GitHeadSHA(context.Background(), wt)
	if err != nil {
		t.Fatalf("GitHeadSHA(wt): %v", err)
	}

	// Advance main with a conflicting edit to internal/app.go.
	if err := os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\n\nconst Version = 3 // main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/app.go")
	runFinishGit(t, repo, "commit", "-m", "chore: conflicting main edit")
	mainHeadBefore, err := ctxclient.GitHeadSHA(context.Background(), repo)
	if err != nil {
		t.Fatalf("GitHeadSHA(main): %v", err)
	}

	res, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "precheck-conflict",
		CommitMessage: "feat(precheck-conflict): archive and merge",
		Merge:         true,
		NoSync:        true,
	})
	if err == nil {
		t.Fatalf("expected merge-tree precheck conflict error, got res=%+v", res)
	}
	if res != nil {
		t.Fatalf("expected nil FinishChangeResult on precheck rejection, got %+v", res)
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, "internal/app.go") {
		t.Fatalf("expected error to list conflicting file internal/app.go, got: %s", errMsg)
	}
	if !strings.Contains(errMsg, "ctx agent merge-sync --dir ") {
		t.Fatalf("expected error to instruct ctx agent merge-sync --dir <wt>, got: %s", errMsg)
	}

	// Active OpenSpec change must remain unarchived.
	if _, statErr := os.Stat(filepath.Join(wt, "openspec", "changes", "precheck-conflict", "proposal.md")); statErr != nil {
		t.Fatalf("expected openspec/changes/precheck-conflict untouched: %v", statErr)
	}
	if matches, _ := filepath.Glob(filepath.Join(wt, "openspec", "changes", "archive", "*-precheck-conflict")); len(matches) > 0 {
		t.Fatalf("expected no archive directory created, found %v", matches)
	}

	// .ctx/session.json must retain original phase and pinned spec.
	sessAfter, err := ctxclient.LoadSessionBinding(wt)
	if err != nil || sessAfter == nil {
		t.Fatalf("LoadSessionBinding after: %v", err)
	}
	if sessAfter.Phase != sessBefore.Phase || sessAfter.SpecSlug != sessBefore.SpecSlug || sessAfter.SpecSHA256 != sessBefore.SpecSHA256 {
		t.Fatalf("expected session untouched (%+v), got %+v", sessBefore, sessAfter)
	}

	// Feature HEAD and main must remain untouched.
	wtHeadAfter, err := ctxclient.GitHeadSHA(context.Background(), wt)
	if err != nil || wtHeadAfter != wtHeadBefore {
		t.Fatalf("expected feature HEAD unchanged (%s), got %s (err=%v)", wtHeadBefore, wtHeadAfter, err)
	}
	assertMainWorktreeCleanAtHead(t, repo, mainHeadBefore)
}

func TestFinishChangeMergeTreePrecheckAllowsCleanMerge(t *testing.T) {
	repo := initPrecheckTestRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "a.go"), []byte("package internal\nconst A = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "b.go"), []byte("package internal\nconst B = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/a.go", "internal/b.go")
	runFinishGit(t, repo, "commit", "-m", "chore: seed a and b")

	wt := startFinishFeature(t, repo, "precheck-clean")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "precheck-clean"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "internal", "a.go"), []byte("package internal\nconst A = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, wt, "add", "internal/a.go")
	runFinishGit(t, wt, "commit", "-m", "feat: update a.go")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "precheck-clean"); err != nil {
		t.Fatalf("phase review: %v", err)
	}

	// Advance main on a disjoint file internal/b.go.
	if err := os.WriteFile(filepath.Join(repo, "internal", "b.go"), []byte("package internal\nconst B = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/b.go")
	runFinishGit(t, repo, "commit", "-m", "chore: update b.go on main")

	res, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "precheck-clean",
		CommitMessage: "feat(precheck-clean): finish",
		Merge:         true,
		NoSync:        true,
	})
	if err != nil {
		t.Fatalf("expected clean FinishChange --merge, got err=%v", err)
	}
	if !res.Committed || !res.Merged || res.AlreadyMerged || res.ArchiveDir == "" {
		t.Fatalf("unexpected FinishChange result: %+v", res)
	}
	rawA, err := os.ReadFile(filepath.Join(repo, "internal", "a.go"))
	if err != nil || !strings.Contains(string(rawA), "const A = 2") {
		t.Fatalf("expected main internal/a.go updated, got %q err=%v", string(rawA), err)
	}
	rawB, err := os.ReadFile(filepath.Join(repo, "internal", "b.go"))
	if err != nil || !strings.Contains(string(rawB), "const B = 2") {
		t.Fatalf("expected main internal/b.go preserved, got %q err=%v", string(rawB), err)
	}
}

func TestFinishChangeMergeTreePrecheckSkipsAlreadyMergedAncestor(t *testing.T) {
	repo := initPrecheckTestRepo(t)
	wt := startFinishFeature(t, repo, "precheck-merged")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "precheck-merged"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "ok.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "precheck-merged"); err != nil {
		t.Fatalf("phase review: %v", err)
	}

	firstRes, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "precheck-merged",
		CommitMessage: "feat(precheck-merged): finish",
		Merge:         true,
		Cleanup:       false,
		NoSync:        true,
	})
	if err != nil || !firstRes.Merged {
		t.Fatalf("first FinishChange failed: res=%+v err=%v", firstRes, err)
	}

	// Second call when branch HEAD is already an ancestor of main must succeed idempotently.
	secondRes, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir: wt,
		ChangeName:  "precheck-merged",
		Merge:       true,
		Cleanup:     false,
		NoSync:      true,
	})
	if err != nil {
		t.Fatalf("idempotent FinishChange failed: %v", err)
	}
	if !secondRes.Merged || !secondRes.AlreadyMerged {
		t.Fatalf("expected Merged=true and AlreadyMerged=true, got %+v", secondRes)
	}
}

func TestFinishChangeMergeTreePrecheckSemanticSpecHandling(t *testing.T) {
	repo := initPrecheckTestRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "openspec", "specs", "ctx-cli-and-home"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	baseSpec := `# Capability: ctx-cli-and-home

## Requirements

### Requirement: Shared Req
The system SHALL return v1.

#### Scenario: Shared v1
- **GIVEN** base setup
- **WHEN** invoked
- **THEN** returns v1
`
	baseSpecRel := filepath.Join("openspec", "specs", "ctx-cli-and-home", "spec.md")
	if err := os.WriteFile(filepath.Join(repo, baseSpecRel), []byte(baseSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "openspec/config.yaml", "openspec/specs/ctx-cli-and-home/spec.md")
	runFinishGit(t, repo, "commit", "-m", "chore: seed baseline spec")

	wtClean := startFinishFeature(t, repo, "sem-clean")
	wtConflict := startFinishFeature(t, repo, "sem-conflict")

	// Advance main by adding Feature A to baseline spec.
	mainSpecA := baseSpec + `
### Requirement: Feature A
The system SHALL support Feature A.

#### Scenario: Feature A works
- **GIVEN** setup A
- **WHEN** A runs
- **THEN** A succeeds
`
	if err := os.WriteFile(filepath.Join(repo, baseSpecRel), []byte(mainSpecA), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "openspec/specs/ctx-cli-and-home/spec.md")
	runFinishGit(t, repo, "commit", "-m", "feat: add Feature A on main")

	// Case (a): wtClean commits a non-overlapping Feature B in baseline spec (textual conflict at EOF, clean semantic merge).
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wtClean, contracts.PhaseImplement, "sem-clean"); err != nil {
		t.Fatalf("wtClean implement: %v", err)
	}
	branchSpecB := baseSpec + `
### Requirement: Feature B
The system SHALL support Feature B.

#### Scenario: Feature B works
- **GIVEN** setup B
- **WHEN** B runs
- **THEN** B succeeds
`
	if err := os.WriteFile(filepath.Join(wtClean, baseSpecRel), []byte(branchSpecB), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, wtClean, "add", "openspec/specs/ctx-cli-and-home/spec.md")
	runFinishGit(t, wtClean, "commit", "-m", "feat: add Feature B in branch")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wtClean, contracts.PhaseReview, "sem-clean"); err != nil {
		t.Fatalf("wtClean review: %v", err)
	}

	resClean, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wtClean,
		ChangeName:    "sem-clean",
		CommitMessage: "feat(sem-clean): finish",
		Merge:         true,
		NoSync:        true,
	})
	if err != nil || !resClean.Merged {
		t.Fatalf("expected clean semantic spec merge to pass precheck, got res=%+v err=%v", resClean, err)
	}
	mergedRaw, err := os.ReadFile(filepath.Join(repo, baseSpecRel))
	if err != nil {
		t.Fatal(err)
	}
	mergedText := string(mergedRaw)
	for _, want := range []string{"### Requirement: Shared Req", "### Requirement: Feature A", "### Requirement: Feature B"} {
		if !strings.Contains(mergedText, want) {
			t.Fatalf("expected %q in merged main spec:\n%s", want, mergedText)
		}
	}
	if issues := openspec.ValidateSpecMarkdown("openspec/specs/ctx-cli-and-home/spec.md", mergedText, false); len(issues) != 0 {
		t.Fatalf("merged spec failed validation: %+v", issues)
	}

	// Case (b): main edits Shared Req to v2; wtConflict commits conflicting Shared Req v3.
	mainSpecV2 := strings.ReplaceAll(mergedText, "The system SHALL return v1.", "The system SHALL return v2.")
	if err := os.WriteFile(filepath.Join(repo, baseSpecRel), []byte(mainSpecV2), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "openspec/specs/ctx-cli-and-home/spec.md")
	runFinishGit(t, repo, "commit", "-m", "chore: main updates Shared Req to v2")
	mainHeadBefore, err := ctxclient.GitHeadSHA(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wtConflict, contracts.PhaseImplement, "sem-conflict"); err != nil {
		t.Fatalf("wtConflict implement: %v", err)
	}
	branchSpecV3 := strings.ReplaceAll(baseSpec, "The system SHALL return v1.", "The system SHALL return v3.")
	if err := os.WriteFile(filepath.Join(wtConflict, baseSpecRel), []byte(branchSpecV3), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, wtConflict, "add", "openspec/specs/ctx-cli-and-home/spec.md")
	runFinishGit(t, wtConflict, "commit", "-m", "feat: branch updates Shared Req to v3")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wtConflict, contracts.PhaseReview, "sem-conflict"); err != nil {
		t.Fatalf("wtConflict review: %v", err)
	}
	sessBefore, err := ctxclient.LoadSessionBinding(wtConflict)
	if err != nil || sessBefore == nil {
		t.Fatalf("LoadSessionBinding(wtConflict): %v", err)
	}

	resConflict, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wtConflict,
		ChangeName:    "sem-conflict",
		CommitMessage: "feat(sem-conflict): finish",
		Merge:         true,
		NoSync:        true,
	})
	if err == nil {
		t.Fatalf("expected fail-fast semantic spec conflict error before archive, got res=%+v", resConflict)
	}
	if resConflict != nil {
		t.Fatalf("expected nil result on precheck rejection, got %+v", resConflict)
	}
	if !strings.Contains(err.Error(), "Shared Req") || !strings.Contains(err.Error(), "ctx agent merge-sync --dir ") {
		t.Fatalf("expected error mentioning Shared Req and merge-sync hint, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(wtConflict, "openspec", "changes", "sem-conflict", "proposal.md")); statErr != nil {
		t.Fatalf("expected openspec/changes/sem-conflict untouched: %v", statErr)
	}
	sessAfter, err := ctxclient.LoadSessionBinding(wtConflict)
	if err != nil || sessAfter == nil || sessAfter.Phase != sessBefore.Phase || sessAfter.SpecSlug != sessBefore.SpecSlug {
		t.Fatalf("expected wtConflict session untouched (%+v), got %+v (err=%v)", sessBefore, sessAfter, err)
	}
	assertMainWorktreeCleanAtHead(t, repo, mainHeadBefore)
}

func TestFinishChangeWithoutMergeSkipsMergeTreePrecheck(t *testing.T) {
	repo := initPrecheckTestRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\nconst Version = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/app.go")
	runFinishGit(t, repo, "commit", "-m", "chore: seed app.go")

	wt := startFinishFeature(t, repo, "no-merge")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "no-merge"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "internal", "app.go"), []byte("package internal\nconst Version = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, wt, "add", "internal/app.go")
	runFinishGit(t, wt, "commit", "-m", "feat: update app.go")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "no-merge"); err != nil {
		t.Fatalf("phase review: %v", err)
	}

	// Advance main with a conflicting edit.
	if err := os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\nconst Version = 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/app.go")
	runFinishGit(t, repo, "commit", "-m", "chore: conflicting main edit")

	res, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "no-merge",
		CommitMessage: "feat(no-merge): archive without merge",
		Merge:         false,
		NoSync:        true,
	})
	if err != nil {
		t.Fatalf("expected FinishChange with Merge=false to skip merge-tree precheck, got err=%v", err)
	}
	if res == nil || res.ArchiveDir == "" || !res.Committed || res.Merged {
		t.Fatalf("unexpected FinishChange result for Merge=false: %+v", res)
	}
}

func TestFinishChangePostCommitMergeTreeDefenseInDepth(t *testing.T) {
	repo := initPrecheckTestRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\nconst Version = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/app.go")
	runFinishGit(t, repo, "commit", "-m", "chore: seed app.go")

	wt := startFinishFeature(t, repo, "post-defense")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "post-defense"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	// Leave conflicting edit uncommitted so HEAD is still an ancestor of main at precheck time.
	if err := os.WriteFile(filepath.Join(wt, "internal", "app.go"), []byte("package internal\nconst Version = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "post-defense"); err != nil {
		t.Fatalf("phase review: %v", err)
	}
	if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
		t.Fatalf("CleanReviewDiff: %v", err)
	}

	// Advance main with a conflicting edit.
	if err := os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\nconst Version = 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/app.go")
	runFinishGit(t, repo, "commit", "-m", "chore: main conflicting edit")
	mainHeadBefore, err := ctxclient.GitHeadSHA(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}

	res, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "post-defense",
		CommitMessage: "feat(post-defense): commit conflicting edit",
		Merge:         true,
		NoSync:        true,
	})
	if err == nil {
		t.Fatalf("expected post-commit merge-tree defense-in-depth conflict error, got res=%+v", res)
	}
	if !strings.Contains(err.Error(), "ctx agent merge-sync --dir ") {
		t.Fatalf("expected merge-sync hint in post-commit conflict error, got: %v", err)
	}
	if res == nil || !res.Committed || res.Merged {
		t.Fatalf("expected commit created and merge=false when conflict introduced by finish commit, got %+v", res)
	}
	assertMainWorktreeCleanAtHead(t, repo, mainHeadBefore)
}

func TestFinishChangeMergeTreePrecheckArchivedChangeWording(t *testing.T) {
	repo := initPrecheckTestRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\nconst Version = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/app.go")
	runFinishGit(t, repo, "commit", "-m", "chore: seed app.go")

	wt := startFinishFeature(t, repo, "archived-retry")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "archived-retry"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "internal", "app.go"), []byte("package internal\nconst Version = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "archived-retry"); err != nil {
		t.Fatalf("phase review: %v", err)
	}
	// Archive and commit first without --merge (so isActive becomes false).
	if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "archived-retry",
		CommitMessage: "feat(archived-retry): archive without merge",
		Merge:         false,
		NoSync:        true,
	}); err != nil {
		t.Fatalf("initial FinishChange without merge failed: %v", err)
	}

	// Advance main with a conflicting edit to internal/app.go.
	if err := os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\nconst Version = 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/app.go")
	runFinishGit(t, repo, "commit", "-m", "chore: conflicting main edit")
	mainHeadBefore, err := ctxclient.GitHeadSHA(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}

	// Retrying with --merge on already-archived change must report pre-merge conflict wording accurately.
	res, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir: wt,
		ChangeName:  "archived-retry",
		Merge:       true,
		NoSync:      true,
	})
	if err == nil {
		t.Fatalf("expected conflict error when retrying --merge on archived change, got res=%+v", res)
	}
	if res != nil {
		t.Fatalf("expected nil result on precheck rejection, got %+v", res)
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, "перед слиянием в main") || !strings.Contains(errMsg, "internal/app.go") || !strings.Contains(errMsg, "ctx agent merge-sync --dir ") {
		t.Fatalf("expected accurate pre-merge wording, file list, and merge-sync hint, got: %s", errMsg)
	}
	if strings.Contains(errMsg, "до архивации") || strings.Contains(errMsg, "архивация не выполнена") {
		t.Fatalf("unexpected pre-archive wording for already-archived change: %s", errMsg)
	}
	assertMainWorktreeCleanAtHead(t, repo, mainHeadBefore)
}
