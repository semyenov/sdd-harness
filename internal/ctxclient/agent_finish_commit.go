package ctxclient

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

func commitFinishChanges(ctx context.Context, absDir, message string, explicitPaths []string, allowedPaths map[string]struct{}, savedSnap *ReviewSnapshot, verifiedEntries map[string]ReviewSnapshotEntry, allowAlreadyClean bool) (bool, string, []string, error) {
	dirty, err := GitStatus(ctx, absDir)
	if err != nil {
		return false, "", nil, err
	}
	if err := checkForbiddenGitEntries(absDir, dirty, explicitPaths); err != nil {
		return false, "", nil, err
	}
	if savedSnap != nil && len(verifiedEntries) > 0 {
		if err := verifyNonArchiveEntriesUnchanged(ctx, absDir, savedSnap, verifiedEntries); err != nil {
			return false, "", nil, err
		}
	}

	preStaged := make(map[string]struct{})
	for _, entry := range dirty {
		if entry.Staged {
			for _, p := range entryAffectedPaths(entry) {
				preStaged[strings.TrimPrefix(p, "./")] = struct{}{}
			}
		}
	}

	if len(explicitPaths) > 0 {
		var pathsToStage []string
		stageSeen := make(map[string]struct{})
		var commitSpecs []string
		specSeen := make(map[string]struct{})
		var matchedCount int

		for _, entry := range dirty {
			matched, err := matchEntryAgainstExplicitPaths(entry, explicitPaths)
			if err != nil {
				return false, "", nil, err
			}
			if !matched {
				continue
			}
			if allowedPaths != nil {
				for _, p := range entryAffectedPaths(entry) {
					norm := strings.TrimPrefix(p, "./")
					if _, ok := allowedPaths[norm]; !ok {
						return false, "", nil, fmt.Errorf("путь %q отсутствует в проверенном снимке ревью и производных файлах архива; повторите `ctx agent diff`", norm)
					}
				}
			}
			matchedCount++
			for _, p := range entryAffectedPaths(entry) {
				if _, ok := specSeen[p]; !ok {
					specSeen[p] = struct{}{}
					commitSpecs = append(commitSpecs, p)
				}
			}
			if entry.Unstaged || entry.Untracked {
				if _, ok := stageSeen[entry.Path]; !ok {
					stageSeen[entry.Path] = struct{}{}
					pathsToStage = append(pathsToStage, entry.Path)
				}
			}
		}
		if matchedCount == 0 {
			if allowAlreadyClean && len(filterUntrackedHarnessDirs(dirty)) == 0 {
				return false, "", nil, nil
			}
			return false, "", nil, errors.New("указанные --path не содержат изменений для коммита")
		}
		newlyStaged := subtractStagedPaths(pathsToStage, preStaged)
		if len(pathsToStage) > 0 {
			addArgs := append([]string{"--literal-pathspecs", "add", "--"}, pathsToStage...)
			if _, stderr, err := runGit(ctx, absDir, addArgs...); err != nil {
				_ = rollbackStagedPaths(ctx, absDir, newlyStaged)
				return false, "", nil, fmt.Errorf("git add: %w: %s", err, strings.TrimSpace(stderr))
			}
		}
		// Определяем фактические пути в индексе после git add (отсекая схлопнувшиеся AD-записи).
		cachedSpecs, err := gitStagedMatchingPaths(ctx, absDir, commitSpecs)
		if err != nil {
			_ = rollbackStagedPaths(ctx, absDir, newlyStaged)
			return false, "", nil, err
		}
		if len(cachedSpecs) == 0 {
			_ = rollbackStagedPaths(ctx, absDir, newlyStaged)
			if allowAlreadyClean {
				if dirtyNow, stErr := GitStatus(ctx, absDir); stErr == nil && len(filterUntrackedHarnessDirs(dirtyNow)) == 0 {
					return false, "", nil, nil
				}
			}
			return false, "", nil, errors.New("указанные --path не содержат изменений для коммита")
		}
		commitArgs := append([]string{"--literal-pathspecs", "commit", "-m", message, "--"}, cachedSpecs...)
		if stdout, stderr, err := runGit(ctx, absDir, commitArgs...); err != nil {
			return false, "", nil, formatCommitFailureWithRollback(ctx, absDir, newlyStaged, err, stdout, stderr)
		}
		sha, err := GitHeadSHA(ctx, absDir)
		if err != nil {
			return false, "", nil, err
		}
		committedFiles, _ := gitCommittedFiles(ctx, absDir, sha)
		return true, sha, committedFiles, nil
	}

	realDirty := filterUntrackedHarnessDirs(dirty)
	if len(realDirty) == 0 {
		if allowAlreadyClean {
			return false, "", nil, nil
		}
		return false, "", nil, fmt.Errorf("в worktree %s нет изменений для коммита", absDir)
	}

	var pathsToStage []string
	stageSeen := make(map[string]struct{})
	var commitSpecs []string
	specSeen := make(map[string]struct{})
	for _, entry := range realDirty {
		if allowedPaths != nil {
			for _, p := range entryAffectedPaths(entry) {
				norm := strings.TrimPrefix(p, "./")
				if _, ok := allowedPaths[norm]; !ok {
					return false, "", nil, fmt.Errorf("непроверенный путь %q появился вне снимка ревью и производных файлов архива; повторите `ctx agent diff`", norm)
				}
			}
		}
		for _, p := range entryAffectedPaths(entry) {
			if _, ok := specSeen[p]; !ok {
				specSeen[p] = struct{}{}
				commitSpecs = append(commitSpecs, p)
			}
		}
		if entry.Unstaged || entry.Untracked {
			if entry.Path != "" {
				if _, ok := stageSeen[entry.Path]; !ok {
					stageSeen[entry.Path] = struct{}{}
					pathsToStage = append(pathsToStage, entry.Path)
				}
			}
		}
	}
	newlyStaged := subtractStagedPaths(pathsToStage, preStaged)
	if len(pathsToStage) > 0 {
		addArgs := append([]string{"--literal-pathspecs", "add", "--"}, pathsToStage...)
		if _, stderr, err := runGit(ctx, absDir, addArgs...); err != nil {
			_ = rollbackStagedPaths(ctx, absDir, newlyStaged)
			return false, "", nil, fmt.Errorf("git add: %w: %s", err, strings.TrimSpace(stderr))
		}
	}
	cachedSpecs, err := gitStagedMatchingPaths(ctx, absDir, commitSpecs)
	if err != nil {
		_ = rollbackStagedPaths(ctx, absDir, newlyStaged)
		return false, "", nil, err
	}
	if len(cachedSpecs) == 0 {
		_ = rollbackStagedPaths(ctx, absDir, newlyStaged)
		if allowAlreadyClean {
			if dirtyNow, stErr := GitStatus(ctx, absDir); stErr == nil && len(filterUntrackedHarnessDirs(dirtyNow)) == 0 {
				return false, "", nil, nil
			}
		}
		return false, "", nil, fmt.Errorf("в worktree %s нет изменений для коммита", absDir)
	}
	commitArgs := append([]string{"--literal-pathspecs", "commit", "-m", message, "--"}, cachedSpecs...)
	if stdout, stderr, err := runGit(ctx, absDir, commitArgs...); err != nil {
		return false, "", nil, formatCommitFailureWithRollback(ctx, absDir, newlyStaged, err, stdout, stderr)
	}
	sha, err := GitHeadSHA(ctx, absDir)
	if err != nil {
		return false, "", nil, err
	}
	committedFiles, _ := gitCommittedFiles(ctx, absDir, sha)
	return true, sha, committedFiles, nil
}

