package ctxclient

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// MergeSyncOptions задает параметры безопасной синхронизации базовой ветки (main/master)
// в связанный worktree ветки фичи через `ctx agent merge-sync`.
type MergeSyncOptions struct {
	WorktreeDir string
	BaseRef     string
	Continue    bool
	Abort       bool
}

// MergeSyncResult описывает исход операции `ctx agent merge-sync`.
type MergeSyncResult struct {
	WorktreeDir         string   `json:"worktree_dir"`
	Branch              string   `json:"branch"`
	BaseRef             string   `json:"base_ref,omitempty"`
	Status              string   `json:"status"` // up_to_date | merged | conflicts | aborted
	CommitSHA           string   `json:"commit_sha,omitempty"`
	ConflictFiles       []string `json:"conflict_files,omitempty"`
	ResolvedSpecs       []string `json:"resolved_specs,omitempty"`
	SwitchedToImplement bool     `json:"switched_to_implement,omitempty"`
	NextStep            string   `json:"next_step,omitempty"`
}

// MergeSyncWorktree безопасно сливает базовую ветку (main/master) в связанный worktree фичи,
// автоматически разрешая чистые семантические конфликты в openspec/specs/*/spec.md,
// и поддерживает --continue (с проверкой маркеров конфликта) и --abort.
// Всегда отклоняет запуск в main/master, detached HEAD или основном корне репозитория.
func MergeSyncWorktree(ctx context.Context, opts MergeSyncOptions) (*MergeSyncResult, error) {
	if opts.Continue && opts.Abort {
		return nil, errors.New("флаги --continue и --abort взаимоисключающие")
	}

	dir := strings.TrimSpace(opts.WorktreeDir)
	if dir == "" {
		dir = "."
	}
	absDir := canonicalPath(dir)
	if topOut, _, topErr := runGit(ctx, absDir, "rev-parse", "--show-toplevel"); topErr == nil {
		if top := strings.TrimSpace(topOut); top != "" {
			absDir = canonicalPath(top)
		}
	}

	branch, err := GitCurrentBranch(ctx, absDir)
	if err != nil {
		return nil, fmt.Errorf("определение текущей ветки в %s: %w", absDir, err)
	}
	if branch == "" || branch == "HEAD" || branch == "DETACHED" {
		return nil, fmt.Errorf("merge-sync запрещен в detached HEAD (%s)", absDir)
	}
	if branch == "main" || branch == "master" {
		return nil, fmt.Errorf("merge-sync запрещен в основной ветке %q (%s); запускайте команду только в связанном worktree ветки фичи", branch, absDir)
	}

	if wts, wtErr := ListWorktrees(ctx, absDir, ""); wtErr == nil {
		for _, wt := range wts {
			if wt.IsMain && canonicalPath(wt.Path) == absDir {
				return nil, fmt.Errorf("merge-sync запрещен в основном корне репозитория %s; запускайте команду только в связанном worktree ветки фичи", absDir)
			}
		}
	}

	res := &MergeSyncResult{
		WorktreeDir: absDir,
		Branch:      branch,
	}

	if opts.Abort {
		if !gitHasMergeHead(ctx, absDir) {
			return nil, fmt.Errorf("в worktree %s нет активного слияния (MERGE_HEAD отсутствует)", absDir)
		}
		if stdout, stderr, abortErr := runGit(ctx, absDir, "merge", "--abort"); abortErr != nil {
			return nil, fmt.Errorf("git merge --abort: %w\n%s", abortErr, combineGitOutput(stdout, stderr))
		}
		res.Status = "aborted"
		return res, nil
	}

	if opts.Continue {
		if !gitHasMergeHead(ctx, absDir) {
			return nil, fmt.Errorf("в worktree %s нет активного слияния (MERGE_HEAD отсутствует)", absDir)
		}
		unmerged, err := collectUnmergedSyncPaths(ctx, absDir)
		if err != nil {
			return nil, err
		}
		filesToScan := collectContinueConflictCheckPaths(ctx, absDir, unmerged)
		var withMarkers []string
		for _, p := range filesToScan {
			full := filepath.Join(absDir, filepath.FromSlash(p))
			hasMarkers, checkErr := fileHasConflictMarkers(full)
			if checkErr != nil {
				return nil, fmt.Errorf("проверка маркеров конфликта в %s: %w", p, checkErr)
			}
			if hasMarkers {
				withMarkers = append(withMarkers, p)
			}
		}
		if len(withMarkers) > 0 {
			return nil, fmt.Errorf("в конфликтующих файлах остались неразрешенные маркеры конфликта (<<<<<<< / ======= / >>>>>>>): %s", strings.Join(withMarkers, ", "))
		}
		if len(unmerged) > 0 {
			addArgs := append([]string{"--literal-pathspecs", "add", "--"}, unmerged...)
			if stdout, stderr, addErr := runGit(ctx, absDir, addArgs...); addErr != nil {
				return nil, fmt.Errorf("git add разрешенных файлов: %w\n%s", addErr, combineGitOutput(stdout, stderr))
			}
		}
		remaining, err := gitUnmergedPaths(ctx, absDir)
		if err != nil {
			return nil, err
		}
		if len(remaining) > 0 {
			return nil, fmt.Errorf("остались неразрешенные unmerged-файлы: %s", strings.Join(remaining, ", "))
		}
		if stdout, stderr, cErr := runGit(ctx, absDir, "commit", "--no-edit"); cErr != nil {
			return nil, fmt.Errorf("git commit --no-edit: %w\n%s", cErr, combineGitOutput(stdout, stderr))
		}
		ClearReviewSnapshot(absDir)
		refreshMergeSyncBriefBestEffort(absDir)
		headSHA, _ := GitHeadSHA(ctx, absDir)
		res.Status = "merged"
		res.CommitSHA = headSHA
		return res, nil
	}

	// Режим запуска слияния (по умолчанию).
	if gitHasMergeHead(ctx, absDir) {
		return nil, fmt.Errorf("в worktree %s уже активно слияние (MERGE_HEAD); завершите его через `--continue` или отмените через `--abort`", absDir)
	}
	dirty, err := GitStatus(ctx, absDir)
	if err != nil {
		return nil, err
	}
	if realDirty := filterUntrackedHarnessDirs(dirty); len(realDirty) > 0 {
		return nil, fmt.Errorf("в worktree %s есть незакоммиченные изменения (%d); зафиксируйте или очистите их перед merge-sync", absDir, len(realDirty))
	}

	baseRef, err := resolveMergeSyncBaseRef(ctx, absDir, opts.BaseRef)
	if err != nil {
		return nil, err
	}
	res.BaseRef = baseRef

	if isGitAncestor(ctx, absDir, baseRef, "HEAD") {
		headSHA, _ := GitHeadSHA(ctx, absDir)
		res.Status = "up_to_date"
		res.CommitSHA = headSHA
		return res, nil
	}

	stdout, stderr, mergeErr := runGit(ctx, absDir, "merge", "--no-commit", "--no-ff", baseRef)
	unmerged, unmergedErr := gitUnmergedPaths(ctx, absDir)
	if unmergedErr != nil {
		return nil, unmergedErr
	}
	if mergeErr != nil && !gitHasMergeHead(ctx, absDir) && len(unmerged) == 0 {
		return nil, fmt.Errorf("git merge --no-commit --no-ff %s: %w\n%s", baseRef, mergeErr, combineGitOutput(stdout, stderr))
	}

	// Пытаемся автоматически разрешить чистые семантические конфликты в openspec/specs/<cap>/spec.md.
	var resolvedSpecs []string
	for _, p := range unmerged {
		capName, ok := openspec.ParseBaselineSpecCapability(p)
		if !ok {
			continue
		}
		baseText := gitShowOptional(ctx, absDir, ":1:"+p)
		oursText := gitShowOptional(ctx, absDir, ":2:"+p)
		theirsText := gitShowOptional(ctx, absDir, ":3:"+p)
		mRes, mErr := openspec.MergeBaselineSpec3Way(baseText, oursText, theirsText, capName)
		if mErr != nil || !mRes.Clean {
			continue
		}
		full := filepath.Join(absDir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, fmt.Errorf("создание каталога для %s: %w", p, err)
		}
		if err := os.WriteFile(full, []byte(mRes.Merged), 0o644); err != nil {
			return nil, fmt.Errorf("запись объединенной спецификации %s: %w", p, err)
		}
		if addOut, addErrOut, addErr := runGit(ctx, absDir, "--literal-pathspecs", "add", "--", p); addErr != nil {
			return nil, fmt.Errorf("git add %s: %w\n%s", p, addErr, combineGitOutput(addOut, addErrOut))
		}
		resolvedSpecs = append(resolvedSpecs, p)
	}
	res.ResolvedSpecs = resolvedSpecs

	remaining, err := gitUnmergedPaths(ctx, absDir)
	if err != nil {
		return nil, err
	}
	if len(remaining) > 0 {
		ClearReviewSnapshot(absDir)
		res.SwitchedToImplement = switchReviewToImplementForConflict(absDir)
		res.Status = "conflicts"
		res.ConflictFiles = remaining
		res.NextStep = fmt.Sprintf("Исправьте конфликты только в перечисленных файлах и выполните `ctx agent merge-sync --dir %s --continue` (или `--abort` для отката).", absDir)
		return res, nil
	}

	if cOut, cErrOut, cErr := runGit(ctx, absDir, "commit", "--no-edit"); cErr != nil {
		return nil, fmt.Errorf("git commit --no-edit: %w\n%s", cErr, combineGitOutput(cOut, cErrOut))
	}
	ClearReviewSnapshot(absDir)
	refreshMergeSyncBriefBestEffort(absDir)
	headSHA, _ := GitHeadSHA(ctx, absDir)
	res.Status = "merged"
	res.CommitSHA = headSHA
	return res, nil
}

