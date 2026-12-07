package ctxclient_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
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

	// Без зафиксированного снимка ревью коммит уже архивированного грязного worktree должен отклоняться с сохранением правок.
	if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "archived-recovery",
		CommitMessage: "feat: should fail without snapshot",
		NoSync:        true,
	}); err == nil || !strings.Contains(err.Error(), "снимок ревью") {
		t.Fatalf("expected archived dirty branch without snapshot rejected, got %v", err)
	}
	if raw, err := os.ReadFile(filepath.Join(wt, "work.txt")); err != nil || string(raw) != "done\n" {
		t.Fatalf("expected work.txt preserved after rejection, got %q err=%v", string(raw), err)
	}

	// Фиксируем снимок ревью текущего diff.
	if diffOut, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil || !strings.Contains(diffOut, "# Review snapshot:") {
		t.Fatalf("CleanReviewDiff failed: err=%v out=%s", err, diffOut)
	}

	// Шаг 2: коммит уже заархивированного worktree из phase=spec при совпадающем снимке (без merge).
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
	if err != nil || mergeRes.Committed || !mergeRes.Merged || !mergeRes.CleanedUp || !mergeRes.BranchDeleted {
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
	// Посторонняя staged-запись b.txt при явном --path a.txt отклоняется fail-closed с сохранением индекса и правок.
	runFinishGit(t, wt, "add", "b.txt")
	if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
		t.Fatalf("CleanReviewDiff: %v", err)
	}
	if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "explicit-paths",
		CommitMessage: "feat: reject foreign staged b.txt",
		CommitPaths:   []string{"a.txt"},
		NoSync:        true,
	}); err == nil || !strings.Contains(err.Error(), "посторонняя запись") {
		t.Fatalf("expected foreign staged b.txt rejected, got %v", err)
	}
	// Убеждаемся, что b.txt осталась staged в индексе.
	stAfterReject, err := ctxclient.GitStatus(context.Background(), wt)
	if err != nil {
		t.Fatalf("GitStatus: %v", err)
	}
	var bStillStaged bool
	for _, st := range stAfterReject {
		if st.Path == "b.txt" && st.Staged {
			bStillStaged = true
		}
	}
	if !bStillStaged {
		t.Fatalf("expected b.txt preserved as staged after rejection: %+v", stAfterReject)
	}

	// После снятия b.txt из индекса явный --path a.txt коммитит строго a.txt, оставляя b.txt в рабочем дереве.
	runFinishGit(t, wt, "reset", "-q", "HEAD", "--", "b.txt")
	if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
		t.Fatalf("CleanReviewDiff after reset: %v", err)
	}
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
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatalf("CleanReviewDiff symlink: %v", err)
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

	t.Run("staged deletion, rename, AD divergence rejection, and trailing-space filename", func(t *testing.T) {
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

		// 1. Staged deletion (D ) с явным --path и снимком ревью.
		runFinishGit(t, wt, "rm", "delete_me.txt")
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatalf("CleanReviewDiff delete: %v", err)
		}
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

		// 2. Staged rename (R ): частичный --path отклоняется, оба пути коммитятся после ревью.
		runFinishGit(t, wt, "mv", "old_name.txt", "new_name.txt")
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatalf("CleanReviewDiff rename: %v", err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "git-edge-cases",
			CommitMessage: "refactor: split rename",
			CommitPaths:   []string{"old_name.txt"},
			NoSync:        true,
		}); err == nil {
			t.Fatalf("expected partial rename rejection, got nil")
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

		// 3. Файл с пробелом в конце имени корректно коммитится без TrimSpace после ревью.
		spacedName := "notes.txt "
		if err := os.WriteFile(filepath.Join(wt, spacedName), []byte("space\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatalf("CleanReviewDiff spaced: %v", err)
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

		// 4. AD (добавлен в индекс и удален с диска) отклоняется fail-closed как расхождение индекса с рабочим деревом.
		if err := os.WriteFile(filepath.Join(wt, "ephemeral.txt"), []byte("tmp\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, wt, "add", "ephemeral.txt")
		_ = os.Remove(filepath.Join(wt, "ephemeral.txt"))
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatalf("CleanReviewDiff AD: %v", err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "git-edge-cases",
			CommitMessage: "chore: reject AD divergence",
			Merge:         true,
			Cleanup:       true,
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), "расхождение с рабочим деревом") {
			t.Fatalf("expected AD divergence rejected fail-closed, got %v", err)
		}
		// После очистки индекса чистая ветка вливается без создания лишнего коммита.
		runFinishGit(t, wt, "reset", "-q", "HEAD", "--", "ephemeral.txt")
		ctxclient.ClearReviewSnapshot(wt)
		resClean, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "git-edge-cases",
			CommitMessage: "chore: clean merge",
			Merge:         true,
			Cleanup:       true,
			NoSync:        true,
		})
		if err != nil || resClean.Committed || !resClean.Merged || !resClean.CleanedUp || !resClean.BranchDeleted {
			t.Fatalf("expected clean branch to skip empty commit and merge cleanly, got res=%+v err=%v", resClean, err)
		}
	})
}

