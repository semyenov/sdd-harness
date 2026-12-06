package ctxclient_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func initFinishTestRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "tester@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "tester@example.com")

	repo := t.TempDir()
	runFinishGit(t, repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "README.md")
	runFinishGit(t, repo, "commit", "-m", "chore: init")
	return repo
}

func runFinishGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return string(out)
}

func startFinishFeature(t *testing.T, repo, slug string) string {
	t.Helper()
	res, err := ctxclient.StartFeature(context.Background(), nil, ctxclient.StartFeatureOptions{
		Repo: repo,
		Name: slug,
		Why:  "Тест финализации",
	})
	if err != nil {
		t.Fatalf("StartFeature(%s): %v", slug, err)
	}
	return res.WorktreeDir
}

func TestFinishChangeFromReviewArchiveCommitMergeCleanup(t *testing.T) {
	repo := initFinishTestRepo(t)
	wt := startFinishFeature(t, repo, "review-flow")

	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "review-flow"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "feature.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Служебные untracked артефакты агента должны игнорироваться и не попадать в коммит.
	if err := os.MkdirAll(filepath.Join(wt, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".agents", "hooks.json"), []byte(`{"hooks":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wt, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".codex", "hooks.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "review-flow"); err != nil {
		t.Fatalf("phase review: %v", err)
	}

	res, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "review-flow",
		CommitMessage: "feat(review-flow): завершить фичу",
		Merge:         true,
		Cleanup:       true,
		NoSync:        true,
	})
	if err != nil {
		t.Fatalf("FinishChange from review failed: %v", err)
	}
	if !res.Committed || res.CommitSHA == "" {
		t.Fatalf("expected commit created, got %+v", res)
	}
	if !res.Merged || res.MergedInto != "main" || !res.CleanedUp {
		t.Fatalf("expected merged and cleaned up, got %+v", res)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("expected worktree %s removed", wt)
	}

	files := runFinishGit(t, repo, "show", "--name-only", "--pretty=format:", "HEAD")
	if !strings.Contains(files, "feature.go") || !strings.Contains(files, "openspec/specs/review-flow/spec.md") {
		t.Fatalf("expected feature.go and merged spec in commit, got:\n%s", files)
	}
	for _, forbidden := range []string{".ctx/", ".context/", ".agents/hooks.json", ".codex/"} {
		if strings.Contains(files, forbidden) {
			t.Fatalf("forbidden harness artifact %q leaked into commit:\n%s", forbidden, files)
		}
	}
}

func TestFinishChangeRecoveryAfterArchiveInSpecPhaseAndIdempotentMerge(t *testing.T) {
	repo := initFinishTestRepo(t)
	wt := startFinishFeature(t, repo, "archived-recovery")

	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "archived-recovery"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "work.txt"), []byte("done\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Шаг 1: архивация без коммита переводит worktree в phase=spec.
	archRes, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir: wt,
		ChangeName:  "archived-recovery",
		NoSync:      true,
	})
	if err != nil || archRes.ArchiveDir == "" || !archRes.BindingCleared {
		t.Fatalf("expected archive + cleared binding, got res=%+v err=%v", archRes, err)
	}
	sess, err := ctxclient.LoadSessionBinding(wt)
	if err != nil || sess.Phase != contracts.PhaseSpec {
		t.Fatalf("expected phase=spec after archive, got %+v err=%v", sess, err)
	}

	// Попытка --merge без --commit дает подсказку на ctx agent finish --commit (а не на git commit).
	if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir: wt,
		ChangeName:  "archived-recovery",
		Merge:       true,
		NoSync:      true,
	}); err == nil || !strings.Contains(err.Error(), "--commit") {
		t.Fatalf("expected dirty merge hint pointing to --commit, got %v", err)
	}

	// Шаг 2: коммит уже заархивированного worktree из phase=spec (без merge).
	commitRes, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "archived-recovery",
		CommitMessage: "feat: fix archived branch",
		NoSync:        true,
	})
	if err != nil || !commitRes.AlreadyArchive || !commitRes.Committed {
		t.Fatalf("expected archived recovery commit, got res=%+v err=%v", commitRes, err)
	}

	// Шаг 3: идемпотентный повтор с --commit и --merge на уже чистой ветке не падает и вливает ветку.
	mergeRes, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "archived-recovery",
		CommitMessage: "feat: idempotent retry",
		Merge:         true,
		Cleanup:       true,
		NoSync:        true,
	})
	if err != nil || mergeRes.Committed || !mergeRes.Merged || !mergeRes.CleanedUp {
		t.Fatalf("expected idempotent merge without second commit, got res=%+v err=%v", mergeRes, err)
	}
}

func TestFinishChangeExplicitPathsCommitOnlyRequestedFiles(t *testing.T) {
	repo := initFinishTestRepo(t)
	wt := startFinishFeature(t, repo, "explicit-paths")

	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "explicit-paths"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir: wt,
		ChangeName:  "explicit-paths",
		NoSync:      true,
	}); err != nil {
		t.Fatalf("archive failed: %v", err)
	}

	if err := os.WriteFile(filepath.Join(wt, "a.txt"), []byte("A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "b.txt"), []byte("B\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Даже если b.txt уже в индексе, явный --path a.txt должен зафиксировать только a.txt.
	runFinishGit(t, wt, "add", "b.txt")

	res, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "explicit-paths",
		CommitMessage: "feat: commit only a.txt",
		CommitPaths:   []string{"a.txt"},
		NoSync:        true,
	})
	if err != nil {
		t.Fatalf("FinishChange explicit path failed: %v", err)
	}
	if !res.Committed || len(res.CommittedPaths) != 1 || res.CommittedPaths[0] != "a.txt" {
		t.Fatalf("expected only a.txt committed, got %+v", res)
	}

	committedFiles := runFinishGit(t, wt, "show", "--name-only", "--pretty=format:", "HEAD")
	if !strings.Contains(committedFiles, "a.txt") || strings.Contains(committedFiles, "b.txt") {
		t.Fatalf("expected only a.txt in HEAD commit, got:\n%s", committedFiles)
	}
	status, err := ctxclient.GitStatus(context.Background(), wt)
	if err != nil {
		t.Fatalf("GitStatus: %v", err)
	}
	var foundB bool
	for _, st := range status {
		if st.Path == "b.txt" {
			foundB = true
		}
	}
	if !foundB {
		t.Fatalf("expected b.txt to remain uncommitted in status: %+v", status)
	}
}

func TestFinishChangeSafetyRejectionsFailClosedBeforeArchive(t *testing.T) {
	t.Run("spec phase active change forbids commit", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		wt := startFinishFeature(t, repo, "spec-block")

		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "spec-block",
			CommitMessage: "feat: bypass spec",
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "фазы spec") {
			t.Fatalf("expected spec-phase commit rejection, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(wt, "openspec", "changes", "spec-block")); statErr != nil {
			t.Fatalf("expected active change untouched after fail-closed rejection: %v", statErr)
		}
	})

	t.Run("review phase detects LOCAL SPEC CHANGED", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		wt := startFinishFeature(t, repo, "review-drift")

		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "review-drift"); err != nil {
			t.Fatalf("phase implement: %v", err)
		}
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "review-drift"); err != nil {
			t.Fatalf("phase review: %v", err)
		}
		specFile := filepath.Join(wt, "openspec", "changes", "review-drift", "specs", "review-drift", "spec.md")
		if err := os.WriteFile(specFile, []byte("# Capability: review-drift\n\n## ADDED Requirements\n\n### Requirement: Drifted\nThe system SHALL drift.\n\n#### Scenario: Drift\n- **WHEN** called\n- **THEN** fails\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "review-drift",
			CommitMessage: "feat: should fail",
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "ctx agent spec repin") {
			t.Fatalf("expected LOCAL SPEC CHANGED block in review phase, got %v", err)
		}
	})

	t.Run("sensitive file and harness artifacts blocked in worktree, dir path, and index", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		wt := startFinishFeature(t, repo, "secret-block")

		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "secret-block"); err != nil {
			t.Fatalf("phase implement: %v", err)
		}
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "secret-block"); err != nil {
			t.Fatalf("phase review: %v", err)
		}

		// 1. --path без --commit отклоняется.
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir: wt,
			ChangeName:  "secret-block",
			CommitPaths: []string{"README.md"},
			NoSync:      true,
		}); err == nil || !strings.Contains(err.Error(), "--commit") {
			t.Fatalf("expected --path without --commit error, got %v", err)
		}

		// 2. Выход за границы worktree и путь `.` отклоняются.
		for _, badPath := range []string{".", "../outside.txt", ".ctx/session.json", ".env"} {
			if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
				WorktreeDir:   wt,
				ChangeName:    "secret-block",
				CommitMessage: "feat: bad path",
				CommitPaths:   []string{badPath},
				NoSync:        true,
			}); err == nil {
				t.Fatalf("expected error for forbidden path %q", badPath)
			}
		}

		// 3. Каталог .agents с файлом .agents/hooks.json отклоняется при --path .agents.
		if err := os.MkdirAll(filepath.Join(wt, ".agents"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wt, ".agents", "hooks.json"), []byte(`{}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "secret-block",
			CommitMessage: "feat: dir bypass",
			CommitPaths:   []string{".agents"},
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), ".agents/hooks.json") {
			t.Fatalf("expected forbidden artifact inside dir error, got %v", err)
		}

		// 4. Чувствительный файл .env в рабочем дереве блокирует автосбор ДО архивации.
		if err := os.WriteFile(filepath.Join(wt, ".env"), []byte("TOKEN=secret\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "secret-block",
			CommitMessage: "feat: auto commit with secret",
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), ".env") {
			t.Fatalf("expected .env auto-commit rejection, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(wt, "openspec", "changes", "secret-block")); statErr != nil {
			t.Fatalf("expected active change untouched when .env blocks preflight: %v", statErr)
		}

		// 5. Уже проиндексированный .agents/hooks.json блокирует коммит даже с безопасным --path.
		_ = os.Remove(filepath.Join(wt, ".env"))
		if err := os.WriteFile(filepath.Join(wt, "safe.txt"), []byte("ok\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, wt, "add", "-f", ".agents/hooks.json")
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "secret-block",
			CommitMessage: "feat: staged harness artifact",
			CommitPaths:   []string{"safe.txt"},
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), ".agents/hooks.json") {
			t.Fatalf("expected staged harness artifact rejection, got %v", err)
		}
	})
}

