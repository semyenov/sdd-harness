package ctxclient_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func runGitOpQueueTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func initOpQueueTestRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("CTX_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	repo := t.TempDir()
	runGitOpQueueTest(t, repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".worktrees/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitOpQueueTest(t, repo, "add", ".gitignore", "README.md")
	runGitOpQueueTest(t, repo, "commit", "-m", "init")
	return repo
}

func TestOperatorQueueSharedAcrossWorktreesAtomicAndDedup(t *testing.T) {
	ctx := context.Background()
	repo := initOpQueueTestRepo(t)
	wtDir := filepath.Join(repo, ".worktrees", "feat-demo")
	if err := os.MkdirAll(filepath.Dir(wtDir), 0o755); err != nil {
		t.Fatal(err)
	}
	runGitOpQueueTest(t, repo, "worktree", "add", "-b", "feat/demo", wtDir, "HEAD")

	// Enqueue from linked worktree twice with same canonical target -> deduplicates.
	first, err := ctxclient.EnqueueOperatorAction(ctx, wtDir, ctxclient.OperatorAction{
		Kind:      ctxclient.OpKindRebuild,
		Reason:    "Пересобрать локальный CLI",
		Targets:   []string{"install-local"},
		CreatedBy: "agy",
	})
	if err != nil {
		t.Fatalf("first EnqueueOperatorAction: %v", err)
	}
	if first.ID == "" {
		t.Fatalf("expected non-empty action ID")
	}

	second, err := ctxclient.EnqueueOperatorAction(ctx, wtDir, ctxclient.OperatorAction{
		Kind:      ctxclient.OpKindRebuild,
		Reason:    "Обновленная причина пересборки CLI",
		Targets:   []string{"install-local"},
		CreatedBy: "agy",
	})
	if err != nil {
		t.Fatalf("second EnqueueOperatorAction: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("expected deduplicated action ID %q, got %q", first.ID, second.ID)
	}

	// Load from main repository root sees the same single entry.
	q, err := ctxclient.LoadOperatorQueue(ctx, repo)
	if err != nil {
		t.Fatalf("LoadOperatorQueue(repo): %v", err)
	}
	if len(q.Actions) != 1 {
		t.Fatalf("expected 1 deduplicated action, got %d: %+v", len(q.Actions), q.Actions)
	}
	if q.Actions[0].Reason != "Обновленная причина пересборки CLI" {
		t.Fatalf("expected updated reason, got %q", q.Actions[0].Reason)
	}

	// File lives inside git-common-dir with 0600 perms and does not pollute git status.
	qPath, err := ctxclient.OperatorQueuePath(ctx, repo)
	if err != nil {
		t.Fatalf("OperatorQueuePath: %v", err)
	}
	info, err := os.Lstat(qPath)
	if err != nil {
		t.Fatalf("Lstat(%s): %v", qPath, err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions on %s, got %o", qPath, info.Mode().Perm())
	}
	if status := runGitOpQueueTest(t, repo, "status", "--porcelain"); status != "" {
		t.Fatalf("expected clean git status, got: %s", status)
	}

	// BuildBrief reflects PendingOperatorActions=1.
	brief, err := ctxclient.BuildBriefWithOptions(ctx, nil, repo, ctxclient.BriefOptions{Full: false})
	if err != nil {
		t.Fatalf("BuildBriefWithOptions: %v", err)
	}
	if brief.PendingOperatorActions != 1 {
		t.Fatalf("expected PendingOperatorActions=1 in BriefSummary, got %d", brief.PendingOperatorActions)
	}

	// Remove action by ID leaves empty queue.
	removed, err := ctxclient.RemoveOperatorAction(ctx, repo, first.ID)
	if err != nil {
		t.Fatalf("RemoveOperatorAction: %v", err)
	}
	if !removed {
		t.Fatalf("expected removed=true")
	}
	qAfter, err := ctxclient.LoadOperatorQueue(ctx, repo)
	if err != nil {
		t.Fatalf("LoadOperatorQueue after remove: %v", err)
	}
	if len(qAfter.Actions) != 0 {
		t.Fatalf("expected 0 actions after remove, got %d", len(qAfter.Actions))
	}
}

func TestOperatorQueueFailClosedValidationAndSymlinkGuard(t *testing.T) {
	ctx := context.Background()
	repo := initOpQueueTestRepo(t)

	cases := []struct {
		name   string
		action ctxclient.OperatorAction
	}{
		{
			name:   "unknown_kind_shell",
			action: ctxclient.OperatorAction{Kind: "shell", Reason: "run bash"},
		},
		{
			name:   "empty_reason",
			action: ctxclient.OperatorAction{Kind: ctxclient.OpKindRebuild, Targets: []string{"auto"}},
		},
		{
			name: "secret_in_reason",
			action: ctxclient.OperatorAction{
				Kind:    ctxclient.OpKindRebuild,
				Reason:  "Apply with Authorization: Bearer supersecretTOKENvalue1234567890",
				Targets: []string{"install-local"},
			},
		},
		{
			name: "secret_in_commit_message",
			action: ctxclient.OperatorAction{
				Kind:          ctxclient.OpKindCommitPaths,
				Reason:        "Закоммитить правку",
				Paths:         []string{"README.md"},
				CommitMessage: "docs: add token password=SuperSecretPassword12345!",
			},
		},
		{
			name: "commit_path_traversal",
			action: ctxclient.OperatorAction{
				Kind:          ctxclient.OpKindCommitPaths,
				Reason:        "Закоммитить файл",
				Paths:         []string{"../secret.txt"},
				CommitMessage: "docs: update",
			},
		},
		{
			name: "commit_protected_env",
			action: ctxclient.OperatorAction{
				Kind:          ctxclient.OpKindCommitPaths,
				Reason:        "Закоммитить env",
				Paths:         []string{".env"},
				CommitMessage: "chore: env",
			},
		},
		{
			name: "commit_protected_credentials",
			action: ctxclient.OperatorAction{
				Kind:          ctxclient.OpKindCommitPaths,
				Reason:        "Закоммитить credentials",
				Paths:         []string{".ctx/credentials.json"},
				CommitMessage: "chore: creds",
			},
		},
		{
			name: "commit_flag_injection",
			action: ctxclient.OperatorAction{
				Kind:          ctxclient.OpKindCommitPaths,
				Reason:        "Инъекция флага",
				Paths:         []string{"--all"},
				CommitMessage: "docs: update",
			},
		},
		{
			name: "apply_bundle_invalid_slug",
			action: ctxclient.OperatorAction{
				Kind:       ctxclient.OpKindApplyBundle,
				Reason:     "Применить комплект",
				ChangeSlug: "../escape",
			},
		},
		{
			name: "prune_worktree_flag_injection",
			action: ctxclient.OperatorAction{
				Kind:         ctxclient.OpKindPruneWorktree,
				Reason:       "Удалить worktree",
				WorktreePath: "--force",
			},
		},
		{
			name: "rebuild_invalid_target",
			action: ctxclient.OperatorAction{
				Kind:    ctxclient.OpKindRebuild,
				Reason:  "Неизвестная цель",
				Targets: []string{"clean"},
			},
		},
		{
			name: "git_push_flag_injection_branch",
			action: ctxclient.OperatorAction{
				Kind:   ctxclient.OpKindGitPush,
				Reason: "Запушить ветку",
				Remote: "origin",
				Branch: "--force",
			},
		},
		{
			name: "git_push_flag_injection_remote",
			action: ctxclient.OperatorAction{
				Kind:   ctxclient.OpKindGitPush,
				Reason: "Запушить ветку",
				Remote: "--upload-pack=sh",
				Branch: "main",
			},
		},
		{
			name: "commit_pathspec_magic",
			action: ctxclient.OperatorAction{
				Kind:          ctxclient.OpKindCommitPaths,
				Reason:        "Pathspec magic",
				Paths:         []string{":(top).env"},
				CommitMessage: "docs: update",
			},
		},
		{
			name: "commit_glob_wildcard",
			action: ctxclient.OperatorAction{
				Kind:          ctxclient.OpKindCommitPaths,
				Reason:        "Glob bypass",
				Paths:         []string{".en?"},
				CommitMessage: "docs: update",
			},
		},
		{
			name: "commit_dot_slash_dash_bypass",
			action: ctxclient.OperatorAction{
				Kind:          ctxclient.OpKindCommitPaths,
				Reason:        "Cleaned dash bypass",
				Paths:         []string{"./-evil"},
				CommitMessage: "docs: update",
			},
		},
		{
			name: "prune_worktree_dot_slash_dash_bypass",
			action: ctxclient.OperatorAction{
				Kind:         ctxclient.OpKindPruneWorktree,
				Reason:       "Cleaned dash bypass",
				WorktreePath: "./-evil",
			},
		},
		{
			name: "prune_worktree_parent_traversal",
			action: ctxclient.OperatorAction{
				Kind:         ctxclient.OpKindPruneWorktree,
				Reason:       "Traversal",
				WorktreePath: "../other-wt",
			},
		},
		{
			name: "cross_kind_field_pollution_with_secret",
			action: ctxclient.OperatorAction{
				Kind:          ctxclient.OpKindRebuild,
				Reason:        "Пересобрать CLI",
				Targets:       []string{"install-local"},
				CommitMessage: "password=SuperSecretPassword12345!",
			},
		},
		{
			name: "git_push_invalid_branch_head",
			action: ctxclient.OperatorAction{
				Kind:   ctxclient.OpKindGitPush,
				Reason: "Запушить HEAD",
				Remote: "origin",
				Branch: "HEAD",
			},
		},
		{
			name: "git_push_invalid_branch_dot_segment",
			action: ctxclient.OperatorAction{
				Kind:   ctxclient.OpKindGitPush,
				Reason: "Запушить скрытый сегмент",
				Remote: "origin",
				Branch: "feat/.hidden",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ctxclient.EnqueueOperatorAction(ctx, repo, tc.action); err == nil {
				t.Fatalf("expected fail-closed error for case %s, got nil", tc.name)
			}
		})
	}

	// Symlink guard: replacing queue file with a symlink must fail closed on Load and Enqueue.
	qPath, err := ctxclient.OperatorQueuePath(ctx, repo)
	if err != nil {
		t.Fatalf("OperatorQueuePath: %v", err)
	}
	target := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(target, []byte(`{"version":1,"actions":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, qPath); err != nil {
		t.Fatalf("os.Symlink: %v", err)
	}
	if _, err := ctxclient.LoadOperatorQueue(ctx, repo); err == nil {
		t.Fatalf("expected symlink error on LoadOperatorQueue, got nil")
	}
	if _, err := ctxclient.EnqueueOperatorAction(ctx, repo, ctxclient.OperatorAction{
		Kind:    ctxclient.OpKindRebuild,
		Reason:  "Пересобрать",
		Targets: []string{"auto"},
	}); err == nil {
		t.Fatalf("expected symlink error on EnqueueOperatorAction, got nil")
	}
}
