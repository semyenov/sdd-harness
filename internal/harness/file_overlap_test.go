package harness_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func initOverlapGitRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	t.Setenv("GIT_AUTHOR_NAME", "Tester")
	t.Setenv("GIT_AUTHOR_EMAIL", "tester@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Tester")
	t.Setenv("GIT_COMMITTER_EMAIL", "tester@example.com")

	repo := t.TempDir()
	runOverlapGit(t, repo, "init", "-b", "main")
	if err := os.MkdirAll(filepath.Join(repo, "internal", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "api", "inbox_page.go"), []byte("package api\n// initial\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "api", "team_page.go"), []byte("package api\n// team\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runOverlapGit(t, repo, "add", ".")
	runOverlapGit(t, repo, "commit", "-m", "chore: init")
	return repo
}

func runOverlapGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
}

func addOverlapWorktree(t *testing.T, repo, dirName, branch, slug, taskID, owner, convID string) string {
	t.Helper()
	wt := filepath.Join(repo, ".worktrees", dirName)
	if err := os.MkdirAll(filepath.Dir(wt), 0o755); err != nil {
		t.Fatal(err)
	}
	runOverlapGit(t, repo, "worktree", "add", "-b", branch, wt, "main")
	if resolved, err := filepath.EvalSymlinks(wt); err == nil {
		wt = resolved
	}
	if err := os.MkdirAll(filepath.Join(wt, ".ctx"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(harness.SessionBinding{
		SessionID:              "sdd-" + slug,
		ActorID:                "dev-1",
		RepoName:               "demo",
		WorktreeRoot:           wt,
		Branch:                 branch,
		TaskID:                 taskID,
		Phase:                  contracts.PhaseImplement,
		SpecSlug:               slug,
		SpecSHA256:             "abc123",
		SpecApproved:           true,
		AgentConversationOwner: owner,
		AgentConversationID:    convID,
	})
	if err := os.WriteFile(filepath.Join(wt, ".ctx", "session.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return wt
}

func TestFileOverlapConflictBlocksParallelEditWithPeerMailHintAndNoHostPath(t *testing.T) {
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	repo := initOverlapGitRepo(t)
	const peerTaskA = "11111111-2222-3333-4444-555555555555"
	const peerTaskB = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	wtA := addOverlapWorktree(t, repo, "feat-a", "feat/a", "a", peerTaskA, "agy", "sess-a")
	wtB := addOverlapWorktree(t, repo, "feat-b", "feat/b", "b", peerTaskB, "codex", "sess-b")

	// Регистрируем обе сессии и эмулируем запись internal/api/inbox_page.go в feat-a (PostToolUse).
	inboxA := filepath.Join(wtA, "internal", "api", "inbox_page.go")
	if err := os.WriteFile(inboxA, []byte("package api\n// edited by A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	postA := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPostTool,
		SessionID: "sess-a",
		CWD:       wtA,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": "internal/api/inbox_page.go"},
	})
	if postA.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected PostToolUse in feat-a allowed, got %+v", postA)
	}

	// 1. Попытка feat-b отредактировать internal/api/inbox_page.go -> DecisionDeny (status="file_overlap_conflict")
	// с логическим ключом feat/a, task_id соседа и командой ctx agent mail send, но БЕЗ путей ФС хоста.
	denyB := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtB,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": "internal/api/inbox_page.go"},
	})
	if denyB.Decision != hookwire.DecisionDeny || denyB.Status != "file_overlap_conflict" {
		t.Fatalf("expected file_overlap_conflict deny, got %+v", denyB)
	}
	for _, want := range []string{
		"feat/a",
		peerTaskA,
		"ctx agent mail send --task-id " + peerTaskA + " --kind consult",
		"ctx agent merge-sync",
	} {
		if !strings.Contains(denyB.Reason, want) {
			t.Fatalf("expected %q in reason, got %q", want, denyB.Reason)
		}
	}
	for _, forbidden := range []string{repo, wtA, wtB, ".worktrees"} {
		if strings.Contains(denyB.Reason, forbidden) {
			t.Fatalf("reason must not leak host path %q, got %q", forbidden, denyB.Reason)
		}
	}

	// 2. Чтение этого же файла в feat-b не блокируется.
	readB := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtB,
		ToolName:  "read_file",
		ToolArgs:  map[string]any{"path": "internal/api/inbox_page.go"},
	})
	if readB.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected read_file allowed, got %+v", readB)
	}

	// 3. Непересекающийся файл internal/api/team_page.go в feat-b разрешается.
	allowTeam := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtB,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": "internal/api/team_page.go"},
	})
	if allowTeam.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected non-overlapping team_page.go allowed, got %+v", allowTeam)
	}

	// 4. Изолированный путь openspec/changes/b/tasks.md разрешается даже при одноименной записи в feat-a.
	if err := os.MkdirAll(filepath.Join(wtA, "openspec", "changes", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtA, "openspec", "changes", "b", "tasks.md"), []byte("- [ ] 1.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPostTool,
		SessionID: "sess-a",
		CWD:       wtA,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": "openspec/changes/b/tasks.md"},
	})
	allowSpec := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtB,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": "openspec/changes/b/tasks.md"},
	})
	if allowSpec.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected isolated openspec/changes path allowed, got %+v", allowSpec)
	}

	// 5. Одноименный файл в другом репозитории не создает ложной блокировки.
	otherRepo := initOverlapGitRepo(t)
	wtOther := addOverlapWorktree(t, otherRepo, "feat-other", "feat/other", "other", "", string(hookwire.AgentPiGo), "sess-other")
	allowOtherRepo := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentPiGo,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-other",
		CWD:       wtOther,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": "internal/api/inbox_page.go"},
	})
	if allowOtherRepo.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected different repo allowed, got %+v", allowOtherRepo)
	}
}

