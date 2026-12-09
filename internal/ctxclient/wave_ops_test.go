package ctxclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

func writeWaveProposalChange(t *testing.T, repoDir, slug string, wave int, dependsOn, ownedPaths []string) {
	t.Helper()
	cfgPath := filepath.Join(repoDir, "openspec", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatalf("mkdir openspec: %v", err)
	}
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		if err := os.WriteFile(cfgPath, []byte("schema: spec-driven\n"), 0o644); err != nil {
			t.Fatalf("write config.yaml: %v", err)
		}
	}

	changeDir := filepath.Join(repoDir, "openspec", "changes", slug)
	if err := os.MkdirAll(filepath.Join(changeDir, "specs", slug), 0o755); err != nil {
		t.Fatalf("mkdir change %s: %v", slug, err)
	}

	var fm strings.Builder
	fm.WriteString("---\n")
	fmt.Fprintf(&fm, "wave: %d\n", wave)
	if len(dependsOn) == 0 {
		fm.WriteString("depends_on: []\n")
	} else {
		fm.WriteString("depends_on:\n")
		for _, d := range dependsOn {
			fmt.Fprintf(&fm, "  - %s\n", d)
		}
	}
	if len(ownedPaths) == 0 {
		fm.WriteString("owned_paths: []\n")
	} else {
		fm.WriteString("owned_paths:\n")
		for _, p := range ownedPaths {
			fmt.Fprintf(&fm, "  - %s\n", p)
		}
	}
	fm.WriteString("---\n\n# Proposal: " + slug + "\n\n## Why\n\nWave change " + slug + ".\n")

	design := "# Design: " + slug + "\n\n## Architecture\n\nDetails for " + slug + ".\n"
	tasks := "# Tasks: " + slug + "\n\n- [ ] 1. Implement " + slug + "\n- [ ] 2. Verify " + slug + "\n"
	spec := "# Capability: " + slug + "\n\n## ADDED Requirements\n\n### Requirement: " + slug + "\nThe system SHALL implement " + slug + ".\n\n#### Scenario: Primary\n- **GIVEN** repo\n- **WHEN** run\n- **THEN** ok\n"

	for rel, content := range map[string]string{
		"proposal.md":                           fm.String(),
		"design.md":                             design,
		"tasks.md":                              tasks,
		filepath.Join("specs", slug, "spec.md"): spec,
	} {
		if err := os.WriteFile(filepath.Join(changeDir, rel), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s/%s: %v", slug, rel, err)
		}
	}
}

