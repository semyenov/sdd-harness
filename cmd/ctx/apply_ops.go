package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func sortQueuedOperatorActions(actions []ctxclient.OperatorAction) []ctxclient.OperatorAction {
	out := make([]ctxclient.OperatorAction, len(actions))
	copy(out, actions)
	sort.SliceStable(out, func(i, j int) bool {
		oi := ctxclient.OperatorActionOrder(out[i].Kind)
		oj := ctxclient.OperatorActionOrder(out[j].Kind)
		if oi != oj {
			return oi < oj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func hasMutatingQueuedActions(actions []ctxclient.OperatorAction) bool {
	for _, a := range actions {
		if ctxclient.IsMutatingOperatorAction(a.Kind) {
			return true
		}
	}
	return false
}

func hasQueuedKind(actions []ctxclient.OperatorAction, kind ctxclient.OperatorActionKind) bool {
	for _, a := range actions {
		if a.Kind == kind {
			return true
		}
	}
	return false
}

func hasQueuedAutoRebuild(actions []ctxclient.OperatorAction) bool {
	for _, a := range actions {
		if a.Kind != ctxclient.OpKindRebuild {
			continue
		}
		if slices.Contains(a.Targets, "auto") {
			return true
		}
	}
	return false
}

func mergeQueuedRebuildTargets(plan *ApplyPlan, actions []ctxclient.OperatorAction) {
	for _, a := range actions {
		if a.Kind != ctxclient.OpKindRebuild {
			continue
		}
		for _, t := range a.Targets {
			switch t {
			case "install-local":
				plan.NeedInstallLocal = true
			case "reload-cp":
				plan.NeedReloadCP = true
			}
		}
	}
}

func formatOperatorActionSummary(a ctxclient.OperatorAction) string {
	switch a.Kind {
	case ctxclient.OpKindApplyBundle:
		return fmt.Sprintf("apply_bundle (change=%s)", a.ChangeSlug)
	case ctxclient.OpKindPruneWorktree:
		if a.Force {
			return fmt.Sprintf("prune_worktree --force (%s)", a.WorktreePath)
		}
		return fmt.Sprintf("prune_worktree (%s)", a.WorktreePath)
	case ctxclient.OpKindCommitPaths:
		return fmt.Sprintf("commit_paths (%s | msg=%q)", strings.Join(a.Paths, ", "), a.CommitMessage)
	case ctxclient.OpKindRebuild:
		return fmt.Sprintf("rebuild (%s)", strings.Join(a.Targets, ", "))
	case ctxclient.OpKindGitPush:
		return fmt.Sprintf("git_push (%s %s)", a.Remote, a.Branch)
	default:
		return string(a.Kind)
	}
}

func confirmQueuedApply(cli *CLI, c *ApplyCmd, plan ApplyPlan) (bool, error) {
	if c.Yes {
		return true, nil
	}
	if !cli.isInteractiveTTY() {
		return false, fmt.Errorf("очередь оператора содержит мутирующие действия (%d); подтвердите выполнение в интерактивном терминале или передайте --yes", len(plan.QueuedActions))
	}
	return confirmInteractiveOrText(cli, "Выполнить запланированные операторские действия?", "Выполнить", "Отмена", true)
}

func executeQueuedAction(ctx context.Context, repoDir string, a ctxclient.OperatorAction) (string, error) {
	if err := ctxclient.ValidateOperatorAction(&a); err != nil {
		return "", fmt.Errorf("fail-closed валидация %s: %w", a.ID, err)
	}
	switch a.Kind {
	case ctxclient.OpKindApplyBundle:
		return executeQueuedApplyBundle(ctx, repoDir, a)
	case ctxclient.OpKindPruneWorktree:
		return executeQueuedPruneWorktree(ctx, repoDir, a)
	case ctxclient.OpKindCommitPaths:
		return executeQueuedCommitPaths(ctx, repoDir, a)
	case ctxclient.OpKindGitPush:
		return executeQueuedGitPush(ctx, repoDir, a)
	default:
		return "", fmt.Errorf("неподдерживаемое действие %q для прямого исполнения", a.Kind)
	}
}

func executeQueuedApplyBundle(ctx context.Context, repoDir string, a ctxclient.OperatorAction) (string, error) {
	candidates, err := discoverPendingBundles(ctx, repoDir, a.ChangeSlug)
	if err != nil {
		return "", err
	}
	if len(candidates) == 0 {
		return "", fmt.Errorf("комплект openspec/changes/%s/bundle/ не найден", a.ChangeSlug)
	}
	if len(candidates) > 1 {
		return "", fmt.Errorf("найдено несколько комплектов для %s (%d)", a.ChangeSlug, len(candidates))
	}
	plan, err := planBundleCopy(candidates[0])
	if err != nil {
		return "", err
	}
	if err := executeBundlePlan(plan); err != nil {
		return "", err
	}
	return "apply_bundle:" + a.ChangeSlug, nil
}

func executeQueuedPruneWorktree(ctx context.Context, repoDir string, a ctxclient.OperatorAction) (string, error) {
	wts, err := listGitWorktreesForApply(ctx, repoDir)
	if err != nil {
		return "", err
	}
	if len(wts) == 0 {
		return "", fmt.Errorf("не удалось получить список git worktree для %s", repoDir)
	}
	mainRoot := wts[0]
	targetAbs := a.WorktreePath
	if !filepath.IsAbs(targetAbs) {
		targetAbs = filepath.Join(mainRoot, targetAbs)
	}
	targetCanon := canonicalApplyPath(targetAbs)
	if targetCanon == canonicalApplyPath(mainRoot) {
		return "", fmt.Errorf("fail-closed: запрещено удалять основной каталог репозитория %s", mainRoot)
	}
	if targetCanon == canonicalApplyPath(repoDir) {
		return "", fmt.Errorf("fail-closed: запрещено удалять текущий активный worktree %s; запустите ctx apply из корня репозитория", repoDir)
	}
	matchedPath := ""
	for _, wt := range wts[1:] {
		if canonicalApplyPath(wt) == targetCanon {
			matchedPath = wt
			break
		}
	}
	if matchedPath == "" {
		return "", fmt.Errorf("fail-closed: путь %q не является зарегистрированным связанным worktree репозитория", a.WorktreePath)
	}

	args := []string{"worktree", "remove"}
	if a.Force {
		args = append(args, "--force")
	}
	args = append(args, "--", matchedPath)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = mainRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git worktree remove %s: %w (%s)", matchedPath, err, strings.TrimSpace(string(out)))
	}
	return "prune_worktree:" + a.WorktreePath, nil
}

func verifyCommitPathNoSymlinksOrDir(repoDir, rel string) error {
	parts := strings.Split(rel, "/")
	cur := repoDir
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		isLeaf := i == len(parts)-1
		info, err := os.Lstat(cur)
		if err != nil {
			if isLeaf && os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("fail-closed: проверка пути %q: %w", rel, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("fail-closed: компонент пути %q является символической ссылкой", rel)
		}
		if isLeaf && info.IsDir() {
			return fmt.Errorf("fail-closed: commit_paths требует явные файлы, а не каталог %q", rel)
		}
	}
	return nil
}

func executeQueuedCommitPaths(ctx context.Context, repoDir string, a ctxclient.OperatorAction) (string, error) {
	for _, rel := range a.Paths {
		if err := verifyCommitPathNoSymlinksOrDir(repoDir, rel); err != nil {
			return "", err
		}
	}
	addArgs := append([]string{"--literal-pathspecs", "add", "--"}, a.Paths...)
	addCmd := exec.CommandContext(ctx, "git", addArgs...)
	addCmd.Dir = repoDir
	if out, err := addCmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git add: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	commitArgs := append([]string{"--literal-pathspecs", "commit", "-m", a.CommitMessage, "--"}, a.Paths...)
	commitCmd := exec.CommandContext(ctx, "git", commitArgs...)
	commitCmd.Dir = repoDir
	if out, err := commitCmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git commit: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return "commit_paths:" + strings.Join(a.Paths, ","), nil
}

func executeQueuedGitPush(ctx context.Context, repoDir string, a ctxclient.OperatorAction) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "push", "--", a.Remote, "refs/heads/"+a.Branch)
	cmd.Dir = repoDir
	if out, err := cmd.CombinedOutput(); err != nil {
		detail := ctxclient.RedactURL(strings.TrimSpace(string(out)))
		return "", fmt.Errorf("git push %s %s: %w (%s)", a.Remote, a.Branch, err, detail)
	}
	return fmt.Sprintf("git_push:%s/%s", a.Remote, a.Branch), nil
}

func resolveGitRepoRootForApply(ctx context.Context, dir string) (string, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	cmd.Dir = absDir
	if out, topErr := cmd.Output(); topErr == nil {
		if top := strings.TrimSpace(string(out)); top != "" {
			return top, nil
		}
	}
	return absDir, nil
}

func listGitWorktreesForApply(ctx context.Context, repoDir string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "worktree", "list", "--porcelain")
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git worktree list --porcelain: %w", err)
	}
	var dirs []string
	for line := range strings.SplitSeq(string(out), "\n") {
		if pathVal, ok := strings.CutPrefix(strings.TrimSpace(line), "worktree "); ok {
			p := strings.TrimSpace(pathVal)
			if p != "" {
				dirs = append(dirs, p)
			}
		}
	}
	return dirs, nil
}

func canonicalApplyPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if realPath, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(realPath)
	}
	return filepath.Clean(abs)
}

func gitRootCommitFiles(ctx context.Context, repoDir string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "diff-tree", "--no-commit-id", "--name-only", "-r", "-z", "--root", "HEAD")
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var files []string
	for raw := range strings.SplitSeq(string(out), "\x00") {
		p := strings.TrimSpace(raw)
		if p != "" {
			files = append(files, p)
		}
	}
	return files, nil
}
