package ctxclient

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

type finishMergeTarget struct {
	branch     string
	mainRoot   string
	mainBranch string
}

func validateFinishChangeName(change string) error {
	if change == "" {
		return errors.New("change name is required")
	}
	if change == "." || change == ".." || strings.EqualFold(change, "archive") || strings.ContainsAny(change, `/\`) {
		return fmt.Errorf("некорректное имя изменения OpenSpec %q", change)
	}
	return nil
}

func preflightFinishMergeTarget(ctx context.Context, absDir, knownBranch string) (*finishMergeTarget, error) {
	branch := knownBranch
	if branch == "" {
		var err error
		branch, err = GitCurrentBranch(ctx, absDir)
		if err != nil || branch == "" || branch == "HEAD" || branch == "DETACHED" {
			return nil, fmt.Errorf("невозможно слить detached HEAD в %s", absDir)
		}
	}
	wts, err := ListWorktrees(ctx, absDir, "")
	if err != nil {
		return nil, err
	}
	var mainWT *WorktreeInfo
	for i := range wts {
		if wts[i].IsMain {
			mainWT = &wts[i]
			break
		}
	}
	if mainWT == nil {
		return nil, errors.New("не найден основной worktree репозитория")
	}
	mainRoot := canonicalPath(mainWT.Path)
	if mainRoot == absDir {
		return nil, errors.New("флаг --merge предназначен для связанного worktree ветки фичи, а не для основного worktree")
	}
	// Проверяем состояние mainRoot под короткой блокировкой sdd-merge.lock, чтобы параллельный
	// finish --merge из другого worktree не воспринимался как незакоммиченная грязь в main.
	var mainBranch string
	if err := func() error {
		lk, lockErr := AcquireRepoMergeLock(ctx, mainRoot, branch, DefaultMergeLockTimeout)
		if lockErr != nil {
			return lockErr
		}
		defer func() { _ = lk.Release() }()
		resolvedBase, baseErr := ResolveBaseBranch(ctx, mainRoot, "")
		normalizedBase := strings.TrimPrefix(strings.TrimSpace(resolvedBase), "origin/")
		var bErr error
		mainBranch, bErr = GitCurrentBranch(ctx, mainRoot)
		if bErr != nil || mainBranch == "" || mainBranch == "HEAD" || mainBranch == "DETACHED" {
			if normalizedBase != "" {
				return fmt.Errorf("основной worktree %s находится на ветке %q (ожидалась базовая ветка %q)", mainRoot, mainBranch, normalizedBase)
			}
			if baseErr != nil {
				return fmt.Errorf("основной worktree %s находится на ветке %q (не удалось определить базовую ветку: %w)", mainRoot, mainBranch, baseErr)
			}
			return fmt.Errorf("основной worktree %s находится на ветке %q (ожидалась базовая ветка)", mainRoot, mainBranch)
		}
		if baseErr != nil {
			return fmt.Errorf("основной worktree %s находится на ветке %q (не удалось определить базовую ветку: %w)", mainRoot, mainBranch, baseErr)
		}
		if normalizedBase == "" || mainBranch != normalizedBase {
			return fmt.Errorf("основной worktree %s находится на ветке %q (ожидалась базовая ветка %q)", mainRoot, mainBranch, normalizedBase)
		}
		if dirtyMain, err := GitStatus(ctx, mainRoot); err != nil {
			return err
		} else if realDirtyMain := filterUntrackedHarnessDirs(dirtyMain); len(realDirtyMain) > 0 {
			return fmt.Errorf("основной worktree %s содержит незакоммиченные изменения (%d); очистите его перед слиянием", mainRoot, len(realDirtyMain))
		}
		return nil
	}(); err != nil {
		return nil, err
	}
	return &finishMergeTarget{
		branch:     branch,
		mainRoot:   mainRoot,
		mainBranch: mainBranch,
	}, nil
}

func preflightFinishMergeConflicts(ctx context.Context, absDir string, target *finishMergeTarget, isActive bool) error {
	if target == nil {
		return nil
	}
	mainRef, err := GitHeadSHA(ctx, target.mainRoot)
	if err != nil {
		return fmt.Errorf("определение HEAD основного worktree %s перед слиянием: %w", target.mainRoot, err)
	}
	mainRef = strings.TrimSpace(mainRef)
	if mainRef == "" {
		mainRef = target.mainBranch
	}
	headRef, err := GitHeadSHA(ctx, absDir)
	if err != nil {
		return fmt.Errorf("определение HEAD worktree %s перед слиянием: %w", absDir, err)
	}
	headRef = strings.TrimSpace(headRef)
	if headRef == "" {
		headRef = target.branch
	}
	if isGitAncestor(ctx, target.mainRoot, headRef, mainRef) {
		return nil
	}
	mtRes, mtErr := GitMergeTreeCheckRefs(ctx, target.mainRoot, mainRef, headRef)
	if mtErr != nil {
		if isActive {
			return fmt.Errorf("предпроверка слияния %s в %s до архивации: %w", target.branch, target.mainBranch, mtErr)
		}
		return fmt.Errorf("предпроверка слияния %s перед слиянием в %s: %w", target.branch, target.mainBranch, mtErr)
	}
	if mtRes.Clean {
		return nil
	}
	resolvedSpecs, semanticErr := tryResolveSemanticSpecMergeForRefs(ctx, target.mainRoot, mainRef, headRef, mtRes.ConflictFiles)
	if semanticErr != nil {
		if isActive {
			return fmt.Errorf("конфликт слияния ветки %s в %s обнаружен до архивации OpenSpec (архивация не выполнена, ветка, сессия и основной worktree %s оставлены без изменений): %w; для разрешения выполните `ctx agent merge-sync --dir %s`", target.branch, target.mainBranch, target.mainRoot, semanticErr, absDir)
		}
		return fmt.Errorf("конфликт слияния ветки %s перед слиянием в %s (ветка, сессия и основной worktree %s оставлены без изменений): %w; для разрешения выполните `ctx agent merge-sync --dir %s`", target.branch, target.mainBranch, target.mainRoot, semanticErr, absDir)
	}
	if len(resolvedSpecs) > 0 {
		return nil
	}
	conflictDetail := strings.Join(mtRes.ConflictFiles, ", ")
	if conflictDetail == "" {
		conflictDetail = strings.TrimSpace(mtRes.Output)
	}
	if isActive {
		return fmt.Errorf("конфликт слияния ветки %s в %s обнаружен до архивации OpenSpec (конфликтующие файлы: %s; архивация не выполнена, ветка, сессия и основной worktree %s оставлены без изменений); для безопасного разрешения выполните `ctx agent merge-sync --dir %s`", target.branch, target.mainBranch, conflictDetail, target.mainRoot, absDir)
	}
	return fmt.Errorf("конфликт слияния ветки %s перед слиянием в %s (конфликтующие файлы: %s; ветка, сессия и основной worktree %s оставлены без изменений); для безопасного разрешения выполните `ctx agent merge-sync --dir %s`", target.branch, target.mainBranch, conflictDetail, target.mainRoot, absDir)
}

func validateArchivedFinishCommitAllowed(ctx context.Context, absDir, change string, sess *harness.SessionBinding, dirty []GitFileStatus, branch string) error {
	if sess != nil && sess.Phase == contracts.PhaseSpec {
		if slug := strings.TrimSpace(sess.SpecSlug); slug != "" {
			return fmt.Errorf("нельзя коммитить через архивное изменение %q: worktree привязан к активной спецификации %q в фазе spec", change, slug)
		}
		if activeChanges, err := ListOpenSpecChanges(absDir); err == nil && len(activeChanges) > 0 {
			return fmt.Errorf("нельзя коммитить через архивное изменение %q: в worktree в фазе spec есть незаархивированное изменение %q", change, activeChanges[0].Name)
		}
	}
	if !wasArchivedInCurrentWorktreeOrBranch(ctx, absDir, change, dirty, branch) {
		return fmt.Errorf("архивное изменение %q не относится к текущему worktree/ветке; нельзя использовать исторический архив из main для коммита", change)
	}
	return nil
}

func wasArchivedInCurrentWorktreeOrBranch(ctx context.Context, absDir, change string, dirty []GitFileStatus, branch string) bool {
	archiveDirs := findArchivedLocalOpenSpecDirs(absDir, change)
	if len(archiveDirs) == 0 {
		return false
	}
	prefixes := make([]string, 0, len(archiveDirs))
	for _, d := range archiveDirs {
		prefixes = append(prefixes, "openspec/changes/archive/"+d)
	}
	matchesArchive := func(p string) bool {
		slash := strings.TrimPrefix(filepath.ToSlash(p), "./")
		for _, pref := range prefixes {
			if slash == pref || strings.HasPrefix(slash, pref+"/") {
				return true
			}
		}
		return false
	}
	for _, entry := range dirty {
		if matchesArchive(entry.Path) {
			return true
		}
	}
	headSHA, err := GitHeadSHA(ctx, absDir)
	if err != nil || headSHA == "" {
		return false
	}
	baseRef, baseSHA := resolveArchiveMergeBase(ctx, absDir)
	if baseSHA == "" {
		return false
	}
	if baseSHA != headSHA {
		out, _, err := runGit(ctx, absDir, "diff", "--name-only", "-z", baseSHA+"..HEAD", "--", "openspec/changes/archive")
		if err != nil || out == "" {
			return false
		}
		for p := range strings.SplitSeq(out, "\x00") {
			if p != "" && matchesArchive(p) {
				return true
			}
		}
		return false
	}

	// Ветка уже слита в main/master (baseSHA == headSHA): допускаем повтор только при чистом рабочем дереве,
	// чтобы безопасно довести прерванную синхронизацию или очистку без создания второго коммита.
	if len(filterUntrackedHarnessDirs(dirty)) > 0 {
		return false
	}
	if !isGitAncestor(ctx, absDir, "HEAD", baseRef) {
		return false
	}
	// 1. Сам коммит HEAD ветки (включая merge-коммиты с -m) добавил/обновил этот архив.
	if out, _, err := runGit(ctx, absDir, "diff-tree", "-m", "--no-commit-id", "--name-only", "-r", "--root", "-z", "HEAD", "--", "openspec/changes/archive"); err == nil && out != "" {
		for p := range strings.SplitSeq(out, "\x00") {
			if p != "" && matchesArchive(p) {
				return true
			}
		}
	}
	// 2. Если HEAD — merge-коммит разрешения конфликта (например git merge main), проверяем дельту HEAD^2..HEAD.
	if _, _, err := runGit(ctx, absDir, "rev-parse", "--verify", "--quiet", "HEAD^2"); err == nil {
		if out, _, diffErr := runGit(ctx, absDir, "diff", "--name-only", "-z", "HEAD^2..HEAD", "--", "openspec/changes/archive"); diffErr == nil && out != "" {
			for p := range strings.SplitSeq(out, "\x00") {
				if p != "" && matchesArchive(p) {
					return true
				}
			}
		}
	}
	// 3. Имя ветки соответствует slug изменения (например feat/<change>) и архив присутствует в HEAD.
	if branchSlugMatchesChange(branch, change) {
		return true
	}
	// 4. HEAD является вторым родителем merge-коммита в main/master (без ограничения по глубине истории).
	if out, _, err := runGit(ctx, absDir, "log", "--merges", "--ancestry-path", "--format=%H %P", headSHA+".."+baseRef); err == nil && out != "" {
		for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			mergeSHA, p1, p2 := fields[0], fields[1], fields[2]
			if p2 != headSHA {
				continue
			}
			diffOut, _, diffErr := runGit(ctx, absDir, "diff", "--name-only", "-z", p1+".."+mergeSHA, "--", "openspec/changes/archive")
			if diffErr != nil || diffOut == "" {
				continue
			}
			for p := range strings.SplitSeq(diffOut, "\x00") {
				if p != "" && matchesArchive(p) {
					return true
				}
			}
		}
	}
	return false
}

func resolveArchiveMergeBase(ctx context.Context, absDir string) (string, string) {
	candidates := make([]string, 0, 3)
	if resolved, err := ResolveBaseBranch(ctx, absDir, ""); err == nil {
		if ref := strings.TrimSpace(resolved); ref != "" {
			candidates = append(candidates, ref)
		}
	}
	for _, fb := range []string{"main", "master"} {
		if !slices.Contains(candidates, fb) {
			candidates = append(candidates, fb)
		}
	}
	for _, ref := range candidates {
		if out, _, err := runGit(ctx, absDir, "merge-base", "HEAD", ref); err == nil && strings.TrimSpace(out) != "" {
			return ref, strings.TrimSpace(out)
		}
	}
	return "", ""
}

func branchSlugMatchesChange(branch, change string) bool {
	b := strings.TrimSpace(branch)
	if b == "" || change == "" {
		return false
	}
	if b == change {
		return true
	}
	for _, prefix := range []string{"feat/", "fix/", "chore/"} {
		if strings.HasPrefix(b, prefix) && strings.TrimPrefix(b, prefix) == change {
			return true
		}
	}
	return false
}

func filterUntrackedHarnessDirs(items []GitFileStatus) []GitFileStatus {
	out := make([]GitFileStatus, 0, len(items))
	for _, it := range items {
		if it.Untracked && isHarnessArtifactPath(it.Path) {
			continue
		}
		out = append(out, it)
	}
	return out
}

func isHarnessArtifactPath(relSlash string) bool {
	p := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(relSlash), "./"))
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == ".git" {
			return true
		}
	}
	for _, prefix := range []string{".ctx", ".context", ".worktrees", ".codex", ".pi-go"} {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}
	return p == ".agents/hooks.json" || p == ".agents/mcp_config.json"
}

func isSensitiveCommitPath(relSlash string) bool {
	base := strings.ToLower(filepath.Base(relSlash))
	if base == ".env" || (strings.HasPrefix(base, ".env.") && base != ".env.example") {
		return true
	}
	if strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || base == "id_rsa" || base == "id_ed25519" || base == "credentials.json" {
		return true
	}
	return false
}

func isUnmergedGitCode(code string) bool {
	return strings.Contains(code, "U") || code == "AA" || code == "DD"
}

func validateFinishCommitPaths(absDir string, rawPaths []string) ([]string, error) {
	if len(rawPaths) == 0 {
		return nil, nil
	}
	realRoot, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return nil, fmt.Errorf("проверка корня worktree %s: %w", absDir, err)
	}
	seen := make(map[string]struct{}, len(rawPaths))
	out := make([]string, 0, len(rawPaths))
	visitedDirs := make(map[string]struct{})
	for _, raw := range rawPaths {
		linkRel, targetRel, targetAbs, targetIsDir, err := resolveFinishPathInsideWorktree(realRoot, raw)
		if err != nil {
			return nil, err
		}
		if err := rejectForbiddenFinishPath(linkRel); err != nil {
			return nil, err
		}
		if targetRel != linkRel {
			if err := rejectForbiddenFinishPath(targetRel); err != nil {
				return nil, fmt.Errorf("симлинк %q указывает на запрещенный путь %q: %w", linkRel, targetRel, err)
			}
		}
		if targetIsDir {
			if err := validateFinishDirNoForbidden(realRoot, linkRel, targetAbs, visitedDirs); err != nil {
				return nil, err
			}
		}
		if _, dup := seen[linkRel]; !dup {
			seen[linkRel] = struct{}{}
			out = append(out, linkRel)
		}
	}
	return out, nil
}

func rejectForbiddenFinishPath(relSlash string) error {
	if isHarnessArtifactPath(relSlash) {
		return fmt.Errorf("путь %q относится к служебным артефактам harness и запрещен для коммита", relSlash)
	}
	if isSensitiveCommitPath(relSlash) {
		return fmt.Errorf("путь %q относится к чувствительным файлам и запрещен для коммита", relSlash)
	}
	return nil
}

// resolveFinishPathInsideWorktree проверяет, что и сам путь (без раскрытия конечного симлинка),
// и конечная цель цепочки симлинков (включая битые симлинки) остаются внутри realRoot.
func resolveFinishPathInsideWorktree(realRoot, raw string) (linkRel, targetRel, targetAbs string, targetIsDir bool, err error) {
	if strings.TrimSpace(raw) == "" {
		return "", "", "", false, errors.New("путь --path не должен быть пустым")
	}
	cleaned := filepath.Clean(raw)
	if cleaned == "." {
		return "", "", "", false, errors.New("путь `.` запрещен в --path; укажите точные относительные пути файлов")
	}
	candidate := cleaned
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(realRoot, candidate)
	}
	candidate = filepath.Clean(candidate)

	// Разрешаем все родительские компоненты, сохраняя конечный сегмент (чтобы не подменять симлинк его целью).
	parentResolved, _, err := resolvePathFollowSymlinks(filepath.Dir(candidate), 40)
	if err != nil {
		return "", "", "", false, fmt.Errorf("не удалось разрешить путь %q: %w", raw, err)
	}
	linkAbs := filepath.Join(parentResolved, filepath.Base(candidate))
	linkRel, err = relStrictlyInsideRoot(realRoot, linkAbs, raw)
	if err != nil {
		return "", "", "", false, err
	}

	targetAbs, targetIsDir, err = resolvePathFollowSymlinks(linkAbs, 40)
	if err != nil {
		return "", "", "", false, fmt.Errorf("не удалось разрешить цель пути %q: %w", raw, err)
	}
	targetRel, err = relStrictlyInsideRoot(realRoot, targetAbs, raw)
	if err != nil {
		return "", "", "", false, err
	}
	return linkRel, targetRel, targetAbs, targetIsDir, nil
}

func relStrictlyInsideRoot(realRoot, targetAbs, displayRaw string) (string, error) {
	rel, err := filepath.Rel(realRoot, targetAbs)
	if err != nil {
		return "", fmt.Errorf("не удалось вычислить относительный путь %q: %w", displayRaw, err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("путь %q выходит за пределы worktree", displayRaw)
	}
	return filepath.ToSlash(rel), nil
}

// resolvePathFollowSymlinks последовательно проходит сегменты пути через os.Lstat и os.Readlink,
// гарантируя разрешение даже висячих (dangling) симлинков без тихого отката к родительскому каталогу.
func resolvePathFollowSymlinks(absPath string, maxHops int) (string, bool, error) {
	cur := filepath.Clean(absPath)
	hops := 0
	for {
		vol := filepath.VolumeName(cur)
		rest := cur[len(vol):]
		var prefix string
		if strings.HasPrefix(rest, string(filepath.Separator)) {
			prefix = vol + string(filepath.Separator)
			rest = strings.TrimPrefix(rest, string(filepath.Separator))
		} else {
			prefix = vol
		}
		parts := []string{}
		if rest != "" {
			parts = strings.Split(rest, string(filepath.Separator))
		}

		restarted := false
		isDir := false
		for i, part := range parts {
			if part == "" || part == "." {
				continue
			}
			next := filepath.Join(prefix, part)
			info, err := os.Lstat(next)
			if err != nil {
				if os.IsNotExist(err) {
					tail := filepath.Join(parts[i:]...)
					return filepath.Clean(filepath.Join(prefix, tail)), false, nil
				}
				return "", false, err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				hops++
				if hops > maxHops {
					return "", false, fmt.Errorf("слишком много переходов по симлинкам для %q", absPath)
				}
				linkTarget, err := os.Readlink(next)
				if err != nil {
					return "", false, err
				}
				var newBase string
				if filepath.IsAbs(linkTarget) {
					newBase = linkTarget
				} else {
					newBase = filepath.Join(prefix, linkTarget)
				}
				if i+1 < len(parts) {
					cur = filepath.Clean(filepath.Join(newBase, filepath.Join(parts[i+1:]...)))
				} else {
					cur = filepath.Clean(newBase)
				}
				restarted = true
				break
			}
			prefix = next
			isDir = info.IsDir()
		}
		if !restarted {
			return filepath.Clean(prefix), isDir, nil
		}
	}
}

func validateFinishDirNoForbidden(realRoot, dirRel, dirAbs string, visitedDirs map[string]struct{}) error {
	if _, seen := visitedDirs[dirAbs]; seen {
		return nil
	}
	visitedDirs[dirAbs] = struct{}{}
	return filepath.WalkDir(dirAbs, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == dirAbs {
			return nil
		}
		rel, err := filepath.Rel(realRoot, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if isHarnessArtifactPath(relSlash) {
			return fmt.Errorf("каталог %q содержит запрещенный служебный артефакт harness %q; укажите точные пути файлов через --path", dirRel, relSlash)
		}
		if isSensitiveCommitPath(relSlash) {
			return fmt.Errorf("каталог %q содержит запрещенный чувствительный файл %q; укажите точные пути файлов через --path", dirRel, relSlash)
		}
		if d.Type()&os.ModeSymlink != 0 {
			_, targetRel, targetAbs, targetIsDir, err := resolveFinishPathInsideWorktree(realRoot, path)
			if err != nil {
				return fmt.Errorf("каталог %q содержит симлинк %q за пределы worktree: %w", dirRel, relSlash, err)
			}
			if isHarnessArtifactPath(targetRel) {
				return fmt.Errorf("каталог %q содержит симлинк %q на запрещенный артефакт harness %q", dirRel, relSlash, targetRel)
			}
			if isSensitiveCommitPath(targetRel) {
				return fmt.Errorf("каталог %q содержит симлинк %q на запрещенный чувствительный файл %q", dirRel, relSlash, targetRel)
			}
			if targetIsDir {
				if err := validateFinishDirNoForbidden(realRoot, dirRel, targetAbs, visitedDirs); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func checkForbiddenGitEntries(absDir string, dirty []GitFileStatus, explicitPaths []string) error {
	for _, entry := range dirty {
		if isUnmergedGitCode(entry.Code) {
			return fmt.Errorf("в worktree обнаружен неразрешенный конфликт слияния (%s) для %q; разрешите конфликты перед финализацией", entry.Code, entry.Path)
		}
	}
	realRoot, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return fmt.Errorf("проверка корня worktree %s: %w", absDir, err)
	}
	visitedDirs := make(map[string]struct{})
	checkFSPath := func(relSlash string) error {
		return validateFinishWorktreeEntryPath(realRoot, relSlash, visitedDirs)
	}

	for _, entry := range dirty {
		if !entry.Staged {
			continue
		}
		for _, p := range entryAffectedPaths(entry) {
			if isHarnessArtifactPath(p) {
				return fmt.Errorf("в индексе git обнаружен запрещенный служебный файл harness %q; уберите его из индекса перед коммитом", p)
			}
			if isSensitiveCommitPath(p) {
				return fmt.Errorf("в индексе git обнаружен запрещенный чувствительный файл %q; уберите его из индекса перед коммитом", p)
			}
		}
	}

	if len(explicitPaths) == 0 {
		for _, entry := range filterUntrackedHarnessDirs(dirty) {
			for _, p := range entryAffectedPaths(entry) {
				if isHarnessArtifactPath(p) {
					return fmt.Errorf("в рабочем дереве обнаружен запрещенный служебный файл harness %q; уберите его перед коммитом", p)
				}
				if isSensitiveCommitPath(p) {
					return fmt.Errorf("в рабочем дереве обнаружен запрещенный чувствительный файл %q; уберите его перед коммитом или укажите безопасные пути через --path", p)
				}
				if err := checkFSPath(p); err != nil {
					return err
				}
			}
		}
		return nil
	}

	for _, entry := range dirty {
		for _, p := range entryAffectedPaths(entry) {
			if !matchesAnyExplicitPath(p, explicitPaths) {
				continue
			}
			if isHarnessArtifactPath(p) {
				return fmt.Errorf("указанный --path охватывает запрещенный служебный файл harness %q", p)
			}
			if isSensitiveCommitPath(p) {
				return fmt.Errorf("указанный --path охватывает запрещенный чувствительный файл %q", p)
			}
			if err := checkFSPath(p); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateFinishWorktreeEntryPath(realRoot, relSlash string, visitedDirs map[string]struct{}) error {
	p := strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(relSlash), "./"), "/")
	if p == "" {
		return nil
	}
	full := filepath.Join(realRoot, filepath.FromSlash(p))
	info, err := os.Lstat(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		linkRel, targetRel, targetAbs, targetIsDir, err := resolveFinishPathInsideWorktree(realRoot, p)
		if err != nil {
			return fmt.Errorf("симлинк %q выходит за пределы worktree: %w", p, err)
		}
		if err := rejectForbiddenFinishPath(targetRel); err != nil {
			return fmt.Errorf("симлинк %q указывает на запрещенный путь %q: %w", linkRel, targetRel, err)
		}
		if targetIsDir {
			if err := validateFinishDirNoForbidden(realRoot, linkRel, targetAbs, visitedDirs); err != nil {
				return err
			}
		}
		return nil
	}
	if info.IsDir() {
		if _, gitErr := os.Lstat(filepath.Join(full, ".git")); gitErr == nil {
			return fmt.Errorf("в рабочем дереве обнаружен вложенный git-репозиторий %q; уберите его перед коммитом", p)
		}
		if err := validateFinishDirNoForbidden(realRoot, p, full, visitedDirs); err != nil {
			return err
		}
	}
	return nil
}

func preflightFinishCommit(absDir string, dirty []GitFileStatus, explicitPaths []string, isActive, mergeRequested bool) error {
	if err := checkForbiddenGitEntries(absDir, dirty, explicitPaths); err != nil {
		return err
	}
	if len(explicitPaths) == 0 {
		return nil
	}
	// Всегда проверяем частичные переименования и валидность сопоставления --path ДО архивации.
	var anyMatched bool
	for _, entry := range dirty {
		matched, err := matchEntryAgainstExplicitPaths(entry, explicitPaths)
		if err != nil {
			return err
		}
		if matched {
			anyMatched = true
		}
	}
	// Проверяем согласованность частичного --path и --merge до архивации.
	if mergeRequested {
		if isActive && !matchesAnyExplicitPath("openspec", explicitPaths) {
			return errors.New("при --merge для активного изменения OpenSpec флаг --path оставит незакоммиченными файлы архивации openspec/; уберите --path для коммита всех проверенных файлов или закоммитьте без --merge")
		}
		for _, entry := range filterUntrackedHarnessDirs(dirty) {
			matched, err := matchEntryAgainstExplicitPaths(entry, explicitPaths)
			if err != nil {
				return err
			}
			if !matched {
				return fmt.Errorf("при --merge с флагом --path в worktree останутся незакоммиченные изменения (%q); уберите --path или закоммитьте без --merge", entry.Path)
			}
		}
		return nil
	}
	if !anyMatched {
		if !isActive {
			return errors.New("указанные --path не содержат изменений для коммита")
		}
		canMatchArchive := matchesAnyExplicitPath("openspec", explicitPaths)
		if !canMatchArchive {
			for _, exp := range explicitPaths {
				if strings.HasPrefix(exp, "openspec/") {
					canMatchArchive = true
					break
				}
			}
		}
		if !canMatchArchive {
			return errors.New("указанные --path не содержат изменений для коммита")
		}
	}
	return nil
}

func matchEntryAgainstExplicitPaths(entry GitFileStatus, explicitPaths []string) (bool, error) {
	isRename := strings.Contains(entry.Code, "R")
	isCopy := strings.Contains(entry.Code, "C")
	if isRename {
		matchNew := matchesAnyExplicitPath(entry.Path, explicitPaths)
		matchOld := entry.OrigPath != "" && matchesAnyExplicitPath(entry.OrigPath, explicitPaths)
		if matchNew != matchOld {
			return false, fmt.Errorf("переименование %q -> %q нельзя коммитить частично через --path; укажите оба пути или уберите --path", entry.OrigPath, entry.Path)
		}
		return matchNew && matchOld, nil
	}
	if isCopy {
		return matchesAnyExplicitPath(entry.Path, explicitPaths), nil
	}
	return matchesAnyExplicitPath(entry.Path, explicitPaths), nil
}