func gitStagedMatchingPaths(ctx context.Context, absDir string, commitSpecs []string) ([]string, error) {
	if len(commitSpecs) == 0 {
		return nil, nil
	}
	args := append([]string{"--literal-pathspecs", "diff", "--cached", "--name-only", "-z", "--"}, commitSpecs...)
	out, stderr, err := runGit(ctx, absDir, args...)
	if err != nil {
		return nil, fmt.Errorf("git diff --cached: %w: %s", err, strings.TrimSpace(stderr))
	}
	var actual []string
	seen := make(map[string]struct{})
	for p := range strings.SplitSeq(out, "\x00") {
		if p == "" {
			continue
		}
		norm := filepath.ToSlash(p)
		if _, dup := seen[norm]; !dup {
			seen[norm] = struct{}{}
			actual = append(actual, norm)
		}
	}
	return actual, nil
}

func clearArchivedStagedAddDeletes(ctx context.Context, absDir, change string, postDirty []GitFileStatus) error {
	activePrefix := "openspec/changes/" + change + "/"
	var resetPaths []string
	seen := make(map[string]struct{})
	addPath := func(p string) {
		if p == "" {
			return
		}
		if _, dup := seen[p]; !dup {
			seen[p] = struct{}{}
			resetPaths = append(resetPaths, p)
		}
	}
	for _, entry := range postDirty {
		if entry.Code != "AD" && entry.Code != "MD" && entry.Code != "RD" && entry.Code != "CD" {
			continue
		}
		norm := strings.TrimPrefix(filepath.ToSlash(entry.Path), "./")
		if !strings.HasPrefix(norm, activePrefix) {
			continue
		}
		if entry.Code == "RD" {
			for _, p := range entryAffectedPaths(entry) {
				addPath(p)
			}
		} else {
			addPath(entry.Path)
		}
	}
	if len(resetPaths) == 0 {
		return nil
	}
	args := append([]string{"--literal-pathspecs", "reset", "-q", "HEAD", "--"}, resetPaths...)
	if _, stderr, err := runGit(ctx, absDir, args...); err != nil {
		return fmt.Errorf("очистка перенесенных в архив записей индекса: %w: %s", err, strings.TrimSpace(stderr))
	}
	return nil
}