func TestFinishChangeVerifiedSnapshotFullFlow(t *testing.T) {
	repo := initFinishTestRepo(t)
	wt := startFinishFeature(t, repo, "verified-flow")

	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "verified-flow"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "app.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "run.sh"), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("app.go", filepath.Join(wt, "link.go")); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "verified-flow"); err != nil {
		t.Fatalf("phase review: %v", err)
	}

	diffOut, err := ctxclient.CleanReviewDiff(context.Background(), wt, "")
	if err != nil {
		t.Fatalf("CleanReviewDiff: %v", err)
	}
	if !strings.Contains(diffOut, "# Review snapshot:") {
		t.Fatalf("expected review snapshot footer in diff:\n%s", diffOut)
	}
	snap, err := ctxclient.LoadReviewSnapshot(wt)
	if err != nil {
		t.Fatalf("LoadReviewSnapshot: %v", err)
	}
	kinds := make(map[string]ctxclient.ReviewSnapshotEntry, len(snap.Entries))
	for _, e := range snap.Entries {
		kinds[e.Path] = e
	}
	if kinds["app.go"].Kind != "file" || kinds["app.go"].SHA256 == "" {
		t.Fatalf("expected app.go as file with sha256, got %+v", kinds["app.go"])
	}
	if kinds["run.sh"].Kind != "exec" || kinds["run.sh"].SHA256 == "" {
		t.Fatalf("expected run.sh as exec with sha256, got %+v", kinds["run.sh"])
	}
	if kinds["link.go"].Kind != "symlink" || kinds["link.go"].LinkTarget != "app.go" {
		t.Fatalf("expected link.go as symlink->app.go, got %+v", kinds["link.go"])
	}

	res, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "verified-flow",
		CommitMessage: "feat(verified-flow): verified snapshot finish",
		SnapshotSHA:   snap.SnapshotSHA256[:12],
		Merge:         true,
		Cleanup:       true,
		NoSync:        true,
	})
	if err != nil {
		t.Fatalf("FinishChange with verified snapshot failed: %v", err)
	}
	if !res.Committed || !res.Merged || !res.CleanedUp || !res.BranchDeleted || res.AlreadyMerged {
		t.Fatalf("unexpected FinishChange result: %+v", res)
	}
	files := runFinishGit(t, repo, "show", "--name-only", "--pretty=format:", "HEAD")
	for _, want := range []string{"app.go", "run.sh", "link.go", "openspec/specs/verified-flow/spec.md"} {
		if !strings.Contains(files, want) {
			t.Fatalf("expected %q in merged commit, got:\n%s", want, files)
		}
	}
}

func TestFinishChangeRejectsPostReviewMutationsAndPreservesUserChanges(t *testing.T) {
	setupReviewed := func(t *testing.T, slug string) (string, string, *ctxclient.ReviewSnapshot) {
		t.Helper()
		repo := initFinishTestRepo(t)
		wt := startFinishFeature(t, repo, slug)
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, slug); err != nil {
			t.Fatalf("phase implement: %v", err)
		}
		if err := os.WriteFile(filepath.Join(wt, "app.go"), []byte("package main\n// v1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("app.go", filepath.Join(wt, "alias.go")); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, slug); err != nil {
			t.Fatalf("phase review: %v", err)
		}
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatalf("CleanReviewDiff: %v", err)
		}
		snap, err := ctxclient.LoadReviewSnapshot(wt)
		if err != nil {
			t.Fatalf("LoadReviewSnapshot: %v", err)
		}
		return repo, wt, snap
	}

	t.Run("content modified after review", func(t *testing.T) {
		_, wt, snap := setupReviewed(t, "mut-content")
		if err := os.WriteFile(filepath.Join(wt, "app.go"), []byte("package main\n// v2 unreviewed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "mut-content",
			CommitMessage: "feat: should reject",
			SnapshotSHA:   snap.SnapshotSHA256[:12],
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "содержимое файла") {
			t.Fatalf("expected content mismatch error, got %v", err)
		}
		if raw, _ := os.ReadFile(filepath.Join(wt, "app.go")); !strings.Contains(string(raw), "v2 unreviewed") {
			t.Fatalf("expected user edit preserved, got %q", string(raw))
		}
		if _, statErr := os.Stat(filepath.Join(wt, "openspec", "changes", "mut-content")); statErr != nil {
			t.Fatalf("expected change unarchived after rejection: %v", statErr)
		}
	})

	t.Run("new file added after review", func(t *testing.T) {
		_, wt, _ := setupReviewed(t, "mut-add")
		if err := os.WriteFile(filepath.Join(wt, "extra.txt"), []byte("unreviewed\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "mut-add",
			CommitMessage: "feat: should reject",
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "extra.txt") {
			t.Fatalf("expected new file mismatch error, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(wt, "extra.txt")); statErr != nil {
			t.Fatalf("expected extra.txt preserved: %v", statErr)
		}
	})

	t.Run("file mode changed after review", func(t *testing.T) {
		_, wt, _ := setupReviewed(t, "mut-mode")
		if err := os.Chmod(filepath.Join(wt, "app.go"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "mut-mode",
			CommitMessage: "feat: should reject",
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "тип/режим") {
			t.Fatalf("expected file mode mismatch error, got %v", err)
		}
	})

	t.Run("symlink target changed after review", func(t *testing.T) {
		_, wt, _ := setupReviewed(t, "mut-symlink")
		_ = os.Remove(filepath.Join(wt, "alias.go"))
		if err := os.Symlink("README.md", filepath.Join(wt, "alias.go")); err != nil {
			t.Fatal(err)
		}
		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "mut-symlink",
			CommitMessage: "feat: should reject",
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "цель симлинка") {
			t.Fatalf("expected symlink target mismatch error, got %v", err)
		}
	})

	t.Run("HEAD changed after review", func(t *testing.T) {
		_, wt, _ := setupReviewed(t, "mut-head")
		if err := os.WriteFile(filepath.Join(wt, "side.txt"), []byte("side\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, wt, "add", "side.txt")
		runFinishGit(t, wt, "commit", "-m", "chore: unreviewed commit")
		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "mut-head",
			CommitMessage: "feat: should reject",
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "HEAD изменился") {
			t.Fatalf("expected HEAD mismatch error, got %v", err)
		}
	})

	t.Run("branch changed after review", func(t *testing.T) {
		_, wt, _ := setupReviewed(t, "mut-branch")
		runFinishGit(t, wt, "checkout", "-b", "feat/other-branch")
		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "mut-branch",
			CommitMessage: "feat: should reject",
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "ветка изменилась") {
			t.Fatalf("expected branch mismatch error, got %v", err)
		}
	})

	t.Run("foreign staged entry without snapshot rejected before archive", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		wt := startFinishFeature(t, repo, "foreign-index")
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "foreign-index"); err != nil {
			t.Fatalf("phase implement: %v", err)
		}
		if err := os.WriteFile(filepath.Join(wt, "foreign.txt"), []byte("staged\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, wt, "add", "foreign.txt")
		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "foreign-index",
			CommitMessage: "feat: reject foreign staged",
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "посторонняя запись") {
			t.Fatalf("expected foreign staged rejection, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(wt, "openspec", "changes", "foreign-index")); statErr != nil {
			t.Fatalf("expected active change untouched: %v", statErr)
		}
	})

	t.Run("MM index-worktree divergence rejected before archive", func(t *testing.T) {
		_, wt, _ := setupReviewed(t, "mut-mm")
		runFinishGit(t, wt, "add", "app.go")
		if err := os.WriteFile(filepath.Join(wt, "app.go"), []byte("package main\n// unstaged delta\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "mut-mm",
			CommitMessage: "feat: reject MM",
			NoSync:        true,
		})
		if err == nil || !strings.Contains(err.Error(), "расхождение с рабочим деревом") {
			t.Fatalf("expected MM divergence rejection, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(wt, "openspec", "changes", "mut-mm")); statErr != nil {
			t.Fatalf("expected active change untouched: %v", statErr)
		}
	})
}

func TestFinishChangeGitHookFailureRollsBackIndexAndRetriesCleanly(t *testing.T) {
	repo := initFinishTestRepo(t)
	wt := startFinishFeature(t, repo, "hook-retry")

	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "hook-retry"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "feature.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "hook-retry"); err != nil {
		t.Fatalf("phase review: %v", err)
	}
	if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
		t.Fatalf("CleanReviewDiff: %v", err)
	}
	initialSnap, err := ctxclient.LoadReviewSnapshot(wt)
	if err != nil {
		t.Fatalf("LoadReviewSnapshot: %v", err)
	}

	hookPath := filepath.Join(repo, ".git", "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho 'pre-commit lint failed' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	res1, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "hook-retry",
		CommitMessage: "feat(hook-retry): commit blocked by hook",
		SnapshotSHA:   initialSnap.SnapshotSHA256[:12],
		Merge:         true,
		Cleanup:       true,
		NoSync:        true,
	})
	if err == nil || !strings.Contains(err.Error(), "pre-commit lint failed") {
		t.Fatalf("expected pre-commit hook failure, got res=%+v err=%v", res1, err)
	}
	if res1 == nil || res1.ArchiveDir == "" || res1.Committed || res1.Merged {
		t.Fatalf("expected partial result with archive done and commit=false, got %+v", res1)
	}

	// Индекс должен быть очищен от добавленных командой путей, а feature.go сохранен.
	st, err := ctxclient.GitStatus(context.Background(), wt)
	if err != nil {
		t.Fatalf("GitStatus after hook failure: %v", err)
	}
	for _, entry := range st {
		if entry.Staged {
			t.Fatalf("expected index rolled back after hook failure, found staged entry: %+v", entry)
		}
	}
	if raw, err := os.ReadFile(filepath.Join(wt, "feature.go")); err != nil || string(raw) != "package main\n" {
		t.Fatalf("expected feature.go preserved, got %q err=%v", string(raw), err)
	}

	// Чиним хук и повторяем с тем же исходным --snapshot (без правки файлов): коммит и слияние проходят чисто.
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	res2, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "hook-retry",
		CommitMessage: "feat(hook-retry): commit after hook fix",
		SnapshotSHA:   initialSnap.SnapshotSHA256[:12],
		Merge:         true,
		Cleanup:       true,
		NoSync:        true,
	})
	if err != nil {
		t.Fatalf("retry after hook fix failed: %v", err)
	}
	if !res2.AlreadyArchive || !res2.Committed || !res2.Merged || !res2.CleanedUp || !res2.BranchDeleted {
		t.Fatalf("unexpected retry result: %+v", res2)
	}
	logCount := strings.TrimSpace(runFinishGit(t, repo, "rev-list", "--count", "HEAD"))
	if logCount != "2" {
		t.Fatalf("expected exactly 2 commits in main (init + 1 feature commit), got %s", logCount)
	}
}