func TestStartWaveBatchLimitsAndOverlapsAndStatus(t *testing.T) {
	repoDir := initIsolatedGitRepo(t)
	writeWaveProposalChange(t, repoDir, "wave-a", 1, nil, []string{"pkg/a/"})
	writeWaveProposalChange(t, repoDir, "wave-b", 1, nil, []string{"pkg/b/"})
	writeWaveProposalChange(t, repoDir, "wave-overlap", 1, nil, []string{"pkg/a/file.go"})
	writeWaveProposalChange(t, repoDir, "wave-dep", 2, []string{"wave-a"}, []string{"pkg/c/"})

	runIsolatedGit(t, repoDir, "add", "openspec")
	runIsolatedGit(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-m", "add wave plans")

	ctx := context.Background()

	// 1. Превышение лимита concurrency (5 > 4) отклоняется fail-closed.
	if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
		Repo:  repoDir,
		Slugs: []string{"w1", "w2", "w3", "w4", "w5"},
	}); err == nil || !strings.Contains(err.Error(), "максимум 4") {
		t.Fatalf("expected max 4 concurrency error, got %v", err)
	}

	// 2. Пересечение owned_paths между целевыми волнами отклоняется fail-closed.
	if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
		Repo:  repoDir,
		Slugs: []string{"wave-a", "wave-overlap"},
	}); err == nil || !strings.Contains(err.Error(), "owned_paths") {
		t.Fatalf("expected owned_paths overlap error, got %v", err)
	}

	// 3. Невыполненная зависимость depends_on отклоняется fail-closed.
	if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
		Repo:  repoDir,
		Slugs: []string{"wave-dep"},
	}); err == nil || !strings.Contains(err.Error(), "depends_on") {
		t.Fatalf("expected depends_on blocked error, got %v", err)
	}

	// 4. Независимые волны (предустановленные в main + новый slug) успешно поднимаются.
	upRes, err := StartWaveBatch(ctx, nil, WaveUpOptions{
		Repo:  repoDir,
		Slugs: []string{"wave-a", "wave-b", "wave-new"},
	})
	if err != nil {
		t.Fatalf("StartWaveBatch independent waves: %v", err)
	}
	if len(upRes.Waves) != 3 {
		t.Fatalf("expected 3 started waves, got %d", len(upRes.Waves))
	}
	for _, w := range upRes.Waves {
		if _, err := os.Stat(w.WorktreeDir); err != nil {
			t.Fatalf("worktree %s missing: %v", w.WorktreeDir, err)
		}
	}

	// 5. Попытка поднять wave-overlap при уже активном worktree wave-a также отклоняется fail-closed.
	if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
		Repo:  repoDir,
		Slugs: []string{"wave-overlap"},
	}); err == nil || !strings.Contains(err.Error(), "owned_paths") {
		t.Fatalf("expected overlap against active worktree wave-a, got %v", err)
	}

	// 6. Повторный запуск уже существующего worktree без ReuseExisting -> ошибка, с ReuseExisting -> Reused=true.
	if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
		Repo:  repoDir,
		Slugs: []string{"wave-a"},
	}); err == nil {
		t.Fatalf("expected error for existing worktree without ReuseExisting")
	}
	reusedRes, err := StartWaveBatch(ctx, nil, WaveUpOptions{
		Repo:          repoDir,
		Slugs:         []string{"wave-a"},
		ReuseExisting: true,
	})
	if err != nil || len(reusedRes.Waves) != 1 || !reusedRes.Waves[0].Reused {
		t.Fatalf("expected ReuseExisting success, got res=%+v err=%v", reusedRes, err)
	}

	// 7. Проверяем BuildWaveStatus: показывает все волны, worktree, прогресс tasks.md и merge-tree конфликты.
	wtA := upRes.Waves[0].WorktreeDir
	wtB := upRes.Waves[1].WorktreeDir
	if err := os.WriteFile(filepath.Join(wtA, "shared.txt"), []byte("from-a\n"), 0o644); err != nil {
		t.Fatalf("write shared in wtA: %v", err)
	}
	runIsolatedGit(t, wtA, "add", "shared.txt")
	runIsolatedGit(t, wtA, "-c", "commit.gpgsign=false", "commit", "-m", "add shared in a")

	if err := os.WriteFile(filepath.Join(wtB, "shared.txt"), []byte("from-b\n"), 0o644); err != nil {
		t.Fatalf("write shared in wtB: %v", err)
	}
	runIsolatedGit(t, wtB, "add", "shared.txt")
	runIsolatedGit(t, wtB, "-c", "commit.gpgsign=false", "commit", "-m", "add shared in b")

	status, err := BuildWaveStatus(ctx, repoDir)
	if err != nil {
		t.Fatalf("BuildWaveStatus: %v", err)
	}
	bySlug := make(map[string]WaveStatusItem, len(status.Waves))
	for _, item := range status.Waves {
		bySlug[item.Change] = item
	}
	if !bySlug["wave-a"].HasWorktree || bySlug["wave-a"].TotalTasks != 2 {
		t.Fatalf("unexpected wave-a status: %+v", bySlug["wave-a"])
	}
	if len(bySlug["wave-a"].Conflicts) == 0 || bySlug["wave-a"].Conflicts[0].TargetBranch != "feat/wave-b" {
		t.Fatalf("expected merge-tree conflict between feat/wave-a and feat/wave-b, got %+v", bySlug["wave-a"].Conflicts)
	}
	if !bySlug["wave-new"].HasWorktree || bySlug["wave-new"].Branch != "feat/wave-new" {
		t.Fatalf("expected worktree-only wave-new in status, got %+v", bySlug["wave-new"])
	}
}

