package ctxclient

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

func gitShowOptional(ctx context.Context, repoDir, spec string) string {
	out, _, err := runGit(ctx, repoDir, "show", spec)
	if err != nil {
		return ""
	}
	return out
}

func gitUnmergedPaths(ctx context.Context, repoDir string) ([]string, error) {
	out, stderr, err := runGit(ctx, repoDir, "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return nil, fmt.Errorf("git diff --diff-filter=U: %w: %s", err, strings.TrimSpace(stderr))
	}
	var paths []string
	seen := make(map[string]struct{})
	for _, item := range strings.Split(out, "\x00") {
		p := strings.TrimPrefix(filepath.ToSlash(item), "./")
		if p == "" {
			continue
		}
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

func gitHasMergeHead(ctx context.Context, repoDir string) bool {
	_, _, err := runGit(ctx, repoDir, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	return err == nil
}

// tryResolveSemanticSpecMergeForRefs пытается семантически слить конфликтующие файлы
// openspec/specs/<cap>/spec.md. Если среди conflictFiles есть хотя бы один не-spec файл,
// возвращает (nil, nil), чтобы вызывающий код пошел по обычному пути конфликта.
// Если все файлы являются базовыми спецификациями, но хотя бы один имеет реальный семантический конфликт,
// возвращает (nil, err) без изменения рабочего дерева.
func tryResolveSemanticSpecMergeForRefs(ctx context.Context, repoDir, oursRef, theirsRef string, conflictFiles []string) (map[string]string, error) {
	if len(conflictFiles) == 0 {
		return nil, nil
	}
	caps := make(map[string]string, len(conflictFiles))
	for _, raw := range conflictFiles {
		p := strings.TrimPrefix(filepath.ToSlash(raw), "./")
		capName, ok := openspec.ParseBaselineSpecCapability(p)
		if !ok {
			return nil, nil
		}
		caps[p] = capName
	}
	mergeBase, stderr, err := runGit(ctx, repoDir, "merge-base", oursRef, theirsRef)
	if err != nil {
		return nil, fmt.Errorf("git merge-base %s %s: %w: %s", oursRef, theirsRef, err, strings.TrimSpace(stderr))
	}
	mergeBase = strings.TrimSpace(mergeBase)
	if mergeBase == "" {
		return nil, fmt.Errorf("не удалось определить общий merge-base для %s и %s", oursRef, theirsRef)
	}

	resolved := make(map[string]string, len(caps))
	sortedPaths := make([]string, 0, len(caps))
	for p := range caps {
		sortedPaths = append(sortedPaths, p)
	}
	sort.Strings(sortedPaths)

	for _, p := range sortedPaths {
		capName := caps[p]
		baseText := gitShowOptional(ctx, repoDir, mergeBase+":"+p)
		oursText := gitShowOptional(ctx, repoDir, oursRef+":"+p)
		theirsText := gitShowOptional(ctx, repoDir, theirsRef+":"+p)
		mRes, err := openspec.MergeBaselineSpec3Way(baseText, oursText, theirsText, capName)
		if err != nil {
			return nil, fmt.Errorf("семантическое слияние %s: %w", p, err)
		}
		if !mRes.Clean {
			return nil, fmt.Errorf("семантический конфликт OpenSpec в %s (требования: %s)", p, strings.Join(mRes.Conflicts, ", "))
		}
		resolved[p] = mRes.Merged
	}
	return resolved, nil
}

func applySemanticSpecMergeInMain(ctx context.Context, mainRoot, mainBranch, branch string, resolvedSpecs map[string]string) error {
	abortMerge := func() {
		if gitHasMergeHead(ctx, mainRoot) {
			_, _, _ = runGit(ctx, mainRoot, "merge", "--abort")
		}
	}

	stdout, stderr, mergeErr := runGit(ctx, mainRoot, "merge", "--no-commit", "--no-ff", branch)
	if !gitHasMergeHead(ctx, mainRoot) {
		if mergeErr != nil {
			return fmt.Errorf("git merge --no-commit --no-ff %s в %s: %w\n%s", branch, mainBranch, mergeErr, combineGitOutput(stdout, stderr))
		}
		return fmt.Errorf("ожидался активный MERGE_HEAD при семантическом слиянии %s в %s", branch, mainBranch)
	}

	unmerged, err := gitUnmergedPaths(ctx, mainRoot)
	if err != nil {
		abortMerge()
		return err
	}
	for _, p := range unmerged {
		if _, ok := resolvedSpecs[p]; !ok {
			abortMerge()
			return fmt.Errorf("неожиданный неразрешенный конфликт в %q вне семантических спецификаций OpenSpec (основной worktree откачен)", p)
		}
	}

	pathsToStage := make([]string, 0, len(resolvedSpecs))
	for p := range resolvedSpecs {
		pathsToStage = append(pathsToStage, p)
	}
	sort.Strings(pathsToStage)

	for _, p := range pathsToStage {
		full := filepath.Join(mainRoot, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			abortMerge()
			return fmt.Errorf("создание каталога для %s: %w", p, err)
		}
		if err := os.WriteFile(full, []byte(resolvedSpecs[p]), 0o644); err != nil {
			abortMerge()
			return fmt.Errorf("запись объединенной спецификации %s: %w", p, err)
		}
	}

	addArgs := append([]string{"--literal-pathspecs", "add", "--"}, pathsToStage...)
	if addOut, addErrOut, addErr := runGit(ctx, mainRoot, addArgs...); addErr != nil {
		abortMerge()
		return fmt.Errorf("git add семантически объединенных спецификаций: %w\n%s", addErr, combineGitOutput(addOut, addErrOut))
	}

	remaining, err := gitUnmergedPaths(ctx, mainRoot)
	if err != nil {
		abortMerge()
		return err
	}
	if len(remaining) > 0 {
		abortMerge()
		return fmt.Errorf("после семантического слияния остались неразрешенные конфликты: %s (основной worktree откачен)", strings.Join(remaining, ", "))
	}

	if cOut, cErrOut, cErr := runGit(ctx, mainRoot, "commit", "--no-edit"); cErr != nil {
		abortMerge()
		return fmt.Errorf("git commit --no-edit в %s: %w\n%s", mainBranch, cErr, combineGitOutput(cOut, cErrOut))
	}
	return nil
}