func TestFinishChangeMergeConflictAcrossTwoAdjacentBranchesPreservesCleanMain(t *testing.T) {
	repo := initFinishTestRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "shared.go"), []byte("package main\n\nconst value = \"base\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "shared.go")
	runFinishGit(t, repo, "commit", "-m", "chore: seed shared.go")

	wtA := startFinishFeature(t, repo, "branch-a")
	wtB := startFinishFeature(t, repo, "branch-b")

	// Ветка A меняет shared.go и успешно вливается в main.
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wtA, contracts.PhaseImplement, "branch-a"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtA, "shared.go"), []byte("package main\n\nconst value = \"from-branch-a\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wtA, contracts.PhaseReview, "branch-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.CleanReviewDiff(context.Background(), wtA, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wtA,
		ChangeName:    "branch-a",
		CommitMessage: "feat(branch-a): update shared.go",
		Merge:         true,
		Cleanup:       true,
		NoSync:        true,
	}); err != nil {
		t.Fatalf("FinishChange branch-a failed: %v", err)
	}
	mainHeadAfterA, err := ctxclient.GitHeadSHA(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}

	// Ветка B вносит конфликтующее изменение в ту же строку shared.go.
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wtB, contracts.PhaseImplement, "branch-b"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtB, "shared.go"), []byte("package main\n\nconst value = \"from-branch-b\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wtB, contracts.PhaseReview, "branch-b"); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.CleanReviewDiff(context.Background(), wtB, ""); err != nil {
		t.Fatal(err)
	}

	conflictRes, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wtB,
		ChangeName:    "branch-b",
		CommitMessage: "feat(branch-b): conflicting shared.go",
		Merge:         true,
		Cleanup:       true,
		NoSync:        true,
	})
	if err == nil || !strings.Contains(err.Error(), "конфликт слияния") {
		t.Fatalf("expected merge conflict error for branch-b, got res=%+v err=%v", conflictRes, err)
	}
	if conflictRes == nil || !conflictRes.Committed || conflictRes.CommitSHA == "" || conflictRes.Merged {
		t.Fatalf("expected commit preserved and merge=false on conflict, got %+v", conflictRes)
	}

	// main обязан остаться чистым (без конфликтов и правок, игнорируя служебный каталог .worktrees/) и на прежнем HEAD.
	mainStatus, err := ctxclient.GitStatus(context.Background(), repo)
	if err != nil {
		t.Fatalf("GitStatus(main): %v", err)
	}
	for _, st := range mainStatus {
		if st.Untracked && strings.HasPrefix(st.Path, ".worktrees/") {
			continue
		}
		t.Fatalf("expected main worktree clean on conflict, found unexpected entry: %+v", st)
	}
	mainHeadNow, err := ctxclient.GitHeadSHA(context.Background(), repo)
	if err != nil || mainHeadNow != mainHeadAfterA {
		t.Fatalf("expected main HEAD unchanged (%s), got %s err=%v", mainHeadAfterA, mainHeadNow, err)
	}
	if _, statErr := os.Stat(wtB); statErr != nil {
		t.Fatalf("expected branch-b worktree preserved: %v", statErr)
	}

	// Разрешаем конфликт в branch-b (вливаем main в branch-b) и повторяем FinishChange:
	// второй коммит финализации не создается, слияние и очистка завершаются чисто.
	mergeCmd := exec.Command("git", "merge", "main")
	mergeCmd.Dir = wtB
	_ = mergeCmd.Run() // ожидаем конфликт
	if err := os.WriteFile(filepath.Join(wtB, "shared.go"), []byte("package main\n\nconst value = \"from-branch-a-and-b\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, wtB, "add", "shared.go")
	runFinishGit(t, wtB, "commit", "--no-edit")
	wtBResolvedHead, err := ctxclient.GitHeadSHA(context.Background(), wtB)
	if err != nil {
		t.Fatal(err)
	}

	retryRes, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wtB,
		ChangeName:    "branch-b",
		CommitMessage: "feat(branch-b): must not create second commit",
		Merge:         true,
		Cleanup:       true,
		NoSync:        true,
	})
	if err != nil {
		t.Fatalf("retry FinishChange after conflict resolution failed: %v", err)
	}
	if retryRes.Committed || !retryRes.Merged || !retryRes.CleanedUp || !retryRes.BranchDeleted {
		t.Fatalf("expected clean merge without second commit, got %+v", retryRes)
	}
	mainHeadFinal, err := ctxclient.GitHeadSHA(context.Background(), repo)
	if err != nil || mainHeadFinal != wtBResolvedHead {
		t.Fatalf("expected main fast-forwarded to resolved branch-b HEAD %s, got %s", wtBResolvedHead, mainHeadFinal)
	}
}