func TestFileOverlapClearedAfterWorktreeRemovalAndShownInGuidance(t *testing.T) {
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	repo := initOverlapGitRepo(t)
	const peerTaskA = "22222222-3333-4444-5555-666666666666"
	wtA := addOverlapWorktree(t, repo, "feat-a", "feat/a", "a", peerTaskA, "agy", "sess-a")
	wtB := addOverlapWorktree(t, repo, "feat-b", "feat/b", "b", "", "codex", "sess-b")

	// Инициализируем только сессию feat-b в памяти; правка в feat-a лежит на диске и должна быть обнаружена RefreshTouchedFiles.
	_ = eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventSessionStart,
		SessionID: "sess-b",
		CWD:       wtB,
	})
	if err := os.WriteFile(filepath.Join(wtA, "internal", "api", "inbox_page.go"), []byte("package api\n// dirty in A\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	eng.RefreshTouchedFiles(context.Background())

	// SessionStart в feat-b должен показывать task_id и затронутый файл соседа feat-a в Linked worktrees/tasks.
	startB := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventSessionStart,
		SessionID: "sess-b",
		CWD:       wtB,
	})
	for _, want := range []string{"Linked worktrees/tasks:", "feat/a", "task=" + peerTaskA, "files=internal/api/inbox_page.go"} {
		if !strings.Contains(startB.InjectContext, want) {
			t.Fatalf("expected %q in SessionStart guidance, got:\n%s", want, startB.InjectContext)
		}
	}

	denyBefore := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtB,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": "internal/api/inbox_page.go"},
	})
	if denyBefore.Decision != hookwire.DecisionDeny || denyBefore.Status != "file_overlap_conflict" {
		t.Fatalf("expected file_overlap_conflict after RefreshTouchedFiles, got %+v", denyBefore)
	}
	if !strings.Contains(denyBefore.Reason, "ctx agent mail send --task-id "+peerTaskA) {
		t.Fatalf("expected disk-discovered peer task_id in reason, got %q", denyBefore.Reason)
	}

	// Сначала очищаем изменения в feat-a (git checkout --) -> после RefreshTouchedFiles блокировка снимается.
	runOverlapGit(t, wtA, "checkout", "--", "internal/api/inbox_page.go")
	eng.RefreshTouchedFiles(context.Background())

	allowAfterClean := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtB,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": "internal/api/inbox_page.go"},
	})
	if allowAfterClean.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow after cleaning feat-a, got %+v", allowAfterClean)
	}

	// Снова правим и коммитим в feat-a, затем удаляем worktree feat-a -> после RefreshTouchedFiles блокировка также снимается.
	if err := os.WriteFile(filepath.Join(wtA, "internal", "api", "inbox_page.go"), []byte("package api\n// committed in A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runOverlapGit(t, wtA, "add", "internal/api/inbox_page.go")
	runOverlapGit(t, wtA, "commit", "-m", "feat: edit inbox")
	eng.RefreshTouchedFiles(context.Background())

	denyCommitted := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtB,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": "internal/api/inbox_page.go"},
	})
	if denyCommitted.Decision != hookwire.DecisionDeny || denyCommitted.Status != "file_overlap_conflict" {
		t.Fatalf("expected file_overlap_conflict for committed change in feat-a, got %+v", denyCommitted)
	}

	runOverlapGit(t, repo, "worktree", "remove", "--force", wtA)
	eng.RefreshTouchedFiles(context.Background())

	allowAfterRemove := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtB,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": "internal/api/inbox_page.go"},
	})
	if allowAfterRemove.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow after removing feat-a, got %+v", allowAfterRemove)
	}
}

