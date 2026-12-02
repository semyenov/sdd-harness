package ctxclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const maxUntrackedPreviewBytes = 64 * 1024

// GitFileStatus represents one entry from `git status --porcelain=v1`.
type GitFileStatus struct {
	Code      string
	Path      string
	OrigPath  string
	Untracked bool
	Staged    bool
	Unstaged  bool
}

// MergeTreeResult captures a read-only `git merge-tree --write-tree` conflict preview.
type MergeTreeResult struct {
	BaseRef string
	HeadRef string
	Clean   bool
	TreeSHA string
	Output  string
}

func runGit(ctx context.Context, dir string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// GitCurrentBranch returns the current branch name or HEAD if detached.
func GitCurrentBranch(ctx context.Context, dir string) (string, error) {
	out, stderr, err := runGit(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse --abbrev-ref HEAD: %w: %s", err, strings.TrimSpace(stderr))
	}
	return strings.TrimSpace(out), nil
}

// GitHeadSHA returns the current HEAD commit SHA.
func GitHeadSHA(ctx context.Context, dir string) (string, error) {
	out, stderr, err := runGit(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse HEAD: %w: %s", err, strings.TrimSpace(stderr))
	}
	return strings.TrimSpace(out), nil
}

// GitStatus parses `git status --porcelain=v1 -uall` into structured file entries.
func GitStatus(ctx context.Context, dir string) ([]GitFileStatus, error) {
	out, stderr, err := runGit(ctx, dir, "status", "--porcelain=v1", "-uall")
	if err != nil {
		return nil, fmt.Errorf("git status: %w: %s", err, strings.TrimSpace(stderr))
	}
	var items []GitFileStatus
	for _, rawLine := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if len(rawLine) < 4 {
			continue
		}
		code := rawLine[:2]
		rest := strings.TrimSpace(rawLine[3:])
		if rest == "" {
			continue
		}
		entry := GitFileStatus{
			Code:      code,
			Untracked: code == "??",
			Staged:    code[0] != ' ' && code[0] != '?',
			Unstaged:  code[1] != ' ' && code[1] != '?',
		}
		if parts := strings.SplitN(rest, " -> ", 2); len(parts) == 2 {
			entry.OrigPath = strings.Trim(parts[0], `"`)
			entry.Path = strings.Trim(parts[1], `"`)
		} else {
			entry.Path = strings.Trim(rest, `"`)
		}
		items = append(items, entry)
	}
	return items, nil
}

// GitDiff returns the unified diff for a tracked file (falling back to staged diff)
// or a preview for an untracked file.
func GitDiff(ctx context.Context, dir, filePath string) (string, error) {
	if strings.TrimSpace(filePath) == "" {
		out, stderr, err := runGit(ctx, dir, "diff")
		if err != nil {
			return "", fmt.Errorf("git diff: %w: %s", err, strings.TrimSpace(stderr))
		}
		if strings.TrimSpace(out) == "" {
			out, stderr, err = runGit(ctx, dir, "diff", "--cached")
			if err != nil {
				return "", fmt.Errorf("git diff --cached: %w: %s", err, strings.TrimSpace(stderr))
			}
		}
		return out, nil
	}

	out, stderr, err := runGit(ctx, dir, "diff", "--", filePath)
	if err != nil {
		return "", fmt.Errorf("git diff %s: %w: %s", filePath, err, strings.TrimSpace(stderr))
	}
	if strings.TrimSpace(out) != "" {
		return out, nil
	}

	staged, stagedErr, err := runGit(ctx, dir, "diff", "--cached", "--", filePath)
	if err != nil {
		return "", fmt.Errorf("git diff --cached %s: %w: %s", filePath, err, strings.TrimSpace(stagedErr))
	}
	if strings.TrimSpace(staged) != "" {
		return staged, nil
	}

	// Fallback: untracked file preview.
	fullPath := filepath.Join(dir, filepath.FromSlash(filePath))
	raw, readErr := os.ReadFile(fullPath)
	if readErr != nil {
		return "", nil
	}
	if len(raw) > maxUntrackedPreviewBytes {
		raw = append(raw[:maxUntrackedPreviewBytes], []byte("\n... (truncated)\n")...)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "+++ untracked: %s\n", filePath)
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		b.WriteString("+")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

// GitCommit stages files (all if stageAll is true, or explicit paths) and creates a commit.
func GitCommit(ctx context.Context, dir string, stageAll bool, paths []string, message string) (string, error) {
	msg := strings.TrimSpace(message)
	if msg == "" {
		return "", errors.New("commit message is required")
	}
	if stageAll {
		if _, stderr, err := runGit(ctx, dir, "add", "-A"); err != nil {
			return "", fmt.Errorf("git add -A: %w: %s", err, strings.TrimSpace(stderr))
		}
	} else if len(paths) > 0 {
		args := append([]string{"add", "--"}, paths...)
		if _, stderr, err := runGit(ctx, dir, args...); err != nil {
			return "", fmt.Errorf("git add: %w: %s", err, strings.TrimSpace(stderr))
		}
	}

	if _, stderr, err := runGit(ctx, dir, "commit", "-m", msg); err != nil {
		return "", fmt.Errorf("git commit: %w: %s", err, strings.TrimSpace(stderr))
	}
	return GitHeadSHA(ctx, dir)
}

// GitMergeTreeCheck runs a read-only `git merge-tree --write-tree <base> HEAD` check.
func GitMergeTreeCheck(ctx context.Context, dir, baseRef string) (*MergeTreeResult, error) {
	base := strings.TrimSpace(baseRef)
	if base == "" {
		for _, candidate := range []string{"main", "master", "origin/main", "HEAD"} {
			if _, _, err := runGit(ctx, dir, "rev-parse", "--verify", "--quiet", candidate); err == nil {
				base = candidate
				break
			}
		}
		if base == "" {
			base = "HEAD"
		}
	}

	out, stderr, err := runGit(ctx, dir, "merge-tree", "--write-tree", base, "HEAD")
	combined := strings.TrimSpace(out)
	if s := strings.TrimSpace(stderr); s != "" {
		if combined != "" {
			combined += "\n" + s
		} else {
			combined = s
		}
	}

	if err == nil {
		treeSHA := ""
		if lines := strings.Split(strings.TrimSpace(out), "\n"); len(lines) > 0 {
			treeSHA = strings.TrimSpace(lines[0])
		}
		return &MergeTreeResult{
			BaseRef: base,
			HeadRef: "HEAD",
			Clean:   true,
			TreeSHA: treeSHA,
			Output:  combined,
		}, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return &MergeTreeResult{
			BaseRef: base,
			HeadRef: "HEAD",
			Clean:   false,
			Output:  combined,
		}, nil
	}
	return nil, fmt.Errorf("git merge-tree: %w: %s", err, combined)
}