func TestFinishChangeAlreadyMergedResumeSyncAndCleanupWithoutSecondCommit(t *testing.T) {
	repo := initFinishTestRepo(t)
	wt := startFinishFeature(t, repo, "resume-sync")

	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "resume-sync"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "svc.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseReview, "resume-sync"); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
		t.Fatal(err)
	}

	var syncStatus atomic.Int32
	var packStatus atomic.Int32
	syncStatus.Store(http.StatusInternalServerError)
	packStatus.Store(http.StatusInternalServerError)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/sources/sync":
			code := int(syncStatus.Load())
			if code != http.StatusOK {
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"error":"sync temporarily down"}`))
				return
			}
			_, _ = w.Write([]byte(`{"queued":true}`))
		case "/api/v1/context/pack":
			code := int(packStatus.Load())
			if code != http.StatusOK {
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"error":"pack temporarily down"}`))
				return
			}
			_, _ = w.Write([]byte(`{"materials":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := ctxclient.New(srv.URL, "")

	// 1. Первая попытка с --cleanup: архивация, коммит и merge проходят, но control-plane sync падает ->
	// worktree и ветка сохраняются для повтора (CleanupWarning != "").
	res1, err := ctxclient.FinishChange(context.Background(), cl, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "resume-sync",
		CommitMessage: "feat(resume-sync): add svc",
		Merge:         true,
		Cleanup:       true,
	})
	if err != nil {
		t.Fatalf("first finish failed unexpectedly: %v", err)
	}
	if !res1.Committed || !res1.Merged || res1.AlreadyMerged || res1.SyncTriggered || res1.SyncError == "" || res1.LocalContextSynced || res1.CleanedUp || res1.CleanupWarning == "" {
		t.Fatalf("expected merged with SyncError, deferred cleanup, and LocalContextSynced=false, got %+v", res1)
	}
	if _, statErr := os.Stat(wt); statErr != nil {
		t.Fatalf("expected worktree preserved when sync failed: %v", statErr)
	}
	mainHeadAfterMerge, err := ctxclient.GitHeadSHA(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}

	// 2. Повтор с --cleanup: control-plane sync проходит, но локальный /context/pack еще падает ->
	// честное LocalSyncWarning и worktree по-прежнему сохранен для повтора.
	syncStatus.Store(http.StatusOK)
	res2, err := ctxclient.FinishChange(context.Background(), cl, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "resume-sync",
		CommitMessage: "feat(resume-sync): should not commit again",
		Merge:         true,
		Cleanup:       true,
	})
	if err != nil {
		t.Fatalf("second finish failed: %v", err)
	}
	if res2.Committed || !res2.Merged || !res2.AlreadyMerged || !res2.SyncTriggered || res2.LocalContextSynced || res2.LocalSyncWarning == "" || res2.CleanedUp || res2.CleanupWarning == "" {
		t.Fatalf("expected AlreadyMerged=true, SyncTriggered=true, LocalContextSynced=false, deferred cleanup, got %+v", res2)
	}
	if headNow, _ := ctxclient.GitHeadSHA(context.Background(), repo); headNow != mainHeadAfterMerge {
		t.Fatalf("expected no second commit on already-merged retry: before=%s now=%s", mainHeadAfterMerge, headNow)
	}

	// 3. Финальный повтор с рабочим /context/pack и --cleanup: все этапы подтверждены, worktree и ветка удалены.
	packStatus.Store(http.StatusOK)
	res3, err := ctxclient.FinishChange(context.Background(), cl, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "resume-sync",
		CommitMessage: "feat(resume-sync): still no second commit",
		Merge:         true,
		Cleanup:       true,
	})
	if err != nil {
		t.Fatalf("third finish failed: %v", err)
	}
	if res3.Committed || !res3.Merged || !res3.AlreadyMerged || !res3.SyncTriggered || !res3.LocalContextSynced || res3.LocalSyncWarning != "" || !res3.CleanedUp || !res3.BranchDeleted {
		t.Fatalf("expected clean already-merged resume + full sync + cleanup, got %+v", res3)
	}
	if headNow, _ := ctxclient.GitHeadSHA(context.Background(), repo); headNow != mainHeadAfterMerge {
		t.Fatalf("expected main HEAD unchanged after cleanup: before=%s now=%s", mainHeadAfterMerge, headNow)
	}
	if _, statErr := os.Stat(wt); !os.IsNotExist(statErr) {
		t.Fatalf("expected worktree %s removed on cleanup", wt)
	}
}

func TestFinishChangeAdversarialReviewRegressions(t *testing.T) {
	t.Run("historical archive slug cannot authorize --merge without --commit", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		histDir := filepath.Join(repo, "openspec", "changes", "archive", "2026-12-01-old-hist")
		if err := os.MkdirAll(histDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(histDir, "proposal.md"), []byte("# Old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, repo, "add", "openspec/changes/archive/2026-12-01-old-hist/proposal.md")
		runFinishGit(t, repo, "commit", "-m", "chore: historical archive")

		wt := startFinishFeature(t, repo, "unapproved-merge")
		if err := os.WriteFile(filepath.Join(wt, "unapproved.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, wt, "add", "unapproved.go", "openspec/changes/unapproved-merge")
		runFinishGit(t, wt, "commit", "-m", "wip: unapproved")

		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir: wt,
			ChangeName:  "old-hist",
			Merge:       true,
			Cleanup:     true,
			NoSync:      true,
		}); err == nil {
			t.Fatal("expected historical archive slug rejected for --merge without --commit")
		}
	})

	t.Run("default auto-commit rejects outside symlink, .env symlink, and nested git repo", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		wt := startFinishFeature(t, repo, "auto-safety")
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "auto-safety"); err != nil {
			t.Fatal(err)
		}

		// 1. Внешний симлинк без --path.
		if err := os.Symlink("/nonexistent/outside.txt", filepath.Join(wt, "escape.txt")); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "auto-safety",
			CommitMessage: "feat: reject escape",
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), "за пределы worktree") {
			t.Fatalf("expected outside symlink rejected in auto-commit, got %v", err)
		}
		_ = os.Remove(filepath.Join(wt, "escape.txt"))

		// 2. Симлинк на .env без --path.
		if err := os.WriteFile(filepath.Join(wt, ".env"), []byte("SECRET=1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(".env", filepath.Join(wt, "alias.txt")); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "auto-safety",
			CommitMessage: "feat: reject .env symlink",
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), ".env") {
			t.Fatalf("expected .env symlink rejected in auto-commit, got %v", err)
		}
		_ = os.Remove(filepath.Join(wt, "alias.txt"))
		_ = os.Remove(filepath.Join(wt, ".env"))

		// 3. Вложенный git-репозиторий без --path.
		nested := filepath.Join(wt, "subrepo")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, nested, "init", "-b", "main")
		if err := os.WriteFile(filepath.Join(nested, "x.txt"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, nested, "add", "x.txt")
		runFinishGit(t, nested, "commit", "-m", "nested init")
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "auto-safety",
			CommitMessage: "feat: reject nested git",
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), "вложенный git-репозиторий") {
			t.Fatalf("expected nested git repo rejected in auto-commit, got %v", err)
		}
	})

	t.Run("pre-staged openspec change files commit cleanly after archive", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		wt := startFinishFeature(t, repo, "staged-spec")
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "staged-spec"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wt, "code.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, wt, "add", "openspec/changes/staged-spec")
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatal(err)
		}
		res, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "staged-spec",
			CommitMessage: "feat(staged-spec): archive pre-staged change",
			Merge:         true,
			Cleanup:       true,
			NoSync:        true,
		})
		if err != nil || !res.Committed || !res.Merged || !res.CleanedUp {
			t.Fatalf("expected pre-staged openspec change to archive and commit cleanly, got res=%+v err=%v", res, err)
		}
	})

	t.Run("hook failure without prior snapshot does not fabricate snapshot", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		wt := startFinishFeature(t, repo, "no-fab-snap")
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "no-fab-snap"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wt, "a.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		hookPath := filepath.Join(repo, ".git", "hooks", "pre-commit")
		if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(hookPath, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "no-fab-snap",
			CommitMessage: "feat: hook fails",
			NoSync:        true,
		}); err == nil {
			t.Fatal("expected hook failure")
		}
		if _, err := ctxclient.LoadReviewSnapshot(wt); !os.IsNotExist(err) {
			t.Fatalf("expected no fabricated review snapshot when none existed before archive, got err=%v", err)
		}
		if err := os.WriteFile(hookPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "no-fab-snap",
			CommitMessage: "feat: retry without diff must fail",
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), "снимок ревью") {
			t.Fatalf("expected retry without snapshot rejected, got %v", err)
		}
	})

	t.Run("chmod u-x 0755->0655 and D + ?? same-path divergence are rejected", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("v1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, repo, "add", "tracked.txt")
		runFinishGit(t, repo, "commit", "-m", "chore: seed tracked.txt")

		wt := startFinishFeature(t, repo, "mode-and-du")
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "mode-and-du"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wt, "run.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatal(err)
		}
		// 0o755 -> 0o655 меняет Git mode с 100755 на 100644.
		if err := os.Chmod(filepath.Join(wt, "run.sh"), 0o655); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "mode-and-du",
			CommitMessage: "feat: reject u-x",
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), "тип/режим") {
			t.Fatalf("expected 0755->0655 mode mismatch error, got %v", err)
		}

		// D  + ?? по одному пути (git rm + пересоздание файла).
		if err := os.Chmod(filepath.Join(wt, "run.sh"), 0o755); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, wt, "rm", "tracked.txt")
		if err := os.WriteFile(filepath.Join(wt, "tracked.txt"), []byte("recreated\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "mode-and-du",
			CommitMessage: "feat: reject D + ??",
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), "расхождение с рабочим деревом") {
			t.Fatalf("expected D + ?? divergence rejected, got %v", err)
		}

		// R  new + ?? old (переименование в индексе + пересоздание старого файла на диске).
		runFinishGit(t, wt, "reset", "-q", "HEAD", "--", "tracked.txt")
		runFinishGit(t, wt, "checkout", "--", "tracked.txt")
		runFinishGit(t, wt, "mv", "tracked.txt", "renamed.txt")
		if err := os.WriteFile(filepath.Join(wt, "tracked.txt"), []byte("recreated old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "mode-and-du",
			CommitMessage: "feat: reject R + ?? OrigPath",
			NoSync:        true,
		}); err == nil || !strings.Contains(err.Error(), "расхождение с рабочим деревом") {
			t.Fatalf("expected R + ?? OrigPath divergence rejected, got %v", err)
		}
	})

	t.Run("custom-named branch fast-forwarded after merge-conflict resolution resumes cleanly", func(t *testing.T) {
		repo := initFinishTestRepo(t)
		if err := os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("base\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, repo, "add", "shared.txt")
		runFinishGit(t, repo, "commit", "-m", "chore: seed shared.txt")

		wt := startFinishFeature(t, repo, "custom-resume")
		runFinishGit(t, wt, "branch", "-m", "work/custom-branch")
		if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "custom-resume"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wt, "shared.txt"), []byte("feature\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "custom-resume",
			CommitMessage: "feat(custom-resume): archive and commit",
			NoSync:        true,
		}); err != nil {
			t.Fatalf("archive+commit: %v", err)
		}

		// Продвигаем main параллельным коммитом, затем вливаем main в work/custom-branch (merge-коммит) и FF в main.
		if err := os.WriteFile(filepath.Join(repo, "other.txt"), []byte("main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runFinishGit(t, repo, "add", "other.txt")
		runFinishGit(t, repo, "commit", "-m", "chore: main advance")
		runFinishGit(t, wt, "merge", "--no-edit", "main")
		runFinishGit(t, repo, "merge", "--ff-only", "work/custom-branch")

		// Повтор финализации должен распознать AlreadyMerged даже на ветке с нестандартным именем и merge-коммитом HEAD.
		res, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
			WorktreeDir:   wt,
			ChangeName:    "custom-resume",
			CommitMessage: "feat: must not commit again",
			Merge:         true,
			Cleanup:       true,
			NoSync:        true,
		})
		if err != nil || res.Committed || !res.AlreadyMerged || !res.CleanedUp || !res.BranchDeleted {
			t.Fatalf("expected AlreadyMerged resume on custom-named FF merge-commit branch, got res=%+v err=%v", res, err)
		}
	})
}

func TestStartFeatureWaveFrontmatterAndCrossWorktreeBriefAndAuditMarkers(t *testing.T) {
	repo := initFinishTestRepo(t)
	stateDir := t.TempDir()
	t.Setenv("SDD_HARNESS_STATE_DIR", stateDir)

	resA, err := ctxclient.StartFeature(context.Background(), nil, ctxclient.StartFeatureOptions{
		Repo:       repo,
		Name:       "scope-a",
		Wave:       1,
		OwnedPaths: []string{"internal/api/task_mail.go"},
	})
	if err != nil {
		t.Fatalf("StartFeature scope-a: %v", err)
	}
	propA, err := os.ReadFile(filepath.Join(resA.ChangeDir, "proposal.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(propA), "owned_paths:") || !strings.Contains(string(propA), "internal/api/task_mail.go") {
		t.Fatalf("expected wave frontmatter in scope-a proposal.md, got:\n%s", string(propA))
	}

	resB, err := ctxclient.StartFeature(context.Background(), nil, ctxclient.StartFeatureOptions{
		Repo:       repo,
		Name:       "scope-b",
		Wave:       1,
		OwnedPaths: []string{"internal/api/task_mail.go"},
	})
	if err != nil {
		t.Fatalf("StartFeature scope-b: %v", err)
	}
	if len(resB.OverlapWarnings) == 0 || !strings.Contains(resB.OverlapWarnings[0], "scope-a") {
		t.Fatalf("expected overlap warning against scope-a on start, got %v", resB.OverlapWarnings)
	}

	// Записываем незакрытый маркер аудита и проверяем BuildBrief.
	spool, err := harness.OpenAuditSpool(stateDir, "")
	if err != nil {
		t.Fatalf("OpenAuditSpool: %v", err)
	}
	if err := spool.WritePendingMarker(harness.PendingActionMarker{
		ActionID:     "act-brief-marker",
		SessionID:    "sess-brief",
		WorktreeRoot: repo,
		ActorID:      "dev",
		AgentKind:    "agy",
		Phase:        contracts.PhaseSpec,
		ToolName:     "run_command",
		HookEvent:    "pre_tool",
	}); err != nil {
		t.Fatalf("WritePendingMarker: %v", err)
	}

	brief, err := ctxclient.BuildBrief(context.Background(), nil, repo)
	if err != nil {
		t.Fatalf("BuildBrief: %v", err)
	}
	if brief.WavePlan == nil || len(brief.WavePlan.PathOverlaps) == 0 {
		t.Fatalf("expected cross-worktree WavePlan.PathOverlaps in BriefSummary, got %+v", brief.WavePlan)
	}
	if brief.UnresolvedAuditMarkers == nil || brief.UnresolvedAuditMarkers.Count != 1 {
		t.Fatalf("expected UnresolvedAuditMarkers count=1 in BriefSummary, got %+v", brief.UnresolvedAuditMarkers)
	}
}

func TestFinishChangeMergeSemanticOpenSpec3Way(t *testing.T) {
	repo := initFinishTestRepo(t)
	baseSpecPath := filepath.Join(repo, "openspec", "specs", "tui-cli", "spec.md")
	if err := os.MkdirAll(filepath.Dir(baseSpecPath), 0o755); err != nil {
		t.Fatal(err)
	}
	baseSpec := `# Capability: tui-cli

## Requirements

### Requirement: Base Req
The system SHALL keep base behavior.

#### Scenario: Base works
- **WHEN** invoked
- **THEN** base works

### Requirement: Shared Req
The system SHALL return v1.

#### Scenario: Shared v1
- **WHEN** invoked
- **THEN** returns v1
`
	if err := os.WriteFile(baseSpecPath, []byte(baseSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "openspec/specs/tui-cli/spec.md", "openspec/config.yaml")
	runFinishGit(t, repo, "commit", "-m", "add base tui-cli spec")

	// Создаем три параллельных worktree от одного и того же main.
	wtA := filepath.Join(repo, ".worktrees", "feat-spec-a")
	wtB := filepath.Join(repo, ".worktrees", "feat-spec-b")
	wtC := filepath.Join(repo, ".worktrees", "feat-spec-c")
	runFinishGit(t, repo, "worktree", "add", "-b", "feat/spec-a", wtA, "main")
	runFinishGit(t, repo, "worktree", "add", "-b", "feat/spec-b", wtB, "main")
	runFinishGit(t, repo, "worktree", "add", "-b", "feat/spec-c", wtC, "main")

	writeChange := func(wt, slug, deltaSpec string) {
		chDir := filepath.Join(wt, "openspec", "changes", slug)
		if err := os.MkdirAll(filepath.Join(chDir, "specs", "tui-cli"), 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(chDir, "proposal.md"), []byte("# Proposal: "+slug+"\n\n## Why\nTest\n\n## What Changes\n- Change\n"), 0o644)
		_ = os.WriteFile(filepath.Join(chDir, "design.md"), []byte("# Design: "+slug+"\n\n## Architecture\nTest\n"), 0o644)
		_ = os.WriteFile(filepath.Join(chDir, "tasks.md"), []byte("# Tasks\n\n- [x] Done\n"), 0o644)
		_ = os.WriteFile(filepath.Join(chDir, "specs", "tui-cli", "spec.md"), []byte(deltaSpec), 0o644)
		if err := ctxclient.SaveSessionBinding(wt, harness.SessionBinding{
			SessionID:    "sess-" + slug,
			ActorID:      "dev",
			WorktreeRoot: wt,
			Phase:        contracts.PhaseImplement,
			SpecSlug:     slug,
			SpecApproved: true,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
			t.Fatalf("CleanReviewDiff %s: %v", slug, err)
		}
	}

	deltaA := `# Capability: tui-cli

## ADDED Requirements

### Requirement: Feature A
The system SHALL support Feature A.

#### Scenario: Feature A works
- **WHEN** A runs
- **THEN** A succeeds
`
	deltaB := `# Capability: tui-cli

## ADDED Requirements

### Requirement: Feature B
The system SHALL support Feature B.

#### Scenario: Feature B works
- **WHEN** B runs
- **THEN** B succeeds
`
	deltaC := `# Capability: tui-cli

## MODIFIED Requirements

### Requirement: Shared Req
The system SHALL return conflicting v3.

#### Scenario: Shared v3
- **WHEN** invoked
- **THEN** returns v3
`

	// Ветка A добавляет Feature A и сливается в main первой.
	writeChange(wtA, "spec-a", deltaA)
	if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wtA,
		ChangeName:    "spec-a",
		CommitMessage: "feat: spec-a",
		Merge:         true,
		NoSync:        true,
	}); err != nil {
		t.Fatalf("FinishChange spec-a: %v", err)
	}

	// Ветка B добавляет Feature B (текстовый конфликт в хвосте openspec/specs/tui-cli/spec.md),
	// но семантический 3-way merge в FinishChange --merge должен слить обе ветки чисто!
	writeChange(wtB, "spec-b", deltaB)
	resB, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wtB,
		ChangeName:    "spec-b",
		CommitMessage: "feat: spec-b",
		Merge:         true,
		NoSync:        true,
	})
	if err != nil {
		t.Fatalf("FinishChange spec-b semantic merge failed: %v", err)
	}
	if !resB.Merged {
		t.Fatalf("expected spec-b merged=true, got %+v", resB)
	}

	mergedRaw, err := os.ReadFile(baseSpecPath)
	if err != nil {
		t.Fatal(err)
	}
	mergedText := string(mergedRaw)
	for _, want := range []string{"### Requirement: Base Req", "### Requirement: Feature A", "### Requirement: Feature B"} {
		if !strings.Contains(mergedText, want) {
			t.Fatalf("expected %q in main tui-cli spec after semantic merge:\n%s", want, mergedText)
		}
	}
	if issues := openspec.ValidateSpecMarkdown("openspec/specs/tui-cli/spec.md", mergedText, false); len(issues) != 0 {
		t.Fatalf("merged main spec failed validation: %+v", issues)
	}

	// Теперь изменим Shared Req в main и попробуем слить ветку C, которая по-другому изменила Shared Req.
	mainEdited := strings.ReplaceAll(mergedText, "The system SHALL return v1.", "The system SHALL return main-v2.")
	if err := os.WriteFile(baseSpecPath, []byte(mainEdited), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "openspec/specs/tui-cli/spec.md")
	runFinishGit(t, repo, "commit", "-m", "main edits Shared Req")

	writeChange(wtC, "spec-c", deltaC)
	_, err = ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wtC,
		ChangeName:    "spec-c",
		CommitMessage: "feat: spec-c",
		Merge:         true,
		NoSync:        true,
	})
	if err == nil {
		t.Fatalf("expected fail-closed error on conflicting Shared Req in spec-c")
	}
	if !strings.Contains(err.Error(), "Shared Req") {
		t.Fatalf("expected error to mention conflicting requirement Shared Req, got: %v", err)
	}
	// Основной worktree main должен остаться полностью чистым (не считая untracked .worktrees/) и без MERGE_HEAD.
	dirtyMain, statusErr := ctxclient.GitStatus(context.Background(), repo)
	if statusErr != nil {
		t.Fatalf("GitStatus(main): %v", statusErr)
	}
	for _, d := range dirtyMain {
		if !strings.HasPrefix(d.Path, ".worktrees/") {
			t.Fatalf("expected main worktree clean after failed semantic merge, got dirty entry %+v", d)
		}
	}
	if _, statErr := os.Stat(filepath.Join(repo, ".git", "MERGE_HEAD")); !os.IsNotExist(statErr) {
		t.Fatalf("expected no MERGE_HEAD in main after failed semantic merge")
	}
}

func TestMergeSyncWorktreeLifecycleAndGuards(t *testing.T) {
	repo := initFinishTestRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\nconst Version = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "openspec", "specs", "tui-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	baseSpec := `# Capability: tui-cli

## Requirements

### Requirement: Base Req
The system SHALL keep base behavior.

#### Scenario: Base works
- **WHEN** invoked
- **THEN** base works
`
	if err := os.WriteFile(filepath.Join(repo, "openspec", "specs", "tui-cli", "spec.md"), []byte(baseSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/app.go", "openspec/config.yaml", "openspec/specs/tui-cli/spec.md")
	runFinishGit(t, repo, "commit", "-m", "add app and base spec")

	// 1. Запрет запуска merge-sync в ветке main (включая подкаталог main) без изменения рабочего дерева/индекса.
	if _, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: repo,
	}); err == nil {
		t.Fatalf("expected merge-sync rejected on main branch")
	}
	if _, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: filepath.Join(repo, "internal"),
	}); err == nil {
		t.Fatalf("expected merge-sync rejected in subdirectory of main branch")
	}

	// 2. Создаем worktree feat/demo, заполняем delta spec, переводим в implement, правим internal/app.go и архивируем изменение БЕЗ --merge (phase=spec).
	wt := startFinishFeature(t, repo, "demo")
	specDir := filepath.Join(wt, "openspec", "changes", "demo", "specs", "tui-cli")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(specDir, "spec.md"), []byte(`# Capability: tui-cli

## ADDED Requirements

### Requirement: Demo Feature
The system SHALL support demo feature.

#### Scenario: Demo works
- **WHEN** demo runs
- **THEN** demo succeeds
`), 0o644)
	_ = os.WriteFile(filepath.Join(wt, "openspec", "changes", "demo", "tasks.md"), []byte("# Tasks\n\n- [x] Done\n"), 0o644)
	if _, err := ctxclient.UpdateWorktreePhaseWithSpec(wt, contracts.PhaseImplement, "demo"); err != nil {
		t.Fatalf("phase implement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "internal", "app.go"), []byte("package internal\nconst Version = 2 // feat\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctxclient.CleanReviewDiff(context.Background(), wt, ""); err != nil {
		t.Fatalf("CleanReviewDiff: %v", err)
	}
	if _, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir:   wt,
		ChangeName:    "demo",
		CommitMessage: "feat(demo): update app and spec",
		Merge:         false,
		NoSync:        true,
	}); err != nil {
		t.Fatalf("FinishChange without merge: %v", err)
	}

	// 3. Продвигаем main с конфликтом в internal/app.go И независимым требованием в openspec/specs/tui-cli/spec.md.
	if err := os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\nconst Version = 3 // main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainSpec := baseSpec + `
### Requirement: Main Feature
The system SHALL support main feature.

#### Scenario: Main works
- **WHEN** main runs
- **THEN** main succeeds
`
	if err := os.WriteFile(filepath.Join(repo, "openspec", "specs", "tui-cli", "spec.md"), []byte(mainSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, repo, "add", "internal/app.go", "openspec/specs/tui-cli/spec.md")
	runFinishGit(t, repo, "commit", "-m", "main advances with app conflict and independent spec")

	// 4. Запускаем merge-sync в feat/demo: spec.md авторазрешается семантически, остается только internal/app.go.
	syncRes, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: wt,
	})
	if err != nil {
		t.Fatalf("MergeSyncWorktree start: %v", err)
	}
	if syncRes.Status != "conflicts" || len(syncRes.ConflictFiles) != 1 || syncRes.ConflictFiles[0] != "internal/app.go" {
		t.Fatalf("expected conflicts=[internal/app.go], got %+v", syncRes)
	}
	if len(syncRes.ResolvedSpecs) != 1 || syncRes.ResolvedSpecs[0] != "openspec/specs/tui-cli/spec.md" {
		t.Fatalf("expected openspec/specs/tui-cli/spec.md auto-resolved, got %+v", syncRes)
	}

	// 5. Попытка --continue до удаления маркеров <<<<<<< отклоняется fail-closed.
	if _, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: wt,
		Continue:    true,
	}); err == nil || !strings.Contains(err.Error(), "internal/app.go") {
		t.Fatalf("expected --continue rejected while conflict markers remain, got err=%v", err)
	}

	// 6. --abort чисто откатывает активный merge.
	abortRes, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: wt,
		Abort:       true,
	})
	if err != nil || abortRes.Status != "aborted" {
		t.Fatalf("expected clean abort, got res=%+v err=%v", abortRes, err)
	}

	// 7. Повторяем merge-sync из подкаталога (--dir <wt>/internal), проверяем fail-closed на staged-маркерах, затем исправляем и завершаем --continue.
	syncRes2, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: filepath.Join(wt, "internal"),
	})
	if err != nil || syncRes2.Status != "conflicts" {
		t.Fatalf("expected conflicts on second merge-sync from subdir, got res=%+v err=%v", syncRes2, err)
	}
	// Даже если агент вручную сделал git add на файле с маркерами <<<<<<<, --continue обязан отклонить его.
	runFinishGit(t, wt, "add", "internal/app.go")
	if _, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: filepath.Join(wt, "internal"),
		Continue:    true,
	}); err == nil || !strings.Contains(err.Error(), "internal/app.go") {
		t.Fatalf("expected --continue rejected on staged file with conflict markers, got err=%v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, "internal", "app.go"), []byte("package internal\nconst Version = 4 // resolved\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFinishGit(t, wt, "add", "internal/app.go")
	contRes, err := ctxclient.MergeSyncWorktree(context.Background(), ctxclient.MergeSyncOptions{
		WorktreeDir: filepath.Join(wt, "internal"),
		Continue:    true,
	})
	if err != nil || contRes.Status != "merged" || contRes.CommitSHA == "" {
		t.Fatalf("expected clean --continue merge commit from subdir, got res=%+v err=%v", contRes, err)
	}

	// 8. Теперь повторный FinishChange --merge вливает feat/demo в main без конфликтов!
	finRes, err := ctxclient.FinishChange(context.Background(), nil, ctxclient.FinishChangeOptions{
		WorktreeDir: wt,
		ChangeName:  "demo",
		Merge:       true,
		NoSync:      true,
	})
	if err != nil || !finRes.Merged {
		t.Fatalf("expected FinishChange --merge to succeed after merge-sync, got res=%+v err=%v", finRes, err)
	}
}