func switchReviewToImplementForConflict(absDir string) bool {
	sess, err := LoadSessionBinding(absDir)
	if err != nil || sess == nil {
		return false
	}
	if sess.Phase != contracts.PhaseReview || strings.TrimSpace(sess.SpecSlug) == "" {
		return false
	}
	if _, err := UpdateWorktreePhaseWithSpec(absDir, contracts.PhaseImplement, sess.SpecSlug); err == nil {
		return true
	}
	sess.Phase = contracts.PhaseImplement
	sess.WorktreeRoot = absDir
	if saveErr := SaveSessionBinding(absDir, *sess); saveErr != nil {
		return false
	}
	_, _ = harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot:      absDir,
		SessionID:         sess.SessionID,
		Phase:             sess.Phase,
		SpecSlug:          sess.SpecSlug,
		SpecTitle:         sess.SpecTitle,
		SpecSHA256:        sess.SpecSHA256,
		LatestSeq:         sess.LastSeenSeq,
		TaskID:            sess.TaskID,
		TaskKey:           sess.TaskKey,
		TaskTitle:         sess.TaskTitle,
		TaskRepoName:      sess.TaskRepoName,
		TaskRepoRole:      sess.TaskRepoRole,
		TaskDocPath:       sess.TaskDocPath,
		TaskURI:           sess.TaskURI,
		PreserveMaterials: true,
	})
	return true
}

