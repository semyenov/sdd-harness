package harness_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func runCoEditGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, string(out))
	}
}

func TestHumanCoEditingLoopDeletionsIgnoredBudgetAndMainBranchAdvance(t *testing.T) {
	repo := t.TempDir()
	runCoEditGit(t, repo, "init", "-b", "main")
	runCoEditGit(t, repo, "config", "user.name", "Test")
	runCoEditGit(t, repo, "config", "user.email", "test@example.com")
	if err := os.MkdirAll(filepath.Join(repo, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package app\nconst V = 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "internal", "to_delete.go"), []byte("package app\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "internal", "agent_del.go"), []byte("package app\n"), 0o644)
	runCoEditGit(t, repo, "add", ".")
	runCoEditGit(t, repo, "commit", "-m", "init")

	wt := filepath.Join(repo, ".worktrees", "feat-coedit")
	runCoEditGit(t, repo, "worktree", "add", "-b", "feat/coedit", wt, "main")

	// Создаем 70 служебных файлов в .ctx/ (> maxCoEditScanFiles=64), чтобы убедиться, что они не съедают бюджет сканирования!
	ctxDir := filepath.Join(wt, ".ctx", "materials")
	_ = os.MkdirAll(ctxDir, 0o755)
	for i := 0; i < 70; i++ {
		_ = os.WriteFile(filepath.Join(ctxDir, fmt.Sprintf("m-%03d.md", i)), []byte("mat\n"), 0o644)
	}
	// Неотслеживаемый шаблон OpenSpec до SessionStart не должен вызывать ложное срабатывание.
	_ = os.MkdirAll(filepath.Join(wt, "openspec", "changes", "coedit"), 0o755)
	_ = os.WriteFile(filepath.Join(wt, "openspec", "changes", "coedit", "proposal.md"), []byte("# Proposal\n"), 0o644)

	eng, err := harness.NewEngine(harness.EngineCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	eng.RegisterSession(harness.SessionBinding{
		SessionID:    "sess-coedit",
		ActorID:      "dev-1",
		RepoName:     "demo",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseImplement,
		SpecSlug:     "coedit",
		SpecSHA256:   "abc123",
		SpecApproved: true,
	})

	// 1. SessionStart на worktree с шаблоном OpenSpec и 70 .ctx файлами: тихо фиксирует baseline.
	s0 := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventSessionStart,
		SessionID: "conv-1",
		CWD:       wt,
	})
	if strings.Contains(s0.InjectContext, "HUMAN EDITS DETECTED") || strings.Contains(s0.InjectContext, "L0 MAIN ADVANCED") {
		t.Fatalf("unexpected notices on SessionStart baseline:\n%s", s0.InjectContext)
	}

	// 2. Агент записывает internal/app.go (write_file), удаляет internal/agent_del.go (delete_file)
	// и создает файл через мутирующий shell (touch) -> на следующем BeforeTurn нет HUMAN EDITS DETECTED!
	appPath := filepath.Join(wt, "internal", "app.go")
	_ = os.WriteFile(appPath, []byte("package app\nconst V = 2\n"), 0o644)
	eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPostTool,
		SessionID: "conv-1",
		CWD:       wt,
		ToolName:  "write_file",
		ToolArgs:  map[string]any{"path": appPath},
	})
	agentDelPath := filepath.Join(wt, "internal", "agent_del.go")
	_ = os.Remove(agentDelPath)
	eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPostTool,
		SessionID: "conv-1",
		CWD:       wt,
		ToolName:  "delete_file",
		ToolArgs:  map[string]any{"path": agentDelPath},
	})
	shellFile := filepath.Join(wt, "internal", "touched_by_agent.txt")
	_ = os.WriteFile(shellFile, []byte("shell\n"), 0o644)
	eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventPostTool,
		SessionID: "conv-1",
		CWD:       wt,
		ToolName:  "run_command",
		ToolArgs:  map[string]any{"command": "touch internal/touched_by_agent.txt"},
	})

	t1 := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "conv-1",
		CWD:       wt,
		Prompt:    "продолжай",
	})
	if strings.Contains(t1.InjectContext, "HUMAN EDITS DETECTED") {
		t.Fatalf("agent's own edits/deletes/shell must NOT trigger HUMAN EDITS DETECTED:\n%s", t1.InjectContext)
	}

	// 3. Человек вручную правит internal/app.go, добавляет docs/note.md и УДАЛЯЕТ internal/to_delete.go!
	_ = os.WriteFile(appPath, []byte("package app\nconst V = 99 // edited by human\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(wt, "docs"), 0o755)
	_ = os.WriteFile(filepath.Join(wt, "docs", "note.md"), []byte("human note\n"), 0o644)
	_ = os.Remove(filepath.Join(wt, "internal", "to_delete.go"))

	t2 := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "conv-1",
		CWD:       wt,
		Prompt:    "я поправил код",
	})
	for _, want := range []string{"HUMAN EDITS DETECTED", "internal/app.go", "docs/note.md", "internal/to_delete.go"} {
		if !strings.Contains(t2.InjectContext, want) {
			t.Fatalf("expected %q in HUMAN EDITS DETECTED (even with 70 .ctx files), got:\n%s", want, t2.InjectContext)
		}
	}

	// 4. Повторный BeforeTurn БЕЗ новых правок человека НЕ повторяет уведомление.
	t3 := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "conv-1",
		CWD:       wt,
		Prompt:    "дальше",
	})
	if strings.Contains(t3.InjectContext, "HUMAN EDITS DETECTED") {
		t.Fatalf("unchanged human edits must not re-announce on next turn:\n%s", t3.InjectContext)
	}

	// 4b. Человек откатывает internal/app.go к HEAD, а затем снова правит -> снова детектируется!
	runCoEditGit(t, wt, "checkout", "--", "internal/app.go")
	_ = eng.Handle(context.Background(), hookwire.Request{
		Agent: hookwire.AgentAgy, Event: hookwire.EventBeforeTurn, SessionID: "conv-1", CWD: wt, Prompt: "откатил",
	})
	_ = os.WriteFile(appPath, []byte("package app\nconst V = 101\n"), 0o644)
	tReEdit := eng.Handle(context.Background(), hookwire.Request{
		Agent: hookwire.AgentAgy, Event: hookwire.EventBeforeTurn, SessionID: "conv-1", CWD: wt, Prompt: "снова поправил",
	})
	if !strings.Contains(tReEdit.InjectContext, "HUMAN EDITS DETECTED") || !strings.Contains(tReEdit.InjectContext, "internal/app.go") {
		t.Fatalf("expected re-detection after revert and re-edit, got:\n%s", tReEdit.InjectContext)
	}

	// 5. Продвигаем ветку main в основном репозитории -> следующий BeforeTurn получает однократное L0 MAIN ADVANCED.
	_ = os.WriteFile(filepath.Join(repo, "main_only.txt"), []byte("new main commit\n"), 0o644)
	runCoEditGit(t, repo, "add", "main_only.txt")
	runCoEditGit(t, repo, "commit", "-m", "advance main")

	t4 := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "conv-1",
		CWD:       wt,
		Prompt:    "проверь статус",
	})
	if !strings.Contains(t4.InjectContext, "L0 MAIN ADVANCED") {
		t.Fatalf("expected L0 MAIN ADVANCED after main branch moved, got:\n%s", t4.InjectContext)
	}
	t5 := eng.Handle(context.Background(), hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		SessionID: "conv-1",
		CWD:       wt,
		Prompt:    "проверь еще раз",
	})
	if strings.Contains(t5.InjectContext, "L0 MAIN ADVANCED") {
		t.Fatalf("L0 MAIN ADVANCED must not repeat without new main commit, got:\n%s", t5.InjectContext)
	}
}
