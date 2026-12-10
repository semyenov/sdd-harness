package ctxclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func TestFinishChangeMergePostsL0StatusNotesWithUniqueIdemKeysAndFailOpen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		if _, stderr, err := runGit(ctx, dir, args...); err != nil {
			t.Fatalf("git %v in %s: %v (%s)", args, dir, err, stderr)
		}
	}

	run(repo, "init", "-b", "main")
	run(repo, "config", "user.name", "Test")
	run(repo, "config", "user.email", "test@example.com")
	run(repo, "config", "commit.gpgsign", "false")
	run(repo, "config", "tag.gpgsign", "false")
	_ = os.WriteFile(filepath.Join(repo, "shared.go"), []byte("package demo\nconst V = 1\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(repo, "openspec", "specs", "demo"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, "openspec", "config.yaml"), []byte("schema: spec-driven\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "openspec", "specs", "demo", "spec.md"), []byte("## Requirements\n\n### Requirement: Demo\nBase.\n\n#### Scenario: Base\n- GIVEN base\n- WHEN run\n- THEN ok\n"), 0o644)
	run(repo, "add", ".")
	run(repo, "commit", "-m", "init")

	wtA := filepath.Join(repo, ".worktrees", "feat-wave-a")
	longPrefix := "feat/" + strings.Repeat("long-branch-prefix-", 6)
	wtB := filepath.Join(repo, ".worktrees", "feat-sib-b")
	wtC := filepath.Join(repo, ".worktrees", "feat-sib-c")
	run(repo, "worktree", "add", "-b", "feat/wave-a", wtA, "main")
	run(repo, "worktree", "add", "-b", longPrefix+"sib-b", wtB, "main")
	run(repo, "worktree", "add", "-b", longPrefix+"sib-c", wtC, "main")

	// Готовим валидный OpenSpec в wtA, правим shared.go и сохраняем session.json.
	changeDir := filepath.Join(wtA, "openspec", "changes", "wave-a")
	_ = os.MkdirAll(filepath.Join(changeDir, "specs", "demo"), 0o755)
	_ = os.WriteFile(filepath.Join(changeDir, "proposal.md"), []byte("# Proposal\nWave A\n"), 0o644)
	_ = os.WriteFile(filepath.Join(changeDir, "design.md"), []byte("# Design\nWave A\n"), 0o644)
	_ = os.WriteFile(filepath.Join(changeDir, "tasks.md"), []byte("# Tasks\n- [x] 1. Done\n"), 0o644)
	_ = os.WriteFile(filepath.Join(changeDir, "specs", "demo", "spec.md"), []byte("## ADDED Requirements\n\n### Requirement: Wave A\nMUST work.\n\n#### Scenario: Wave A\n- GIVEN a\n- WHEN b\n- THEN c\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wtA, "shared.go"), []byte("package demo\nconst V = 2\n"), 0o644)
	_, specSHA, _ := openspec.ChangeSpecBundle(wtA, "wave-a")
	if err := SaveSessionBinding(wtA, harness.SessionBinding{
		SessionID:    "sess-a",
		ActorID:      "dev-1",
		WorktreeRoot: wtA,
		Phase:        contracts.PhaseReview,
		SpecSlug:     "wave-a",
		SpecSHA256:   specSHA,
		SpecApproved: true,
	}); err != nil {
		t.Fatal(err)
	}

	// Два соседа с длинными ветками (>110 chars) и привязанными TaskID, причем wtB конфликтует по shared.go.
	sibTaskB := uuid.NewString()
	sibTaskC := uuid.NewString()
	_ = SaveSessionBinding(wtB, harness.SessionBinding{SessionID: "sess-b", ActorID: "dev-2", WorktreeRoot: wtB, Phase: contracts.PhaseImplement, TaskID: sibTaskB})
	_ = SaveSessionBinding(wtC, harness.SessionBinding{SessionID: "sess-c", ActorID: "dev-3", WorktreeRoot: wtC, Phase: contracts.PhaseImplement, TaskID: sibTaskC})

	_ = os.WriteFile(filepath.Join(wtB, "shared.go"), []byte("package demo\nconst V = 3\n"), 0o644)
	run(wtB, "add", "shared.go")
	run(wtB, "commit", "-m", "wave b change")

	_ = os.WriteFile(filepath.Join(wtC, "isolated.go"), []byte("package demo\n"), 0o644)
	run(wtC, "add", "isolated.go")
	run(wtC, "commit", "-m", "wave c change")

	// Снимаем snapshot для FinishChange.
	snapRes, err := RecordReviewSnapshot(ctx, wtA)
	if err != nil {
		t.Fatalf("RecordReviewSnapshot: %v", err)
	}

	var mu sync.Mutex
	postedByPath := make(map[string]map[string]any)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/messages") {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			postedByPath[r.URL.Path] = body
			mu.Unlock()
			_, _ = w.Write([]byte(`{"message":{"id":"m1","kind":"status_note"}}`))
			return
		}
		// Имитируем 500 на прочих путях, чтобы убедиться, что рассылка не ломает merge (fail-open).
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := &Client{BaseURL: srv.URL, Token: "tok", HTTP: srv.Client()}
	res, err := FinishChange(ctx, client, FinishChangeOptions{
		WorktreeDir:   wtA,
		ChangeName:    "wave-a",
		SnapshotSHA:   snapRes.SnapshotSHA256,
		CommitMessage: "feat: wave a",
		Merge:         true,
		NoSync:        true,
		Cleanup:       false,
	})
	if err != nil || !res.Merged {
		t.Fatalf("FinishChange end-to-end failed: res=%+v err=%v", res, err)
	}

	mu.Lock()
	defer mu.Unlock()
	bodyB, okB := postedByPath["/api/v1/tasks/"+sibTaskB+"/messages"]
	bodyC, okC := postedByPath["/api/v1/tasks/"+sibTaskC+"/messages"]
	if !okB || !okC {
		t.Fatalf("expected status_note posted to both siblings, got paths: %+v", postedByPath)
	}
	if bodyB["kind"] != store.TaskMessageKindStatusNote || bodyC["kind"] != store.TaskMessageKindStatusNote {
		t.Fatalf("expected kind=status_note, got B=%+v C=%+v", bodyB, bodyC)
	}
	if bodyB["idempotency_key"] == bodyC["idempotency_key"] {
		t.Fatalf("idempotency_key collision on long branch names: %v", bodyB["idempotency_key"])
	}
	if mdB, _ := bodyB["body_markdown"].(string); !strings.Contains(mdB, "feat/wave-a") || !strings.Contains(mdB, "shared.go") {
		t.Fatalf("expected conflict on shared.go in sibling B status_note, got:\n%s", mdB)
	}
}