func refreshMergeSyncBriefBestEffort(absDir string) {
	sess, err := LoadSessionBinding(absDir)
	if err != nil || sess == nil {
		return
	}
	_, _ = harness.MaterializeContext(harness.BriefInput{
		WorktreeRoot:      absDir,
		SessionID:         sess.SessionID,
		Phase:             sess.Phase,
		SpecSlug:          sess.SpecSlug,
		SpecTitle:         sess.SpecTitle,
		SpecSHA256:        sess.SpecSHA256,
		LatestSeq:         sess.LastSeenSeq,
		TaskID:            sess.TaskID,
		TaskKey:           sess.TaskKey,
		TaskTitle:         sess.TaskTitle,
		TaskRepoName:      sess.TaskRepoName,
		TaskRepoRole:      sess.TaskRepoRole,
		TaskDocPath:       sess.TaskDocPath,
		TaskURI:           sess.TaskURI,
		PreserveMaterials: true,
	})
}

func resolveMergeSyncBaseRef(ctx context.Context, absDir, explicit string) (string, error) {
	if ref := strings.TrimSpace(explicit); ref != "" {
		if _, stderr, err := runGit(ctx, absDir, "rev-parse", "--verify", "--quiet", ref); err != nil {
			return "", fmt.Errorf("базовая ссылка %q не найдена: %w: %s", ref, err, strings.TrimSpace(stderr))
		}
		return ref, nil
	}
	for _, candidate := range []string{"main", "master"} {
		if _, _, err := runGit(ctx, absDir, "rev-parse", "--verify", "--quiet", candidate); err == nil {
			return candidate, nil
		}
	}
	return "", errors.New("не удалось автоматически определить базовую ветку (main или master); укажите --base <ref>")
}

func collectUnmergedSyncPaths(ctx context.Context, absDir string) ([]string, error) {
	seen := make(map[string]struct{})
	var out []string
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
	if status, err := GitStatus(ctx, absDir); err == nil {
		for _, entry := range status {
			if isUnmergedGitCode(entry.Code) {
				add(entry.Path)
			}
		}
	}
	if diffPaths, err := gitUnmergedPaths(ctx, absDir); err == nil {
		for _, p := range diffPaths {
			add(p)
		}
	}
	sort.Strings(out)
	return out, nil
}

func collectContinueConflictCheckPaths(ctx context.Context, absDir string, unmerged []string) []string {
	seen := make(map[string]struct{}, len(unmerged))
	out := make([]string, 0, len(unmerged))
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
	for _, p := range unmerged {
		add(p)
	}
	if stagedOut, _, err := runGit(ctx, absDir, "diff", "--cached", "--name-only", "--diff-filter=ACMR", "-z"); err == nil && stagedOut != "" {
		for _, item := range strings.Split(stagedOut, "\x00") {
			if item != "" {
				add(item)
			}
		}
	}
	sort.Strings(out)
	return out
}

func fileHasConflictMarkers(fullPath string) (bool, error) {
	f, err := os.Open(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "<<<<<<<") || line == "=======" || strings.HasPrefix(line, ">>>>>>>") {
			return true, nil
		}
	}
	return false, sc.Err()
}
