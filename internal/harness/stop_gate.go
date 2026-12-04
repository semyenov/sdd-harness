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

// WriteAdmission сохраняет .context/admission.json внутри worktree.
func WriteAdmission(worktreeRoot string, adm contracts.Admission) (string, error) {
	if err := EnsureGitExclude(worktreeRoot, ".context/"); err != nil {
		return "", err
	}
	ctxDir := filepath.Join(worktreeRoot, ".context")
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
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