func verifyNonArchiveEntriesUnchanged(ctx context.Context, absDir string, savedSnap *ReviewSnapshot, verifiedEntries map[string]ReviewSnapshotEntry) error {
	if savedSnap == nil {
		return nil
	}
	curBranch, err := GitCurrentBranch(ctx, absDir)
	if err != nil {
		return err
	}
	if curBranch != savedSnap.Branch {
		return fmt.Errorf("состояние отличается от рассмотренного снимка ревью: ветка изменилась (была %q, стала %q); повторите `ctx agent diff`", savedSnap.Branch, curBranch)
	}
	curHead, err := GitHeadSHA(ctx, absDir)
	if err != nil {
		return err
	}
	if curHead != savedSnap.HeadSHA {
		return fmt.Errorf("состояние отличается от рассмотренного снимка ревью: HEAD изменился (был %s, стал %s); повторите `ctx agent diff`", shortHexPrefix(savedSnap.HeadSHA), shortHexPrefix(curHead))
	}
	for p, expected := range verifiedEntries {
		actual, err := inspectSnapshotEntry(ctx, absDir, p)
		if err != nil {
			return err
		}
		if err := compareSnapshotEntry(expected, actual); err != nil {
			return err
		}
	}
	return nil
}

func subtractStagedPaths(paths []string, preStaged map[string]struct{}) []string {
	var out []string
	for _, p := range paths {
		norm := strings.TrimPrefix(filepath.ToSlash(p), "./")
		if _, existed := preStaged[norm]; !existed {
			out = append(out, p)
		}
	}
	return out
}

func rollbackStagedPaths(ctx context.Context, absDir string, newlyStaged []string) error {
	if len(newlyStaged) == 0 {
		return nil
	}
	args := append([]string{"--literal-pathspecs", "reset", "-q", "HEAD", "--"}, newlyStaged...)
	if _, stderr, err := runGit(ctx, absDir, args...); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr))
	}
	return nil
}

func formatCommitFailureWithRollback(ctx context.Context, absDir string, newlyStaged []string, commitErr error, stdout, stderr string) error {
	rbErr := rollbackStagedPaths(ctx, absDir, newlyStaged)
	if rbErr != nil {
		return fmt.Errorf("git commit (ВНИМАНИЕ: откат индекса не удался: %w; правки рабочего дерева сохранены): %w: %s", rbErr, commitErr, combineGitOutput(stdout, stderr))
	}
	return fmt.Errorf("git commit (индекс очищен от добавленных командой путей, правки сохранены): %w: %s", commitErr, combineGitOutput(stdout, stderr))
}

func combineGitOutput(stdout, stderr string) string {
	s1 := strings.TrimSpace(stderr)
	s2 := strings.TrimSpace(stdout)
	switch {
	case s1 != "" && s2 != "":
		return s1 + "\n" + s2
	case s1 != "":
		return s1
	default:
		return s2
	}
}