func TestCheckFileOverlapConflictApplyPatchMultiFile(t *testing.T) {
	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	repo := initOverlapGitRepo(t)
	const peerTaskA = "11111111-2222-3333-4444-555555555555"
	const peerTaskB = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	wtA := addOverlapWorktree(t, repo, "feat-a", "feat/a", "a", peerTaskA, "agy", "sess-a")
	wtB := addOverlapWorktree(t, repo, "feat-b", "feat/b", "b", peerTaskB, "codex", "sess-b")

	inboxA := filepath.Join(wtA, "internal", "api", "inbox_page.go")
	if err := os.WriteFile(inboxA, []byte("package api\n// edited by A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	postA := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPostTool,
		SessionID: "sess-a",
		CWD:       wtA,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"path": "internal/api/inbox_page.go"},
	})
	if postA.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected PostToolUse in feat-a allowed, got %+v", postA)
	}

	// Multi-file apply_patch touching non-conflicting team_page.go AND conflicting inbox_page.go must be denied.
	denyPatch := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtB,
		ToolName:  "apply_patch",
		ToolArgs: map[string]any{
			"input": "*** Begin Patch\n*** Update File: internal/api/team_page.go\n@@\n+ok\n*** Update File: internal/api/inbox_page.go\n@@\n+conflict\n*** End Patch\n",
		},
	})
	if denyPatch.Decision != hookwire.DecisionDeny || denyPatch.Status != "file_overlap_conflict" {
		t.Fatalf("expected file_overlap_conflict deny for apply_patch, got %+v", denyPatch)
	}
	if !strings.Contains(denyPatch.Reason, "feat/a") || !strings.Contains(denyPatch.Reason, peerTaskA) {
		t.Fatalf("expected peer metadata in reason, got %q", denyPatch.Reason)
	}
	for _, forbidden := range []string{repo, wtA, wtB, ".worktrees"} {
		if strings.Contains(denyPatch.Reason, forbidden) {
			t.Fatalf("reason must not leak host path %q, got %q", forbidden, denyPatch.Reason)
		}
	}

	// Slice paths argument touching conflicting file must also be denied.
	denySlice := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtB,
		ToolName:  "edit_file",
		ToolArgs:  map[string]any{"paths": []any{"internal/api/team_page.go", "internal/api/inbox_page.go"}},
	})
	if denySlice.Decision != hookwire.DecisionDeny || denySlice.Status != "file_overlap_conflict" {
		t.Fatalf("expected file_overlap_conflict deny for slice paths, got %+v", denySlice)
	}

	// apply_patch touching only non-conflicting team_page.go is allowed.
	allowPatch := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentCodex,
		Event:     hookwire.EventPreTool,
		SessionID: "sess-b",
		CWD:       wtB,
		ToolName:  "apply_patch",
		ToolArgs: map[string]any{
			"input": "*** Begin Patch\n*** Update File: internal/api/team_page.go\n@@\n+ok\n*** End Patch\n",
		},
	})
	if allowPatch.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected non-overlapping apply_patch allowed, got %+v", allowPatch)
	}
}
