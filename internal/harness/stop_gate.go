package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/gitops"
)

const (
	defaultMaxStopRetries   = 3
	defaultStepTimeoutSec   = 120
	maxCheckOutputTruncByte = 4096
)

// GitSnapshot фиксирует авторитетное состояние Git worktree, наблюдаемое вне LLM.
type GitSnapshot struct {
	Branch     string
	HeadSHA    string
	HasChanges bool
	StatusText string
}

// InspectGit проверяет текущую ветку git, SHA HEAD и статус рабочего дерева через нативный git CLI.
func InspectGit(ctx context.Context, dir string) (*GitSnapshot, error) {
	head, err := runGit(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("git rev-parse HEAD: %w", err)
	}
	branch, err := runGit(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		branch = "DETACHED"
	}
	status, err := runGit(ctx, dir, "status", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	return &GitSnapshot{
		Branch:     strings.TrimSpace(branch),
		HeadSHA:    strings.TrimSpace(head),
		HasChanges: strings.TrimSpace(status) != "",
		StatusText: strings.TrimSpace(status),
	}, nil
}

// LoadChecksPlan читает .harness/checks.json из worktree. Возвращает nil, nil при отсутствии файла.
func LoadChecksPlan(worktreeRoot string) (*contracts.ChecksPlan, error) {
	p := filepath.Join(worktreeRoot, ".harness", "checks.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var plan contracts.ChecksPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return nil, fmt.Errorf("parse %s: %w", p, err)
	}
	if plan.MaxStopRetries <= 0 {
		plan.MaxStopRetries = defaultMaxStopRetries
	}
	return &plan, nil
}

// RunChecks последовательно выполняет каждый шаг в ChecksPlan, останавливаясь при первом сбое.
func RunChecks(ctx context.Context, worktreeRoot string, plan *contracts.ChecksPlan) ([]contracts.CheckResult, bool) {
	if plan == nil || len(plan.Steps) == 0 {
		return nil, true
	}
	results := make([]contracts.CheckResult, 0, len(plan.Steps))
	for _, step := range plan.Steps {
		if len(step.Command) == 0 {
			continue
		}
		timeoutSec := step.TimeoutSeconds
		if timeoutSec <= 0 {
			timeoutSec = defaultStepTimeoutSec
		}
		stepCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
		start := time.Now()
		cmd := exec.CommandContext(stepCtx, step.Command[0], step.Command[1:]...)
		cmd.Dir = worktreeRoot
		cmd.WaitDelay = time.Second
		configureCheckProcess(cmd)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		err := cmd.Run()
		dur := time.Since(start).Milliseconds()
		cancel()

		exitCode := 0
		passed := true
		if err != nil {
			passed = false
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				exitCode = exitErr.ExitCode()
			} else {
				exitCode = 1
			}
		}
		outStr := strings.TrimSpace(out.String())
		if err != nil && outStr == "" {
			outStr = err.Error()
		}
		if len(outStr) > maxCheckOutputTruncByte {
			outStr = outStr[len(outStr)-maxCheckOutputTruncByte:]
		}
		results = append(results, contracts.CheckResult{
			Name:       step.Name,
			Passed:     passed,
			ExitCode:   exitCode,
			DurationMS: dur,
			Output:     outStr,
		})
		if !passed {
			return results, false
		}
	}
	return results, true
}

// WriteAdmission сохраняет .ctx/admission.json внутри worktree.
func WriteAdmission(worktreeRoot string, adm contracts.Admission) (string, error) {
	if err := EnsureGitExclude(worktreeRoot, StateDirName+"/"); err != nil {
		return "", err
	}
	ctxDir := filepath.Join(worktreeRoot, StateDirName)
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		return "", err
	}
	outPath := filepath.Join(ctxDir, "admission.json")
	data, err := json.MarshalIndent(adm, "", "  ")
	if err != nil {
		return "", err
	}
	data = append(data, '\n')
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := gitops.NewReadOnlyCommand(ctx, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// LinkedWorktreeSummary содержит компактную сводку по связанному git worktree для стартового guidance-блока.
type LinkedWorktreeSummary struct {
	Path       string
	Branch     string
	Phase      contracts.SDDPhase
	ChangeName string
	TaskID     string
	DoneTasks  int
	TotalTasks int
}

// InspectLinkedWorktrees перечисляет связанные git worktree (кроме currentRoot) через нативный
// `git worktree list --porcelain` и извлекает фазу сессии, активное изменение OpenSpec и счетчик задач.
func InspectLinkedWorktrees(ctx context.Context, currentRoot string, maxItems int) []LinkedWorktreeSummary {
	if currentRoot == "" || maxItems <= 0 {
		return nil
	}
	out, err := runGit(ctx, currentRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return nil
	}
	curCanon := canonicalDir(currentRoot)
	var summaries []LinkedWorktreeSummary
	var curPath, curBranch string
	var curBare bool
	flush := func() {
		defer func() {
			curPath = ""
			curBranch = ""
			curBare = false
		}()
		if curPath == "" || curBare {
			return
		}
		canon := canonicalDir(curPath)
		if canon == curCanon {
			return
		}
		s := LinkedWorktreeSummary{
			Path:   canon,
			Branch: curBranch,
			Phase:  contracts.PhaseReview,
		}
		if s.Branch == "" {
			s.Branch = filepath.Base(canon)
		}
		if loaded, ok := loadSessionFile(canon); ok {
			if loaded.Phase != "" {
				s.Phase = loaded.Phase
			}
			if loaded.SpecSlug != "" {
				s.ChangeName = loaded.SpecSlug
			}
			if tid := strings.TrimSpace(loaded.TaskID); tid != "" {
				s.TaskID = tid
			}
		}
		changes := listActiveOpenSpecChanges(canon)
		if len(changes) > 0 {
			foundPinned := false
			if s.ChangeName != "" {
				for _, ch := range changes {
					if ch == s.ChangeName {
						foundPinned = true
						break
					}
				}
			}
			if !foundPinned {
				s.ChangeName = changes[0]
			}
			s.DoneTasks, s.TotalTasks = countChangeTasks(canon, s.ChangeName)
		}
		summaries = append(summaries, s)
	}

	for _, rawLine := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			flush()
			if len(summaries) >= maxItems {
				break
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			if len(summaries) >= maxItems {
				return summaries
			}
			curPath = strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
		case strings.HasPrefix(line, "branch "):
			ref := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			curBranch = strings.TrimPrefix(ref, "refs/heads/")
		case line == "bare":
			curBare = true
		case line == "detached":
			if curBranch == "" {
				curBranch = "DETACHED"
			}
		}
	}
	if len(summaries) < maxItems {
		flush()
	}
	return summaries
}

func countChangeTasks(worktreeRoot, changeName string) (done, total int) {
	if worktreeRoot == "" || changeName == "" {
		return 0, 0
	}
	raw, err := os.ReadFile(filepath.Join(worktreeRoot, "openspec", "changes", changeName, "tasks.md"))
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "- [x] "), strings.HasPrefix(trimmed, "- [X] "):
			done++
			total++
		case strings.HasPrefix(trimmed, "- [ ] "):
			total++
		}
	}
	return done, total
}
