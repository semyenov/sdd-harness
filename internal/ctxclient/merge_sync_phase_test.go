package ctxclient_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func TestBuildBriefSurfacesPeerTaskIDAndTouchedFilesAndMergeSyncClearsSnapshot(t *testing.T) {
	repo := initFinishTestRepo(t)
	wt := startFinishFeature(t, repo, "demo")

	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "demo"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	const demoTaskID = "33333333-4444-5555-6666-777777777777"
	sess, err := ctxclient.LoadSessionBinding(wt)
	if err != nil {
		t.Fatalf("LoadSessionBinding: %v", err)
	}
	sess.TaskID = demoTaskID
	if err := ctxclient.SaveSessionBinding(wt, *sess); err != nil {
		t.Fatalf("SaveSessionBinding: %v", err)
	}

	if err := os.WriteFile(filepath.Join(wt, "feature.go"), []byte("package main\n// feat\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, wt, "add", "feature.go", "openspec")
	runFinishGit(t, wt, "commit", "-m", "feat: demo")

	if _, err := ctxclient.RecordReviewSnapshot(context.Background(), wt); err != nil {
		t.Fatalf("RecordReviewSnapshot: %v", err)
	}

	// BuildBrief из другого worktree должен вернуть task_id и touched_files (feature.go) для feat/demo.
	brief, err := ctxclient.BuildBrief(context.Background(), nil, repo)
	if err != nil {
		t.Fatalf("BuildBrief: %v", err)
	}
	var found *ctxclient.BriefWorktreeSummary
	for i := range brief.LinkedWorktrees {
		if brief.LinkedWorktrees[i].Branch == "feat/demo" {
			found = &brief.LinkedWorktrees[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected feat/demo in LinkedWorktrees, got %+v", brief.LinkedWorktrees)
	}
	if found.TaskID != demoTaskID {
		t.Fatalf("expected TaskID=%q, got %q", demoTaskID, found.TaskID)
	}
	hasFeature := false
	for _, f := range found.TouchedFiles {
		if f == "feature.go" {
			hasFeature = true
			break
		}
	}
	if !hasFeature {
		t.Fatalf("expected feature.go in TouchedFiles, got %+v", found.TouchedFiles)
	}

	// Добавляем непересекающийся коммит в main.
	if err := os.WriteFile(filepath.Join(repo, "main_update.go"), []byte("package main\n// from main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "main_update.go")
	runFinishGit(t, repo, "commit", "-m", "feat: advance main")

	mainHeadBefore, err := ctxclient.GitHeadSHA(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}

	res, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: wt,
	})
	if err != nil {
		t.Fatalf("MergeSyncWorktree: %v", err)
	}
	if res.Status != "merged" || len(res.ConflictFiles) != 0 {
		t.Fatalf("expected clean merged status, got %+v", res)
	}
	if _, err := os.Stat(filepath.Join(wt, "main_update.go")); err != nil {
		t.Fatalf("expected main_update.go merged into wt: %v", err)
	}
	if _, err := ctxclient.LoadReviewSnapshot(wt); !os.IsNotExist(err) {
		t.Fatalf("expected stale ReviewSnapshot cleared after merge-sync, got err=%v", err)
	}
	mainHeadAfter, err := ctxclient.GitHeadSHA(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if mainHeadAfter != mainHeadBefore {
		t.Fatalf("main HEAD changed: before=%s after=%s", mainHeadBefore, mainHeadAfter)
	}
}

func TestMergeSyncWorktreeConflictSwitchesReviewToImplementAndClearsSnapshot(t *testing.T) {
	repo := initFinishTestRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "shared.go"), []byte("package main\nconst ver = \"base\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "shared.go")
	runFinishGit(t, repo, "commit", "-m", "chore: add shared.go")

	wt := startFinishFeature(t, repo, "conflict")
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "conflict"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "shared.go"), []byte("package main\nconst ver = \"feature\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, wt, "add", "shared.go", "openspec")
	runFinishGit(t, wt, "commit", "-m", "feat: update shared in branch")

	if _, err := ctxclient.RecordReviewSnapshot(context.Background(), wt); err != nil {
		t.Fatalf("RecordReviewSnapshot: %v", err)
	}
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "conflict"); err != nil {
		t.Fatalf("phase review: %v", err)
	}

	// Конфликтующий коммит на main.
	if err := os.WriteFile(filepath.Join(repo, "shared.go"), []byte("package main\nconst ver = \"main-v2\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "shared.go")
	runFinishGit(t, repo, "commit", "-m", "feat: update shared in main")

	res, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: wt,
	})
	if err != nil {
		t.Fatalf("MergeSyncWorktree conflict: %v", err)
	}
	if res.Status != "conflicts" {
		t.Fatalf("expected status=conflicts, got %+v", res)
	}
	if !reflect.DeepEqual(res.ConflictFiles, []string{"shared.go"}) {
		t.Fatalf("expected ConflictFiles=[shared.go], got %+v", res.ConflictFiles)
	}
	if !res.SwitchedToImplement {
		t.Fatalf("expected SwitchedToImplement=true, got %+v", res)
	}

	rawShared, err := os.ReadFile(filepath.Join(wt, "shared.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawShared), "<<<<<<<") {
		t.Fatalf("expected conflict markers preserved in wt/shared.go, got:\n%s", string(rawShared))
	}
	if _, err := ctxclient.LoadReviewSnapshot(wt); !os.IsNotExist(err) {
		t.Fatalf("expected stale ReviewSnapshot cleared on conflict, got err=%v", err)
	}
	sess, err := ctxclient.LoadSessionBinding(wt)
	if err != nil {
		t.Fatalf("LoadSessionBinding: %v", err)
	}
	if sess.Phase != contracts.PhaseImplement {
		t.Fatalf("expected session phase switched to implement, got %q", sess.Phase)
	}

	// Основной worktree main остался абсолютно чистым.
	mainStatus, err := ctxclient.GitStatus(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range mainStatus {
		if !strings.HasPrefix(st.Path, ".worktrees/") {
			t.Fatalf("expected main completely clean, got unexpected entry %+v", st)
		}
	}

	// Разрешаем конфликт, проверяем --continue (со сбросом любого снимка ревью).
	if err := os.WriteFile(filepath.Join(wt, "shared.go"), []byte("package main\nconst ver = \"resolved\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	contRes, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: wt,
		Continue:    true,
	})
	if err != nil {
		t.Fatalf("MergeSyncWorktree --continue: %v", err)
	}
	if contRes.Status != "merged" {
		t.Fatalf("expected status=merged after --continue, got %+v", contRes)
	}
	if _, err := ctxclient.LoadReviewSnapshot(wt); !os.IsNotExist(err) {
		t.Fatalf("expected no stale ReviewSnapshot after --continue, got err=%v", err)
	}
}