func TestFinishChangeReviewHardeningEdgeCases(t *testing.T) {
	t.Run("historical archive slug and partial suffix cannot bypass spec phase", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		// Добавляем исторический архив в main до ответвления новой фичи.
		histDir := filepath.Join(repo, "openspec", "changes", "archive", "2026-12-01-old-feature")
		if err := os.MkdirAll(histDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(histDir, "proposal.md"), []byte("# Old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, repo, "add", "openspec/changes/archive/2026-12-01-old-feature/proposal.md")
		runFinishGit(t, repo, "commit", "-m", "chore: historical archive")

		wt := startFinishFeature(t, repo, "new-spec")
		if err := os.WriteFile(filepath.Join(wt, "sneaky.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		// Исторический slug не должен позволять коммит из phase=spec.
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "old-feature",
			CommitMessage: "feat: bypass via old archive",
			NoSync:        true,
		}); err == nil {
			t.Fatal("expected historical archive slug rejected in spec phase")
		}
		// Частичный суффикс "feature" не должен матчить 2026-12-01-old-feature.
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "feature",
			CommitMessage: "feat: bypass via suffix",
			NoSync:        true,
		}); err == nil {
			t.Fatal("expected partial suffix archive slug rejected")
		}
		// Запрещенные имена archive / .. отклоняются.
		for _, bad := range []string{"archive", "..", "."} {
			if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
				WorktreeDir: wt,
				ChangeName:  bad,
				NoSync:      true,
			}); err == nil {
				t.Fatalf("expected invalid change name %q rejected", bad)
			}
		}
		// Поврежденный .ctx/session.json завершается fail-closed.
		if err := os.WriteFile(filepath.Join(wt, ".ctx", "session.json"), []byte("{bad json"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "new-spec",
			CommitMessage: "feat: corrupt session",
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), "привязку сессии") {
			t.Fatalf("expected fail-closed error on corrupt session.json, got %v", err)
		}
	})

	t.Run("unmerged conflict entries are rejected before archive and commit", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		wt := startFinishFeature(t, repo, "conflict-guard")
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "conflict-guard"); err != nil {
			t.Fatalf("phase implement: %v", err)
		}
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "conflict-guard"); err != nil {
			t.Fatalf("phase review: %v", err)
		}

		// Создаем реальный merge-конфликт (UU) в README.md.
		if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# Main edit\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, repo, "add", "README.md")
		runFinishGit(t, repo, "commit", "-m", "chore: main edit")

		if err := os.WriteFile(filepath.Join(wt, "README.md"), []byte("# Feature edit\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, wt, "add", "README.md")
		runFinishGit(t, wt, "commit", "-m", "feat: feature edit")
		cmd := exec.Command("git", "merge", "main")
		cmd.Dir = wt
		if err := cmd.Run(); err == nil {
			t.Fatal("expected git merge conflict")
		}

		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "conflict-guard",
			CommitMessage: "feat: commit conflict",
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "конфликт слияния") {
			t.Fatalf("expected unmerged conflict rejection, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(wt, "openspec", "changes", "conflict-guard")); statErr != nil {
			t.Fatalf("expected active change untouched after conflict rejection: %v", statErr)
		}
	})

	t.Run("merge preflight and partial path with merge fail before archive", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		wt := startFinishFeature(t, repo, "merge-preflight")
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "merge-preflight"); err != nil {
			t.Fatalf("phase implement: %v", err)
		}
		if err := os.WriteFile(filepath.Join(wt, "code.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		// 1. Грязный основной worktree отклоняется ДО архивации и коммита.
		if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("dirty main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "merge-preflight",
			CommitMessage: "feat: should not archive",
			Merge:         true,
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "основной worktree") {
			t.Fatalf("expected dirty main worktree preflight error, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(wt, "openspec", "changes", "merge-preflight")); statErr != nil {
			t.Fatalf("expected change unarchived when main worktree is dirty: %v", statErr)
		}
		runFinishGit(t, repo, "checkout", "--", "README.md")

		// 2. Активное изменение + --path code.go + --merge отклоняется ДО архивации.
		_, err = ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "merge-preflight",
			CommitMessage: "feat: partial merge",
			CommitPaths:   []string{"code.go"},
			Merge:         true,
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "openspec/") {
			t.Fatalf("expected active change + --path + --merge preflight error, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(wt, "openspec", "changes", "merge-preflight")); statErr != nil {
			t.Fatalf("expected change unarchived when --path + --merge fails preflight: %v", statErr)
		}
	})

	t.Run("symlinks and case-insensitive harness paths", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		wt := startFinishFeature(t, repo, "symlink-safety")
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "symlink-safety"); err != nil {
			t.Fatalf("phase implement: %v", err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir: wt,
			ChangeName:  "symlink-safety",
			NoSync:      true,
		}); err != nil {
			t.Fatalf("archive: %v", err)
		}

		// 1. Висячий симлинк за пределы worktree отклоняется.
		if err := os.Symlink("/nonexistent/outside/secret.txt", filepath.Join(wt, "dangling.txt")); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "symlink-safety",
			CommitMessage: "feat: dangling",
			CommitPaths:   []string{"dangling.txt"},
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), "за пределы worktree") {
			t.Fatalf("expected dangling outside symlink rejected, got %v", err)
		}
		_ = os.Remove(filepath.Join(wt, "dangling.txt"))

		// 2. Симлинк внутри каталога на .env отклоняется.
		if err := os.MkdirAll(filepath.Join(wt, "safe_dir"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wt, ".env"), []byte("SECRET=1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("../.env", filepath.Join(wt, "safe_dir", "leak")); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "symlink-safety",
			CommitMessage: "feat: dir symlink leak",
			CommitPaths:   []string{"safe_dir"},
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), ".env") {
			t.Fatalf("expected symlink to .env inside dir rejected, got %v", err)
		}
		_ = os.RemoveAll(filepath.Join(wt, "safe_dir"))
		_ = os.Remove(filepath.Join(wt, ".env"))

		// 3. Регистронезависимая проверка .Agents/hooks.json и вложенного .git.
		for _, bad := range []string{".Agents/hooks.json", ".CTX/session.json", "sub/.git/config"} {
			if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
				WorktreeDir:   wt,
				ChangeName:    "symlink-safety",
				CommitMessage: "feat: case bypass",
				CommitPaths:   []string{bad},
				NoSync:        true,
			}); err == nil {
				t.Fatalf("expected forbidden path %q rejected", bad)
			}
		}

		// 4. Валидный внутренний симлинк --path link.txt коммитит сам link.txt, а не цель b.txt.
		if err := os.WriteFile(filepath.Join(wt, "b.txt"), []byte("target\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("b.txt", filepath.Join(wt, "link.txt")); err != nil {
			t.Fatal(err)
		}
		res, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "symlink-safety",
			CommitMessage: "feat: commit symlink itself",
			CommitPaths:   []string{"link.txt"},
			NoSync:        true,
		})
		if err != nil {
			t.Fatalf("expected valid internal symlink commit to succeed, got %v", err)
		}
		if len(res.CommittedPaths) != 1 || res.CommittedPaths[0] != "link.txt" {
			t.Fatalf("expected only link.txt committed, got %+v", res.CommittedPaths)
		}
	})

	t.Run("staged deletion, rename, AD cancel-out, and trailing-space filename", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		if err := os.WriteFile(filepath.Join(repo, "delete_me.txt"), []byte("bye\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "old_name.txt"), []byte("same content\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, repo, "add", "delete_me.txt", "old_name.txt")
		runFinishGit(t, repo, "commit", "-m", "chore: seed files")

		wt := startFinishFeature(t, repo, "git-edge-cases")
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "git-edge-cases"); err != nil {
			t.Fatalf("phase implement: %v", err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir: wt,
			ChangeName:  "git-edge-cases",
			NoSync:      true,
		}); err != nil {
			t.Fatalf("archive: %v", err)
		}

		// 1. Staged deletion (D ) с явным --path.
		runFinishGit(t, wt, "rm", "delete_me.txt")
		resDel, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "git-edge-cases",
			CommitMessage: "chore: delete file",
			CommitPaths:   []string{"delete_me.txt"},
			NoSync:        true,
		})
		if err != nil || !resDel.Committed || len(resDel.CommittedPaths) != 1 || resDel.CommittedPaths[0] != "delete_me.txt" {
			t.Fatalf("expected staged deletion committed, got res=%+v err=%v", resDel, err)
		}

		// 2. Staged rename (R ): частичный --path отклоняется, оба пути коммитятся.
		runFinishGit(t, wt, "mv", "old_name.txt", "new_name.txt")
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "git-edge-cases",
			CommitMessage: "refactor: split rename",
			CommitPaths:   []string{"old_name.txt"},
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), "переименование") {
			t.Fatalf("expected partial rename rejection, got %v", err)
		}
		resRen, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "git-edge-cases",
			CommitMessage: "refactor: rename file",
			CommitPaths:   []string{"old_name.txt", "new_name.txt"},
			NoSync:        true,
		})
		if err != nil || !resRen.Committed {
			t.Fatalf("expected full rename committed, got res=%+v err=%v", resRen, err)
		}

		// 3. Файл с пробелом в конце имени корректно коммитится без TrimSpace.
		spacedName := "notes.txt "
		if err := os.WriteFile(filepath.Join(wt, spacedName), []byte("space\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		resAll, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "git-edge-cases",
			CommitMessage: "feat: commit archive and spaced file",
			NoSync:        true,
		})
		if err != nil || !resAll.Committed {
			t.Fatalf("expected trailing-space file committed, got res=%+v err=%v", resAll, err)
		}

		// 4. AD (добавлен в индекс и удален с диска) при --commit + --merge корректно пропускает пустой коммит и вливает ветку.
		if err := os.WriteFile(filepath.Join(wt, "ephemeral.txt"), []byte("tmp\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, wt, "add", "ephemeral.txt")
		_ = os.Remove(filepath.Join(wt, "ephemeral.txt"))
		resAD, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "git-edge-cases",
			CommitMessage: "chore: empty after AD",
			Merge:         true,
			Cleanup:       true,
			NoSync:        true,
		})
		if err != nil || resAD.Committed || !resAD.Merged || !resAD.CleanedUp {
			t.Fatalf("expected AD cancel-out to skip empty commit and merge cleanly, got res=%+v err=%v", resAD, err)
		}
	})
}