func TestMergeWaveBatchSequentialAndFailClosed(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")

	repoDir := initIsolatedGitRepo(t)
	ctx := context.Background()

	// Создаем 2 независимые волны через StartWaveBatch.
	upRes, err := StartWaveBatch(ctx, nil, WaveUpOptions{
		Repo:  repoDir,
		Slugs: []string{"alpha", "beta"},
	})
	if err != nil {
		t.Fatalf("StartWaveBatch: %v", err)
	}
	wtAlpha := upRes.Waves[0].WorktreeDir
	wtBeta := upRes.Waves[1].WorktreeDir

	// Переводим обе волны в phase=implement (и затем review) и добавляем независимые файлы.
	if _, err := UpdateWorktreePhaseWithSpec(wtAlpha, contracts.PhaseImplement, "alpha"); err != nil {
		t.Fatalf("phase implement alpha: %v", err)
	}
	if _, err := UpdateWorktreePhase(wtAlpha, contracts.PhaseReview); err != nil {
		t.Fatalf("phase review alpha: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtAlpha, "alpha.txt"), []byte("alpha\n"), 0o644); err != nil {
		t.Fatalf("write alpha.txt: %v", err)
	}

	if _, err := UpdateWorktreePhaseWithSpec(wtBeta, contracts.PhaseImplement, "beta"); err != nil {
		t.Fatalf("phase implement beta: %v", err)
	}
	if _, err := UpdateWorktreePhase(wtBeta, contracts.PhaseReview); err != nil {
		t.Fatalf("phase review beta: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtBeta, "beta.txt"), []byte("beta\n"), 0o644); err != nil {
		t.Fatalf("write beta.txt: %v", err)
	}

	// 1. Fail-closed: без ReviewSnapshot для alpha merge отклоняется.
	failRes, failErr := MergeWaveBatch(ctx, nil, WaveMergeOptions{
		Repo:         repoDir,
		Slugs:        []string{"alpha", "beta"},
		CommitPrefix: "feat",
		NoSync:       true,
	})
	if failErr == nil || !strings.Contains(failErr.Error(), "снимок ревью") {
		t.Fatalf("expected missing review snapshot error, got res=%+v err=%v", failRes, failErr)
	}
	if failRes == nil || failRes.MergedCount != 0 || failRes.FailedSlug != "alpha" {
		t.Fatalf("unexpected partial failure result: %+v", failRes)
	}

	// 2. Фиксируем ReviewSnapshot ТОЛЬКО для alpha, оставляя beta без снимка:
	// alpha сливается, на beta цепочка останавливается fail-closed.
	if _, err := BuildReviewDiffReport(ctx, wtAlpha, ""); err != nil {
		t.Fatalf("BuildReviewDiffReport alpha: %v", err)
	}
	partialRes, partialErr := MergeWaveBatch(ctx, nil, WaveMergeOptions{
		Repo:         repoDir,
		Slugs:        []string{"alpha", "beta"},
		CommitPrefix: "feat",
		Cleanup:      true,
		NoSync:       true,
	})
	if partialErr == nil || partialRes == nil {
		t.Fatalf("expected partial failure on beta, got res=%+v err=%v", partialRes, partialErr)
	}
	if partialRes.MergedCount != 1 || partialRes.FailedSlug != "beta" || len(partialRes.Waves) != 2 {
		t.Fatalf("expected alpha merged and stop at beta, got %+v", partialRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "alpha.txt")); err != nil {
		t.Fatalf("expected alpha.txt merged into main: %v", err)
	}

	// 3. Теперь фиксируем ReviewSnapshot для beta и завершаем слияние.
	if _, err := BuildReviewDiffReport(ctx, wtBeta, ""); err != nil {
		t.Fatalf("BuildReviewDiffReport beta: %v", err)
	}
	okRes, okErr := MergeWaveBatch(ctx, nil, WaveMergeOptions{
		Repo:         repoDir,
		Slugs:        []string{"beta"},
		CommitPrefix: "feat",
		Cleanup:      true,
		NoSync:       true,
	})
	if okErr != nil {
		t.Fatalf("MergeWaveBatch beta: %v", okErr)
	}
	if okRes.MergedCount != 1 || !okRes.Waves[0].Merged || !okRes.Waves[0].CleanedUp {
		t.Fatalf("unexpected beta merge result: %+v", okRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "beta.txt")); err != nil {
		t.Fatalf("expected beta.txt merged into main: %v", err)
	}
}

func TestWaveOpsAdversarialRegressions(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	ctx := context.Background()

	t.Run("unified wave graph detects worktree-only owned_paths overlaps in status and start", func(t *testing.T) {
		repoDir := initIsolatedGitRepo(t)
		writeWaveProposalChange(t, repoDir, "main-wave", 1, nil, []string{"shared/"})
		runIsolatedGit(t, repoDir, "add", "openspec")
		runIsolatedGit(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-m", "add main-wave")

		// Поднимаем новую волну wt-only (не закоммичена в mainRoot) и записываем ей owned_paths: [shared/conflict.go].
		upRes, err := StartWaveBatch(ctx, nil, WaveUpOptions{
			Repo:  repoDir,
			Slugs: []string{"wt-only"},
		})
		if err != nil {
			t.Fatalf("StartWaveBatch wt-only: %v", err)
		}
		wtPath := upRes.Waves[0].WorktreeDir
		writeWaveProposalChange(t, wtPath, "wt-only", 1, nil, []string{"shared/conflict.go"})

		status, err := BuildWaveStatus(ctx, repoDir)
		if err != nil {
			t.Fatalf("BuildWaveStatus: %v", err)
		}
		if len(status.PathOverlaps) != 1 {
			t.Fatalf("expected unified wave graph to detect overlap between main-wave and wt-only, got %+v", status.PathOverlaps)
		}

		// Попытка поднять main-wave при живом wt-only с пересекающимся owned_paths должна быть отклонена fail-closed!
		if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
			Repo:  repoDir,
			Slugs: []string{"main-wave"},
		}); err == nil || !strings.Contains(err.Error(), "owned_paths") {
			t.Fatalf("expected StartWaveBatch to reject overlap with worktree-only wave, got %v", err)
		}
	})

	t.Run("total MaxParallelWaves enforced across active worktrees plus batch", func(t *testing.T) {
		repoDir := initIsolatedGitRepo(t)
		if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
			Repo:  repoDir,
			Slugs: []string{"w1", "w2", "w3"},
		}); err != nil {
			t.Fatalf("StartWaveBatch 3 waves: %v", err)
		}
		// 3 активных + 2 новых = 5 > 4 -> отказ fail-closed.
		if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
			Repo:  repoDir,
			Slugs: []string{"w4", "w5"},
		}); err == nil || !strings.Contains(err.Error(), "максимум 4") {
			t.Fatalf("expected total concurrency limit error (3+2>4), got %v", err)
		}
		// 3 активных + 0 новых (ReuseExisting) -> разрешено.
		reused, err := StartWaveBatch(ctx, nil, WaveUpOptions{
			Repo:          repoDir,
			Slugs:         []string{"w1"},
			ReuseExisting: true,
		})
		if err != nil || len(reused.Waves) != 1 || !reused.Waves[0].Reused {
			t.Fatalf("expected ReuseExisting within limit to succeed, got res=%+v err=%v", reused, err)
		}
		// 3 активных + 1 новая = 4 <= 4 -> разрешено.
		if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
			Repo:  repoDir,
			Slugs: []string{"w4"},
		}); err != nil {
			t.Fatalf("expected 4th wave to succeed, got %v", err)
		}
		// 4 активных + 1 новая = 5 > 4 -> отказ.
		if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
			Repo:  repoDir,
			Slugs: []string{"w5"},
		}); err == nil || !strings.Contains(err.Error(), "максимум 4") {
			t.Fatalf("expected 5th wave rejected, got %v", err)
		}
	})

	t.Run("normalizeWaveSlugs validation and underscore preservation and findWorktreeForWave spec isolation", func(t *testing.T) {
		for _, bad := range []string{"", "   ", "../evil", "a/b", `a\b`, "-flag", "has space", "ctrl\x01x", "archive", "ARCHIVE", "bad!slug"} {
			if _, err := normalizeWaveSlugs([]string{bad}); err == nil {
				t.Fatalf("expected normalizeWaveSlugs to reject %q", bad)
			}
		}
		got, err := normalizeWaveSlugs([]string{"wave_alpha", "Wave-Beta"})
		if err != nil {
			t.Fatalf("normalizeWaveSlugs valid: %v", err)
		}
		if got[0] != "wave_alpha" || got[1] != "wave-beta" {
			t.Fatalf("expected underscore preserved and lowercased, got %v", got)
		}

		// Pass 2 в findWorktreeForWave не должен сопоставлять worktree с другим SpecSlug по имени ветки.
		wts := []WorktreeInfo{
			{
				Path:   "/tmp/wt-other",
				Branch: "feat/target-slug",
				Session: &harness.SessionBinding{
					SpecSlug: "different-slug",
				},
			},
		}
		if found := findWorktreeForWave(wts, "target-slug"); found != nil {
			t.Fatalf("expected findWorktreeForWave to skip worktree bound to different SpecSlug, got %+v", found)
		}
	})

	t.Run("StartWaveBatch validates baseRef, pre-checks existing branch, resolves actor and task-id", func(t *testing.T) {
		repoDir := initIsolatedGitRepo(t)
		writeWaveProposalChange(t, repoDir, "existing_wave", 1, nil, []string{"pkg/ex/"})
		taskUUID := uuid.NewString()
		if err := os.WriteFile(filepath.Join(repoDir, "openspec", "changes", "existing_wave", ".task-id"), []byte(taskUUID+"\n"), 0o644); err != nil {
			t.Fatalf("write .task-id: %v", err)
		}
		runIsolatedGit(t, repoDir, "add", "openspec")
		runIsolatedGit(t, repoDir, "-c", "commit.gpgsign=false", "commit", "-m", "add existing_wave")

		// Некорректный BaseRef отклоняется fail-closed.
		for _, badBase := range []string{"-n", "HEAD..main", "HEAD ", "no-such-ref"} {
			if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
				Repo:    repoDir,
				Slugs:   []string{"fresh-a"},
				BaseRef: badBase,
			}); err == nil {
				t.Fatalf("expected StartWaveBatch to reject invalid BaseRef %q", badBase)
			}
		}

		// Предпроверка существующей ветки feat/pre-exists до создания worktree для первого slug.
		runIsolatedGit(t, repoDir, "branch", "feat/pre-exists")
		if _, err := StartWaveBatch(ctx, nil, WaveUpOptions{
			Repo:  repoDir,
			Slugs: []string{"clean-first", "pre-exists"},
		}); err == nil || !strings.Contains(err.Error(), "feat/pre-exists") {
			t.Fatalf("expected pre-existing branch error, got %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(repoDir, ".worktrees", "feat-clean-first")); !os.IsNotExist(statErr) {
			t.Fatalf("clean-first worktree must NOT be created when pre-exists fails pre-check")
		}

		// startExistingWaveWorktree подтягивает actor через client.Me и существующий .task-id.
		meSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/me" {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(ActorInfo{ID: "alice-real", Name: "Alice"})
				return
			}
			http.NotFound(w, r)
		}))
		defer meSrv.Close()

		cl := New(meSrv.URL, "tok")
		upRes, err := StartWaveBatch(ctx, cl, WaveUpOptions{
			Repo:  repoDir,
			Slugs: []string{"existing_wave"},
			Actor: "dev",
		})
		if err != nil {
			t.Fatalf("StartWaveBatch existing_wave: %v", err)
		}
		if len(upRes.Waves) != 1 || upRes.Waves[0].Slug != "existing_wave" || upRes.Waves[0].TaskID != taskUUID {
			t.Fatalf("unexpected existing_wave item: %+v", upRes.Waves)
		}
		sess, err := LoadSessionBinding(upRes.Waves[0].WorktreeDir)
		if err != nil {
			t.Fatalf("LoadSessionBinding: %v", err)
		}
		if sess.ActorID != "alice-real" || sess.TaskID != taskUUID || sess.SpecSlug != "existing_wave" {
			t.Fatalf("unexpected session binding: %+v", sess)
		}
	})

	t.Run("MergeWaveBatch topological ordering, unsatisfied depends_on, cycle, whitespace snapshot and missing commit-prefix", func(t *testing.T) {
		repoDir := initIsolatedGitRepo(t)
		upRes, err := StartWaveBatch(ctx, nil, WaveUpOptions{
			Repo:  repoDir,
			Slugs: []string{"parent", "child"},
		})
		if err != nil {
			t.Fatalf("StartWaveBatch parent child: %v", err)
		}
		wtParent := upRes.Waves[0].WorktreeDir
		wtChild := upRes.Waves[1].WorktreeDir

		// Задаем child -> depends_on: [parent] (wave: 2) и parent (wave: 1).
		writeWaveProposalChange(t, wtParent, "parent", 1, nil, []string{"parent.txt"})
		writeWaveProposalChange(t, wtChild, "child", 2, []string{"parent"}, []string{"child.txt"})

		// Whitespace-only SnapshotSHA отклоняется fail-closed.
		if _, err := MergeWaveBatch(ctx, nil, WaveMergeOptions{
			Repo:         repoDir,
			Slugs:        []string{"parent"},
			CommitPrefix: "feat",
			SnapshotSHA:  "   ",
			NoSync:       true,
		}); err == nil {
			t.Fatalf("expected whitespace-only SnapshotSHA rejected")
		}

		// Попытка слить только child (чей parent не в архиве main и не в пакете) отклоняется fail-closed.
		if _, err := MergeWaveBatch(ctx, nil, WaveMergeOptions{
			Repo:         repoDir,
			Slugs:        []string{"child"},
			CommitPrefix: "feat",
			NoSync:       true,
		}); err == nil || !strings.Contains(err.Error(), "depends_on") {
			t.Fatalf("expected unsatisfied depends_on error for child alone, got %v", err)
		}

		// Отсутствие --commit-prefix при незакоммиченных изменениях выдает понятную ошибку про --commit-prefix.
		if _, err := MergeWaveBatch(ctx, nil, WaveMergeOptions{
			Repo:   repoDir,
			Slugs:  []string{"parent"},
			NoSync: true,
		}); err == nil || !strings.Contains(err.Error(), "--commit-prefix") {
			t.Fatalf("expected clear --commit-prefix error, got %v", err)
		}

		// Цикл depends_on в пакете слияния отклоняется fail-closed.
		writeWaveProposalChange(t, wtParent, "parent", 1, []string{"child"}, []string{"parent.txt"})
		if _, err := MergeWaveBatch(ctx, nil, WaveMergeOptions{
			Repo:         repoDir,
			Slugs:        []string{"child", "parent"},
			CommitPrefix: "feat",
			NoSync:       true,
		}); err == nil || !strings.Contains(err.Error(), "цикл") {
			t.Fatalf("expected cycle error in MergeWaveBatch, got %v", err)
		}

		// Возвращаем ацикличный граф: child depends_on [parent].
		writeWaveProposalChange(t, wtParent, "parent", 1, nil, []string{"parent.txt"})

		// Готовим оба worktree к слиянию и передаем в обратном CLI-порядке ["child", "parent"]:
		// MergeWaveBatch обязан слить parent ПЕРВЫМ, а child ВТОРЫМ!
		for _, pair := range []struct {
			wt, slug, file string
		}{
			{wtParent, "parent", "parent.txt"},
			{wtChild, "child", "child.txt"},
		} {
			if _, err := UpdateWorktreePhaseWithSpec(pair.wt, contracts.PhaseImplement, pair.slug); err != nil {
				t.Fatalf("phase implement %s: %v", pair.slug, err)
			}
			if _, err := UpdateWorktreePhase(pair.wt, contracts.PhaseReview); err != nil {
				t.Fatalf("phase review %s: %v", pair.slug, err)
			}
			if err := os.WriteFile(filepath.Join(pair.wt, pair.file), []byte(pair.slug+"\n"), 0o644); err != nil {
				t.Fatalf("write %s: %v", pair.file, err)
			}
			if _, err := BuildReviewDiffReport(ctx, pair.wt, ""); err != nil {
				t.Fatalf("BuildReviewDiffReport %s: %v", pair.slug, err)
			}
		}

		mergeRes, err := MergeWaveBatch(ctx, nil, WaveMergeOptions{
			Repo:         repoDir,
			Slugs:        []string{"child", "parent"},
			CommitPrefix: "feat",
			Cleanup:      true,
			NoSync:       true,
		})
		if err != nil {
			t.Fatalf("MergeWaveBatch topological order failed: %v", err)
		}
		if mergeRes.MergedCount != 2 || len(mergeRes.Waves) != 2 {
			t.Fatalf("expected 2 merged waves, got %+v", mergeRes)
		}
		if mergeRes.Waves[0].Slug != "parent" || mergeRes.Waves[1].Slug != "child" {
			t.Fatalf("expected topological merge order [parent, child], got [%s, %s]", mergeRes.Waves[0].Slug, mergeRes.Waves[1].Slug)
		}
	})

	t.Run("BuildWavePlan and BuildWaveStatus fail closed on nonexistent or non-git dirs and work from subdirs", func(t *testing.T) {
		nonExistent := filepath.Join(t.TempDir(), "does-not-exist")
		if _, err := BuildWaveStatus(ctx, nonExistent); err == nil {
			t.Fatalf("expected BuildWaveStatus error for nonexistent dir")
		}
		if _, err := BuildWavePlan(ctx, nonExistent); err == nil {
			t.Fatalf("expected BuildWavePlan error for nonexistent dir")
		}

		nonGit := t.TempDir()
		if _, err := BuildWaveStatus(ctx, nonGit); err == nil {
			t.Fatalf("expected BuildWaveStatus error for non-git dir")
		}
		if _, err := BuildWavePlan(ctx, nonGit); err == nil {
			t.Fatalf("expected BuildWavePlan error for non-git dir")
		}

		repoDir := initIsolatedGitRepo(t)
		writeWaveProposalChange(t, repoDir, "sub-wave", 1, nil, []string{"pkg/sub/"})
		subDir := filepath.Join(repoDir, "nested", "dir")
		if err := os.MkdirAll(subDir, 0o755); err != nil {
			t.Fatalf("mkdir subdir: %v", err)
		}
		plan, err := BuildWavePlan(ctx, subDir)
		if err != nil {
			t.Fatalf("BuildWavePlan from subdir: %v", err)
		}
		if len(plan.Waves) != 1 || plan.Waves[0].Change != "sub-wave" {
			t.Fatalf("expected sub-wave discovered from subdir, got %+v", plan.Waves)
		}
	})
}
