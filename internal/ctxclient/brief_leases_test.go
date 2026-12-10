package ctxclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestGitMergeTreeAndBriefPairwiseConflictRadarAndLeases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := t.TempDir()

	run := func(dir string, args ...string) {
		t.Helper()
		if _, stderr, err := runGit(ctx, dir, args...); err != nil {
			t.Fatalf("git %v in %s failed: %v (%s)", args, dir, err, stderr)
		}
	}

	run(repo, "init", "-b", "main")
	run(repo, "config", "user.name", "Test")
	run(repo, "config", "user.email", "test@example.com")
	run(repo, "config", "commit.gpgsign", "false")
	run(repo, "config", "tag.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repo, "shared.go"), []byte("package demo\nconst V = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "документ с пробелом.md"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(repo, "add", "shared.go", "документ с пробелом.md")
	run(repo, "commit", "-m", "init")

	wtA := filepath.Join(repo, ".worktrees", "feat-wave-a")
	wtB := filepath.Join(repo, ".worktrees", "feat-wave-b")
	wtClean := filepath.Join(repo, ".worktrees", "feat-clean")
	run(repo, "worktree", "add", "-b", "feat/wave-a", wtA, "main")
	run(repo, "worktree", "add", "-b", "feat/wave-b", wtB, "main")
	run(repo, "worktree", "add", "-b", "feat/clean", wtClean, "main")

	// Продвигаем main по shared.go (конфликт против main для wave-a и wave-b).
	_ = os.WriteFile(filepath.Join(repo, "shared.go"), []byte("package demo\nconst V = 100\n"), 0o644)
	run(repo, "add", "shared.go")
	run(repo, "commit", "-m", "main change")

	_ = os.WriteFile(filepath.Join(wtA, "shared.go"), []byte("package demo\nconst V = 2\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wtA, "документ с пробелом.md"), []byte("v2-a\n"), 0o644)
	run(wtA, "add", "shared.go", "документ с пробелом.md")
	run(wtA, "commit", "-m", "wave a change")

	_ = os.WriteFile(filepath.Join(wtB, "shared.go"), []byte("package demo\nconst V = 3\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wtB, "документ с пробелом.md"), []byte("v2-b\n"), 0o644)
	run(wtB, "add", "shared.go", "документ с пробелом.md")
	run(wtB, "commit", "-m", "wave b change")

	_ = os.WriteFile(filepath.Join(wtClean, "isolated.txt"), []byte("clean\n"), 0o644)
	run(wtClean, "add", "isolated.txt")
	run(wtClean, "commit", "-m", "clean change")

	// 1. Чистые ветки -> Clean: true.
	cleanRes, err := GitMergeTreeCheckRefs(ctx, repo, "main", "feat/clean")
	if err != nil || !cleanRes.Clean || len(cleanRes.ConflictFiles) != 0 {
		t.Fatalf("expected clean merge-tree for feat/clean, got res=%+v err=%v", cleanRes, err)
	}

	// 2. Конфликт между параллельными ветками включает и ASCII, и Unicode+пробел (парсинг -z без C-квотинга).
	res, err := GitMergeTreeCheckRefs(ctx, repo, "feat/wave-a", "feat/wave-b")
	if err != nil {
		t.Fatalf("GitMergeTreeCheckRefs: %v", err)
	}
	if res.Clean {
		t.Fatalf("expected conflict between feat/wave-a and feat/wave-b")
	}
	if !slices.Contains(res.ConflictFiles, "shared.go") || !slices.Contains(res.ConflictFiles, "документ с пробелом.md") {
		t.Fatalf("expected both shared.go and Unicode path in ConflictFiles, got %v", res.ConflictFiles)
	}

	// 3. Мок control-plane отдает health и активный lease; BuildBrief находит конфликты против main и feat/wave-b.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "postgres_ok": true, "openviking_ok": true})
		case "/api/v1/proposals":
			_, _ = w.Write([]byte(`{"proposals":[]}`))
		case "/api/v1/inbox":
			_, _ = w.Write([]byte(`{"items":[]}`))
		case "/api/v1/leases":
			_, _ = w.Write([]byte(`{"leases":[{"worktree_key":"demo/feat/wave-b","actor_id":"dev-2","agent_kind":"codex","session_id":"sess-b","phase":"implement","state":"working"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := &Client{BaseURL: srv.URL, Token: "tok", HTTP: srv.Client()}
	brief, err := BuildBrief(ctx, client, wtA)
	if err != nil {
		t.Fatalf("BuildBrief: %v", err)
	}
	var sawMain, sawSibling bool
	for _, c := range brief.Conflicts {
		if c.TargetBranch == "main" && slices.Contains(c.Files, "shared.go") {
			sawMain = true
		}
		if c.TargetBranch == "feat/wave-b" && slices.Contains(c.Files, "shared.go") {
			sawSibling = true
		}
	}
	if !sawMain || !sawSibling {
		t.Fatalf("expected conflicts with both main and feat/wave-b, got %+v", brief.Conflicts)
	}
	if len(brief.ActiveLeases) != 1 || brief.ActiveLeases[0].WorktreeKey != "demo/feat/wave-b" {
		t.Fatalf("expected active lease from control-plane, got %+v", brief.ActiveLeases)
	}

	// 4. Offline BuildBrief (client == nil) работает без ошибок (fail-open).
	offlineBrief, err := BuildBrief(ctx, nil, wtA)
	if err != nil || len(offlineBrief.Conflicts) == 0 {
		t.Fatalf("expected offline BuildBrief to succeed with local conflicts, got brief=%+v err=%v", offlineBrief, err)
	}

	// 5. Detached HEAD нормализуется в DETACHED и не генерирует фиктивный TargetBranch="HEAD".
	run(wtClean, "checkout", "--detach", "HEAD")
	detBrief, err := BuildBrief(ctx, nil, wtClean)
	if err != nil {
		t.Fatalf("detached BuildBrief: %v", err)
	}
	if detBrief.Branch != "DETACHED" {
		t.Fatalf("expected Branch=DETACHED, got %q", detBrief.Branch)
	}
	for _, wt := range detBrief.LinkedWorktrees {
		for _, cf := range wt.Conflicts {
			if cf.TargetBranch == "HEAD" || cf.TargetBranch == "DETACHED" {
				t.Fatalf("unexpected bogus conflict target %q on detached HEAD", cf.TargetBranch)
			}
		}
	}
}