func snapshotOpenSpecSpecsHashes(absDir string) map[string]string {
	specsRoot := filepath.Join(absDir, "openspec", "specs")
	hashes := make(map[string]string)
	_ = filepath.WalkDir(specsRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil //nolint:nilerr // skip unreadable entries during best-effort hash snapshot
		}
		rel, relErr := filepath.Rel(absDir, path)
		if relErr != nil {
			return nil //nolint:nilerr // skip non-relative paths during best-effort hash snapshot
		}
		if sum, hErr := hashFileSHA256(path); hErr == nil {
			hashes[filepath.ToSlash(rel)] = sum
		}
		return nil
	})
	return hashes
}

func collectArchiveDerivedPaths(absDir, change, archiveDir string, preSpecHashes map[string]string, postDirty []GitFileStatus) []string {
	activePrefix := "openspec/changes/" + change + "/"
	var archivePrefix string
	if archiveDir != "" {
		if rel, err := filepath.Rel(absDir, canonicalPath(archiveDir)); err == nil && !strings.HasPrefix(rel, "..") {
			archivePrefix = strings.TrimSuffix(filepath.ToSlash(rel), "/") + "/"
		}
	}
	var out []string
	seen := make(map[string]struct{})
	add := func(p string) {
		norm := strings.TrimPrefix(filepath.ToSlash(p), "./")
		if norm == "" {
			return
		}
		if _, ok := seen[norm]; !ok {
			seen[norm] = struct{}{}
			out = append(out, norm)
		}
	}
	for _, entry := range filterUntrackedHarnessDirs(postDirty) {
		for _, p := range entryAffectedPaths(entry) {
			norm := strings.TrimPrefix(p, "./")
			if strings.HasPrefix(norm, activePrefix) {
				add(norm)
				continue
			}
			if archivePrefix != "" && strings.HasPrefix(norm, archivePrefix) {
				add(norm)
				continue
			}
			if strings.HasPrefix(norm, "openspec/specs/") {
				full := filepath.Join(absDir, filepath.FromSlash(norm))
				curHash, err := hashFileSHA256(full)
				if err != nil {
					if prev, existed := preSpecHashes[norm]; existed && prev != "" {
						add(norm)
					}
					continue
				}
				if prev, existed := preSpecHashes[norm]; !existed || prev != curHash {
					add(norm)
				}
			}
		}
	}
	return out
}

func buildPostArchiveSnapshot(ctx context.Context, absDir string, allowedPaths map[string]struct{}, parentSHA string) (*ReviewSnapshot, error) {
	branch, err := GitCurrentBranch(ctx, absDir)
	if err != nil {
		return nil, err
	}
	headSHA, err := GitHeadSHA(ctx, absDir)
	if err != nil {
		return nil, err
	}
	status, err := GitStatus(ctx, absDir)
	if err != nil {
		return nil, err
	}
	if allowedPaths != nil {
		filtered := make([]GitFileStatus, 0, len(status))
		for _, entry := range filterUntrackedHarnessDirs(status) {
			keep := true
			for _, p := range entryAffectedPaths(entry) {
				if _, ok := allowedPaths[strings.TrimPrefix(p, "./")]; !ok {
					keep = false
					break
				}
			}
			if keep {
				filtered = append(filtered, entry)
			}
		}
		status = filtered
	}
	return buildReviewSnapshotFromStatus(ctx, absDir, branch, headSHA, status, parentSHA)
}

func gitCommittedFiles(ctx context.Context, absDir, sha string) ([]string, error) {
	out, stderr, err := runGit(ctx, absDir, "diff-tree", "--no-commit-id", "--name-only", "-r", "--root", "-z", sha)
	if err != nil {
		return nil, fmt.Errorf("git diff-tree: %w: %s", err, strings.TrimSpace(stderr))
	}
	var files []string
	for item := range strings.SplitSeq(out, "\x00") {
		if item != "" {
			files = append(files, filepath.ToSlash(item))
		}
	}
	sort.Strings(files)
	return files, nil
}

func matchesAnyExplicitPath(candidate string, explicitPaths []string) bool {
	p := strings.TrimPrefix(filepath.ToSlash(candidate), "./")
	for _, exp := range explicitPaths {
		if p == exp || strings.HasPrefix(p, exp+"/") {
			return true
		}
	}
	return false
}

func nonEmptyPaths(paths ...string) []string {
	var out []string
	for _, p := range paths {
		if p != "" {
			out = append(out, filepath.ToSlash(p))
		}
	}
	return out
}
