package ctxclient

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// FinishChangeOptions задает параметры единой финализации изменения OpenSpec.
type FinishChangeOptions struct {
	WorktreeDir   string
	ChangeName    string
	CommitMessage string
	CommitPaths   []string
	SnapshotSHA   string
	Merge         bool
	Cleanup       bool
	NoSync        bool
	NoLog         bool
}

// FinishChangeResult суммирует выполненные этапы финализации изменения.
type FinishChangeResult struct {
	ArchiveDir         string   `json:"archive_dir,omitempty"`
	AlreadyArchive     bool     `json:"already_archived"`
	BindingCleared     bool     `json:"binding_cleared"`
	SnapshotSHA        string   `json:"snapshot_sha,omitempty"`
	Committed          bool     `json:"committed"`
	CommitSHA          string   `json:"commit_sha,omitempty"`
	CommittedPaths     []string `json:"committed_paths,omitempty"`
	Merged             bool     `json:"merged"`
	AlreadyMerged      bool     `json:"already_merged,omitempty"`
	MergedInto         string   `json:"merged_into,omitempty"`
	Branch             string   `json:"branch,omitempty"`
	SyncTriggered      bool     `json:"sync_triggered"`
	SyncError          string   `json:"sync_error,omitempty"`
	LocalContextSynced bool     `json:"local_context_synced"`
	LocalSyncWarning   string   `json:"local_sync_warning,omitempty"`
	CleanedUp          bool     `json:"cleaned_up"`
	BranchDeleted      bool     `json:"branch_deleted"`
	CleanupWarning     string   `json:"cleanup_warning,omitempty"`
	CompletedStages    []string `json:"completed_stages,omitempty"`
}

// FinishChange выполняет единый сценарий финализации изменения OpenSpec:
// проверяет отсутствие неразрешенного LOCAL SPEC CHANGED (в фазах implement и review),
// посторонних записей в индексе Git и соответствие зафиксированному снимку ревью,
// архивирует и валидирует OpenSpec (если изменение еще не заархивировано),
// при CommitMessage безопасно индексирует строго проверенные пути и производные файлы архива
// и создает коммит в ветке фичи (с откатом индекса при сбое Git-хука),
// а при Merge=true безопасно проверяет конфликты и сливает чистую ветку в чистый основной worktree
// (либо распознает уже выполненное слияние),
// запускает синхронизацию control-plane и обновление .ctx/,
// и при Cleanup=true удаляет чистый связанный worktree и слитую ветку.
func FinishChange(ctx context.Context, client *Client, opts FinishChangeOptions) (*FinishChangeResult, error) {
	dir := strings.TrimSpace(opts.WorktreeDir)
	if dir == "" {
		dir = "."
	}
	absDir := canonicalPath(dir)
	change := strings.TrimSpace(opts.ChangeName)
	if err := validateFinishChangeName(change); err != nil {
		return nil, err
	}

	commitRequested := opts.CommitMessage != "" || len(opts.CommitPaths) > 0
	commitMsg := strings.TrimSpace(opts.CommitMessage)
	snapshotArg := strings.TrimSpace(opts.SnapshotSHA)
	if opts.SnapshotSHA != "" && snapshotArg == "" {
		return nil, errors.New("флаг --snapshot не должен быть пустым")
	}
	if len(opts.CommitPaths) > 0 && commitMsg == "" {
		return nil, errors.New("флаг --path требует непустого сообщения коммита --commit")
	}
	if opts.CommitMessage != "" && commitMsg == "" {
		return nil, errors.New("сообщение коммита --commit не должно быть пустым")
	}

	var explicitPaths []string
	var currentBranch string
	if commitRequested {
		branch, err := GitCurrentBranch(ctx, absDir)
		if err != nil || branch == "" || branch == "HEAD" || branch == "DETACHED" {
			return nil, fmt.Errorf("невозможно создать коммит в detached HEAD в %s", absDir)
		}
		currentBranch = branch
		validated, err := validateFinishCommitPaths(absDir, opts.CommitPaths)
		if err != nil {
			return nil, err
		}
		explicitPaths = validated
	}

	sess, sessErr := LoadSessionBinding(absDir)
	if sessErr != nil && !os.IsNotExist(sessErr) {
		return nil, fmt.Errorf("не удалось прочитать привязку сессии worktree %s: %w", absDir, sessErr)
	}

	var boundTaskID string
	if sess != nil {
		boundTaskID = strings.TrimSpace(sess.TaskID)
	}
	if boundTaskID == "" {
		if rawID, rErr := os.ReadFile(filepath.Join(absDir, "openspec", "changes", change, ".task-id")); rErr == nil {
			boundTaskID = strings.TrimSpace(string(rawID))
		} else if matches, gErr := filepath.Glob(filepath.Join(absDir, "openspec", "changes", "archive", "*-"+change, ".task-id")); gErr == nil && len(matches) > 0 {
			sort.Strings(matches)
			if rawID, rErr := os.ReadFile(matches[len(matches)-1]); rErr == nil {
				boundTaskID = strings.TrimSpace(string(rawID))
			}
		}
	}

	activeDir := filepath.Join(absDir, "openspec", "changes", change)
	_, statErr := os.Stat(activeDir)
	isActive := statErr == nil
	if isActive {
		if sess != nil {
			if commitRequested && sess.Phase == contracts.PhaseSpec {
				return nil, fmt.Errorf("нельзя коммитить через finish из фазы spec для незаархивированного изменения %q; утвердите спецификацию и переключите worktree в фазу implement или review", change)
			}
			// Fail-closed: не архивировать при неразрешенном локальном расхождении спецификации.
			if (sess.Phase == contracts.PhaseImplement || sess.Phase == contracts.PhaseReview) &&
				sess.SpecSlug == change && sess.SpecSHA256 != "" {
				if _, liveSHA, ok := openspec.ChangeSpecBundle(absDir, change); ok && !strings.EqualFold(liveSHA, sess.SpecSHA256) {
					return nil, fmt.Errorf("обнаружено неразрешенное изменение локальной спецификации %q (LOCAL SPEC CHANGED); сначала проверьте и переприкрепите через `ctx agent spec repin %s --dir %s`", change, change, absDir)
				}
			}
		}
	} else if !(os.IsNotExist(statErr) && isArchivedLocalOpenSpec(absDir, change)) {
		return nil, fmt.Errorf("изменение OpenSpec %q не найдено в %s", change, absDir)
	}

	strictGit := commitRequested || opts.Merge || snapshotArg != ""
	preflightDirty, gitStatusErr := GitStatus(ctx, absDir)
	inGitRepo := gitStatusErr == nil
	if gitStatusErr != nil && strictGit {
		return nil, gitStatusErr
	}
	realPreflightDirty := filterUntrackedHarnessDirs(preflightDirty)

	var mergeTarget *finishMergeTarget
	if opts.Merge {
		var err error
		mergeTarget, err = preflightFinishMergeTarget(ctx, absDir, currentBranch)
		if err != nil {
			return nil, err
		}
		currentBranch = mergeTarget.branch
		if !commitRequested && (isActive || len(realPreflightDirty) > 0) {
			dirtyCount := len(realPreflightDirty)
			if isActive && dirtyCount == 0 {
				dirtyCount = 1
			}
			return nil, fmt.Errorf("в worktree %s есть незакоммиченные файлы (%d); зафиксируйте их через `ctx agent finish %s --dir %s --commit \"<сообщение>\" --merge`", absDir, dirtyCount, change, absDir)
		}
	}

	var savedSnap *ReviewSnapshot
	if inGitRepo || strictGit {
		snap, snapErr := LoadReviewSnapshot(absDir)
		if snapErr != nil && !os.IsNotExist(snapErr) {
			return nil, snapErr
		}
		savedSnap = snap
		if err := MatchSnapshotSHA(savedSnap, snapshotArg); err != nil {
			return nil, err
		}
	}

	if !isActive && (commitRequested || opts.Merge) {
		if err := validateArchivedFinishCommitAllowed(ctx, absDir, change, sess, preflightDirty, currentBranch); err != nil {
			return nil, err
		}
	}

	if inGitRepo {
		if strictGit {
			if err := checkForbiddenGitEntries(absDir, preflightDirty, explicitPaths); err != nil {
				return nil, err
			}
		} else {
			for _, entry := range preflightDirty {
				if isUnmergedGitCode(entry.Code) {
					return nil, fmt.Errorf("в worktree обнаружен неразрешенный конфликт слияния (%s) для %q; разрешите конфликты перед финализацией", entry.Code, entry.Path)
				}
			}
		}
		if err := checkForeignStagedEntries(preflightDirty, savedSnap, explicitPaths); err != nil {
			return nil, err
		}
		if !isActive && commitRequested && len(realPreflightDirty) > 0 && savedSnap == nil {
			return nil, fmt.Errorf("для коммита уже архивированного изменения %q требуется проверенный снимок ревью; выполните `ctx agent diff --dir %s` и повторите `ctx agent finish`", change, absDir)
		}
		if savedSnap != nil {
			if err := VerifyReviewSnapshot(ctx, absDir, savedSnap); err != nil {
				return nil, err
			}
		}
	}

	if commitRequested {
		if err := preflightFinishCommit(absDir, preflightDirty, explicitPaths, isActive, opts.Merge); err != nil {
			return nil, err
		}
	}

	res := &FinishChangeResult{Branch: currentBranch}
	if savedSnap != nil {
		res.SnapshotSHA = savedSnap.SnapshotSHA256
	}

	var allowedCommitPaths map[string]struct{}
	var verifiedEntries map[string]ReviewSnapshotEntry
	if savedSnap != nil {
		allowedCommitPaths = make(map[string]struct{}, len(savedSnap.Entries))
		verifiedEntries = make(map[string]ReviewSnapshotEntry, len(savedSnap.Entries))
		for _, e := range savedSnap.Entries {
			allowedCommitPaths[e.Path] = struct{}{}
			verifiedEntries[e.Path] = e
		}
	}

	if isActive {
		var preSpecHashes map[string]string
		if allowedCommitPaths != nil {
			preSpecHashes = snapshotOpenSpecSpecsHashes(absDir)
		}
		// Если будет слияние в main, синхронизируем control-plane после слияния, а не до него.
		archRes, err := ArchiveChange(ctx, client, ArchiveChangeOptions{
			WorktreeDir: absDir,
			ChangeName:  change,
			NoSync:      opts.Merge || opts.NoSync,
		})
		if err != nil {
			return nil, err
		}
		res.ArchiveDir = archRes.ArchiveDir
		res.BindingCleared = archRes.BindingCleared
		res.SyncTriggered = archRes.SyncTriggered
		res.SyncError = archRes.SyncError
		res.CompletedStages = append(res.CompletedStages, "archive")
		if res.SyncTriggered {
			res.CompletedStages = append(res.CompletedStages, "sync_control_plane")
		}

		if issues := openspec.ValidateAllActive(absDir); len(issues) > 0 {
			ClearReviewSnapshot(absDir)
			return res, fmt.Errorf("проверка OpenSpec после архивации завершилась с ошибками (%d): %s", len(issues), issues[0].String())
		}

		// Если файлы openspec/changes/<change>/ были предварительно добавлены/изменены/переименованы в индексе,
		// перенос каталога в archive превращает их в AD/MD/RD/CD. Снимаем их из индекса до снимка и коммита.
		var postDirty []GitFileStatus
		if inGitRepo {
			var statusErr error
			postDirty, statusErr = GitStatus(ctx, absDir)
			if statusErr != nil {
				return res, statusErr
			}
			if err := clearArchivedStagedAddDeletes(ctx, absDir, change, postDirty); err != nil {
				return res, err
			}
			postDirty, statusErr = GitStatus(ctx, absDir)
			if statusErr != nil {
				return res, statusErr
			}
		}

		if allowedCommitPaths != nil {
			archiveDerived := collectArchiveDerivedPaths(absDir, change, archRes.ArchiveDir, preSpecHashes, postDirty)
			for _, p := range archiveDerived {
				allowedCommitPaths[p] = struct{}{}
				delete(verifiedEntries, p)
			}
			activePrefix := "openspec/changes/" + change + "/"
			for p := range verifiedEntries {
				if strings.HasPrefix(p, activePrefix) {
					delete(verifiedEntries, p)
				}
			}
			// Повторная проверка неизменности непроизводных файлов до сохранения пост-архивного снимка (защита от TOCTOU).
			if err := verifyNonArchiveEntriesUnchanged(ctx, absDir, savedSnap, verifiedEntries); err != nil {
				ClearReviewSnapshot(absDir)
				return res, err
			}
		}

		// Пост-архивный снимок сохраняем строго при наличии исходного проверенного снимка и запрошенного коммита,
		// чтобы повтор после сбоя Git-хука принимал как новый, так и исходный --snapshot.
		// При архивации без коммита или без исходного снимка не синтезируем непроверенный снимок.
		if commitRequested && savedSnap != nil {
			parentSHA := savedSnap.SnapshotSHA256
			if savedSnap.ParentSnapshotSHA256 != "" {
				parentSHA = savedSnap.ParentSnapshotSHA256
			}
			postSnap, snapErr := buildPostArchiveSnapshot(ctx, absDir, allowedCommitPaths, parentSHA)
			if snapErr != nil {
				ClearReviewSnapshot(absDir)
				return res, fmt.Errorf("обновление снимка ревью после архивации: %w", snapErr)
			}
			if saveErr := SaveReviewSnapshot(absDir, postSnap); saveErr != nil {
				ClearReviewSnapshot(absDir)
				return res, fmt.Errorf("сохранение снимка ревью после архивации: %w", saveErr)
			}
			res.SnapshotSHA = postSnap.SnapshotSHA256
		} else {
			ClearReviewSnapshot(absDir)
		}
	} else {
		res.AlreadyArchive = true
	}

	if commitRequested {
		committed, sha, paths, err := commitFinishChanges(ctx, absDir, commitMsg, explicitPaths, allowedCommitPaths, savedSnap, verifiedEntries, opts.Merge)
		if err != nil {
			return res, err
		}
		res.Committed = committed
		res.CommitSHA = sha
		res.CommittedPaths = paths
		if committed {
			ClearReviewSnapshot(absDir)
			res.CompletedStages = append(res.CompletedStages, "commit")
		}
	}

	if !opts.Merge {
		if (res.Committed || res.ArchiveDir != "") && boundTaskID != "" && client != nil && strings.TrimSpace(client.BaseURL) != "" {
			taskCtx, taskCancel := context.WithTimeout(ctx, 3*time.Second)
			if tErr := client.SyncTaskStage(taskCtx, boundTaskID, contracts.PhaseReview, contracts.TaskStatusInReview, "", ""); tErr != nil {
				res.LocalSyncWarning = fmt.Sprintf("не удалось обновить статус задачи %s (in_review): %v", boundTaskID, tErr)
			}
			taskCancel()
			emitFinishStatusNoteBestEffort(ctx, client, absDir, boundTaskID, change, res, opts.NoLog)
		}
		return res, nil
	}

	branch := mergeTarget.branch
	mainRoot := mergeTarget.mainRoot
	mainBranch := mergeTarget.mainBranch
	res.Branch = branch

	// Перед слиянием проверяем чистоту рабочего дерева фичи (игнорируя служебные untracked артефакты harness).
	if dirty, err := GitStatus(ctx, absDir); err != nil {
		return res, err
	} else if realDirty := filterUntrackedHarnessDirs(dirty); len(realDirty) > 0 {
		return res, fmt.Errorf("в worktree %s есть незакоммиченные файлы (%d); зафиксируйте их через `ctx agent finish %s --dir %s --commit \"<сообщение>\" --merge`", absDir, len(realDirty), change, absDir)
	}

	// Сериализуем критическую секцию слияния между всеми worktree репозитория через <git-common-dir>/sdd-merge.lock.
	mergedNow := false
	if err := func() error {
		mergeLock, lockErr := AcquireRepoMergeLock(ctx, mainRoot, branch, DefaultMergeLockTimeout)
		if lockErr != nil {
			return lockErr
		}
		defer func() { _ = mergeLock.Release() }()

		if isGitAncestor(ctx, mainRoot, branch, mainBranch) {
			res.Merged = true
			res.AlreadyMerged = true
			res.MergedInto = mainBranch
			res.CompletedStages = append(res.CompletedStages, "merge")
			return nil
		}

		// Повторная проверка ветки и чистоты основного worktree непосредственно перед merge.
		if curMainBranch, err := GitCurrentBranch(ctx, mainRoot); err != nil || curMainBranch != mainBranch {
			return fmt.Errorf("ветка основного worktree %s изменилась перед слиянием (ожидалась %q, текущая %q)", mainRoot, mainBranch, curMainBranch)
		}
		if dirtyMain, err := GitStatus(ctx, mainRoot); err != nil {
			return err
		} else if realDirtyMain := filterUntrackedHarnessDirs(dirtyMain); len(realDirtyMain) > 0 {
			return fmt.Errorf("основной worktree %s содержит незакоммиченные изменения (%d); очистите его перед слиянием", mainRoot, len(realDirtyMain))
		}

		// Read-only предпроверка конфликтов слияния до изменения основного worktree.
		mtRes, mtErr := GitMergeTreeCheckRefs(ctx, mainRoot, mainBranch, branch)
		if mtErr != nil {
			return fmt.Errorf("предпроверка слияния %s в %s: %w", branch, mainBranch, mtErr)
		}
		if !mtRes.Clean {
			resolvedSpecs, semanticErr := tryResolveSemanticSpecMergeForRefs(ctx, mainRoot, mainBranch, branch, mtRes.ConflictFiles)
			if semanticErr != nil {
				return fmt.Errorf("конфликт слияния ветки %s в %s (основной worktree %s оставлен чистым, ветка и коммит сохранены): %w; для разрешения в ветке фичи выполните `ctx agent merge-sync --dir %s`", branch, mainBranch, mainRoot, semanticErr, absDir)
			}
			if len(resolvedSpecs) > 0 {
				if err := applySemanticSpecMergeInMain(ctx, mainRoot, mainBranch, branch, resolvedSpecs); err != nil {
					return err
				}
				res.Merged = true
				res.MergedInto = mainBranch
				res.CompletedStages = append(res.CompletedStages, "merge")
				mergedNow = true
				return nil
			}
			return fmt.Errorf("конфликт слияния ветки %s в %s (основной worktree %s оставлен чистым, ветка и коммит сохранены); для безопасного разрешения выполните `ctx agent merge-sync --dir %s`:\n%s", branch, mainBranch, mainRoot, absDir, mtRes.Output)
		}

		if stdout, stderr, err := runGit(ctx, mainRoot, "merge", "--no-edit", branch); err != nil {
			if _, _, mhErr := runGit(ctx, mainRoot, "rev-parse", "--verify", "--quiet", "MERGE_HEAD"); mhErr == nil {
				_, _, _ = runGit(ctx, mainRoot, "merge", "--abort")
			}
			return fmt.Errorf("git merge %s в %s: %w\n%s", branch, mainBranch, err, combineGitOutput(stdout, stderr))
		}
		res.Merged = true
		res.MergedInto = mainBranch
		res.CompletedStages = append(res.CompletedStages, "merge")
		mergedNow = true
		return nil
	}(); err != nil {
		return res, err
	}
	if mergedNow {
		notifySiblingsMainAdvanced(ctx, client, mainRoot, absDir, mainBranch, branch)
	}

	if boundTaskID != "" && client != nil && strings.TrimSpace(client.BaseURL) != "" {
		taskCtx, taskCancel := context.WithTimeout(ctx, 4*time.Second)
		if tErr := client.SyncTaskStage(taskCtx, boundTaskID, contracts.PhaseReview, contracts.TaskStatusDone, "", ""); tErr != nil {
			if opts.NoSync {
				res.LocalSyncWarning = fmt.Sprintf("не удалось закрыть задачу %s (done): %v", boundTaskID, tErr)
			} else {
				res.SyncError = fmt.Sprintf("не удалось закрыть задачу %s (done): %v", boundTaskID, tErr)
			}
		}
		taskCancel()
		emitFinishStatusNoteBestEffort(ctx, client, absDir, boundTaskID, change, res, opts.NoLog)
	}

	if !opts.NoSync && client != nil && strings.TrimSpace(client.BaseURL) != "" {
		syncCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, syncErr := client.SyncSources(syncCtx, SyncSourcesRequest{})
		cancel()
		if syncErr != nil {
			if res.SyncError == "" {
				res.SyncError = syncErr.Error()
			} else {
				res.SyncError += "; " + syncErr.Error()
			}
		} else {
			res.SyncTriggered = true
			res.CompletedStages = append(res.CompletedStages, "sync_control_plane")
			ctxSync, cancelCtx := context.WithTimeout(ctx, 6*time.Second)
			_, localErr := SyncWorktreeContextStrict(ctxSync, client, mainRoot, "")
			cancelCtx()
			if localErr != nil {
				res.LocalSyncWarning = localErr.Error()
			} else {
				res.LocalContextSynced = true
				res.CompletedStages = append(res.CompletedStages, "sync_local_context")
			}
		}
	}

	if opts.Cleanup {
		if !opts.NoSync && (res.SyncError != "" || res.LocalSyncWarning != "") {
			res.CleanupWarning = "удаление worktree и ветки отложено из-за сбоя синхронизации; повторите `ctx agent finish` после восстановления control-plane"
			return res, nil
		}
		dirtyNow, err := GitStatus(ctx, absDir)
		if err != nil {
			return res, fmt.Errorf("проверка чистоты worktree %s перед удалением: %w", absDir, err)
		}
		if realDirtyNow := filterUntrackedHarnessDirs(dirtyNow); len(realDirtyNow) > 0 {
			return res, fmt.Errorf("удаление worktree %s отменено: обнаружены незакоммиченные файлы (%d)", absDir, len(realDirtyNow))
		}
		onlyHarnessArtifacts := len(dirtyNow) > 0
		if err := RemoveWorktree(ctx, mainRoot, absDir, onlyHarnessArtifacts); err != nil {
			return res, fmt.Errorf("удаление worktree %s после слияния: %w", absDir, err)
		}
		res.CleanedUp = true
		res.CompletedStages = append(res.CompletedStages, "remove_worktree")
		if _, stderr, branchErr := runGit(ctx, mainRoot, "branch", "-d", branch); branchErr != nil {
			msg := strings.TrimSpace(stderr)
			if msg == "" {
				msg = branchErr.Error()
			}
			res.CleanupWarning = fmt.Sprintf("ветка %s не удалена: %s", branch, msg)
		} else {
			res.BranchDeleted = true
			res.CompletedStages = append(res.CompletedStages, "delete_branch")
		}
	}
	return res, nil
}

func emitFinishStatusNoteBestEffort(ctx context.Context, client *Client, worktreeDir, taskID, change string, res *FinishChangeResult, noLog bool) {
	if noLog || res == nil || strings.TrimSpace(taskID) == "" || client == nil {
		return
	}
	archived := res.ArchiveDir != "" || res.AlreadyArchive
	commitRef := "none"
	if res.Committed && strings.TrimSpace(res.CommitSHA) != "" {
		commitRef = shortHexPrefix(res.CommitSHA)
	}
	body := fmt.Sprintf("Финализация %s: archived=%v, committed=%s, merged=%v.", change, archived, commitRef, res.Merged)
	eventKey := NewLifecycleEventKey("finish", taskID)
	EmitLifecycleStatusNoteBestEffort(ctx, client, worktreeDir, taskID, eventKey, body)
}

// CleanReviewDiff формирует чистый read-only diff для адверсариального ревью,
// исключая служебные каталоги агента (.context, .pi-go, .codex, .agents/hooks.json, .agents/mcp_config.json).
func CleanReviewDiff(ctx context.Context, worktreeDir, baseRef string) (string, error) {
	dir := strings.TrimSpace(worktreeDir)
	if dir == "" {
		dir = "."
	}
	absDir := canonicalPath(dir)
	base := strings.TrimSpace(baseRef)
	if base == "" {
		for _, candidate := range []string{"main", "master"} {
			if out, _, err := runGit(ctx, absDir, "merge-base", "HEAD", candidate); err == nil && strings.TrimSpace(out) != "" {
				base = strings.TrimSpace(out)
				break
			}
		}
		if base == "" {
			base = "HEAD"
		}
	}

	args := []string{
		"diff", base, "--", ".",
		":(exclude).ctx",
		":(exclude).context",
		":(exclude).worktrees",
		":(exclude).pi-go",
		":(exclude).codex",
		":(exclude).agents/hooks.json",
		":(exclude).agents/mcp_config.json",
	}
	diffOut, stderr, err := runGit(ctx, absDir, args...)
	if err != nil {
		return "", fmt.Errorf("git diff %s: %w: %s", base, err, strings.TrimSpace(stderr))
	}

	// Дополнительно перечисляем неотслеживаемые файлы (без служебных каталогов), чтобы ревьюер видел новые файлы.
	var untracked []string
	if files, err := GitStatus(ctx, absDir); err == nil {
		for _, f := range files {
			if !strings.HasPrefix(f.Code, "?") {
				continue
			}
			p := strings.TrimPrefix(filepath.ToSlash(f.Path), "./")
			if p == "" || isHarnessArtifactPath(p) {
				continue
			}
			untracked = append(untracked, p)
		}
	}

	var b strings.Builder
	if strings.TrimSpace(diffOut) != "" {
		b.WriteString(strings.TrimRight(diffOut, "\n"))
		b.WriteByte('\n')
	}
	if len(untracked) > 0 {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("# Untracked files:\n")
		for _, p := range untracked {
			b.WriteString("- " + p + "\n")
		}
	}
	// Фиксируем снимок ревью в `.ctx/review-snapshot.json` при наличии diff (ошибки записи в read-only каталоге не ломают diff).
	if b.Len() > 0 {
		if snap, snapErr := RecordReviewSnapshot(ctx, absDir); snapErr == nil && snap != nil {
			b.WriteString("\n# Review snapshot: " + shortHexPrefix(snap.SnapshotSHA256) + "\n")
		}
	}
	return b.String(), nil
}

// MarkTaskDone отмечает задачу с 1-based номером taskNum в tasks.md активного изменения OpenSpec как выполненную (`- [x]`).
func MarkTaskDone(worktreeDir, changeName string, taskNum int) (string, []TaskItem, error) {
	if taskNum <= 0 {
		return "", nil, fmt.Errorf("номер задачи должен быть >= 1 (передано %d)", taskNum)
	}
	absDir := canonicalPath(worktreeDir)
	ch, err := resolveTaskChange(absDir, changeName)
	if err != nil {
		return "", nil, err
	}
	tasksPath := filepath.Join(ch.Dir, "tasks.md")
	items, err := ParseTasksFile(tasksPath)
	if err != nil {
		return "", nil, err
	}
	idx := taskNum - 1
	if idx < 0 || idx >= len(items) {
		return "", nil, fmt.Errorf("задача #%d вне диапазона (всего задач: %d)", taskNum, len(items))
	}
	if items[idx].Checked {
		return ch.Name, items, nil
	}
	updated, err := ToggleTaskFile(tasksPath, idx)
	if err != nil {
		return "", nil, err
	}
	return ch.Name, updated, nil
}

// ResolveActiveChangeName возвращает явное имя изменения или автоматически определяет его
// по активному изменению OpenSpec либо по имени текущей ветки feat/<slug> (если уже архивировано).
func ResolveActiveChangeName(worktreeDir, explicitName string) (string, error) {
	if name := strings.TrimSpace(explicitName); name != "" {
		return name, nil
	}
	absDir := canonicalPath(worktreeDir)
	if ch, err := resolveTaskChange(absDir, ""); err == nil && ch != nil {
		return ch.Name, nil
	}
	if branch, err := GitCurrentBranch(context.Background(), absDir); err == nil {
		for _, prefix := range []string{"feat/", "fix/", "chore/"} {
			if strings.HasPrefix(branch, prefix) {
				slug := strings.TrimPrefix(branch, prefix)
				if slug != "" && isArchivedLocalOpenSpec(absDir, slug) {
					return slug, nil
				}
			}
		}
	}
	return "", errors.New("не удалось определить изменение OpenSpec автоматически; укажите имя изменения: ctx done <slug>")
}

// ListChangeTasks возвращает имя активного изменения и разобранный список задач из его tasks.md.
func ListChangeTasks(worktreeDir, changeName string) (string, []TaskItem, error) {
	absDir := canonicalPath(worktreeDir)
	ch, err := resolveTaskChange(absDir, changeName)
	if err != nil {
		return "", nil, err
	}
	items, err := ParseTasksFile(filepath.Join(ch.Dir, "tasks.md"))
	if err != nil {
		return "", nil, err
	}
	return ch.Name, items, nil
}

func resolveTaskChange(absDir, changeName string) (*OpenSpecChangeInfo, error) {
	changes, err := ListOpenSpecChanges(absDir)
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return nil, errors.New("в этом worktree нет активных изменений OpenSpec")
	}
	target := strings.TrimSpace(changeName)
	if target != "" {
		for i := range changes {
			if changes[i].Name == target {
				return &changes[i], nil
			}
		}
		return nil, fmt.Errorf("активное изменение OpenSpec %q не найдено", target)
	}
	sess, _ := LoadSessionBinding(absDir)
	branch, _ := GitCurrentBranch(context.Background(), absDir)
	active := ResolveActiveChange(absDir, branch, sess, changes)
	if active == nil {
		return nil, errors.New("не удалось определить активное изменение OpenSpec; укажите --change <slug>")
	}
	return active, nil
}

func countCommitsBehindMain(ctx context.Context, wtPath string) int {
	for _, ref := range []string{"main", "master"} {
		out, _, err := runGit(ctx, wtPath, "rev-list", "--count", "HEAD.."+ref)
		if err == nil {
			if n, parseErr := strconv.Atoi(strings.TrimSpace(out)); parseErr == nil {
				return n
			}
		}
	}
	return 0
}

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
		var bErr error
		mainBranch, bErr = GitCurrentBranch(ctx, mainRoot)
		if bErr != nil || (mainBranch != "main" && mainBranch != "master") {
			return fmt.Errorf("основной worktree %s находится на ветке %q (ожидалась main или master)", mainRoot, mainBranch)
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
	var baseRef, baseSHA string
	for _, ref := range []string{"main", "master"} {
		if out, _, err := runGit(ctx, absDir, "merge-base", "HEAD", ref); err == nil && strings.TrimSpace(out) != "" {
			baseRef = ref
			baseSHA = strings.TrimSpace(out)
			break
		}
	}
	if baseSHA == "" {
		return false
	}
	if baseSHA != headSHA {
		out, _, err := runGit(ctx, absDir, "diff", "--name-only", "-z", baseSHA+"..HEAD", "--", "openspec/changes/archive")
		if err != nil || out == "" {
			return false
		}
		for _, p := range strings.Split(out, "\x00") {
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
		for _, p := range strings.Split(out, "\x00") {
			if p != "" && matchesArchive(p) {
				return true
			}
		}
	}
	// 2. Если HEAD — merge-коммит разрешения конфликта (например git merge main), проверяем дельту HEAD^2..HEAD.
	if _, _, err := runGit(ctx, absDir, "rev-parse", "--verify", "--quiet", "HEAD^2"); err == nil {
		if out, _, diffErr := runGit(ctx, absDir, "diff", "--name-only", "-z", "HEAD^2..HEAD", "--", "openspec/changes/archive"); diffErr == nil && out != "" {
			for _, p := range strings.Split(out, "\x00") {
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
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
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
			for _, p := range strings.Split(diffOut, "\x00") {
				if p != "" && matchesArchive(p) {
					return true
				}
			}
		}
	}
	return false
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
	for _, seg := range strings.Split(p, "/") {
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
	for _, p := range strings.Split(out, "\x00") {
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
		return fmt.Errorf("git commit (ВНИМАНИЕ: откат индекса не удался: %v; правки рабочего дерева сохранены): %w: %s", rbErr, commitErr, combineGitOutput(stdout, stderr))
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
			return nil
		}
		rel, relErr := filepath.Rel(absDir, path)
		if relErr != nil {
			return nil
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
	for _, item := range strings.Split(out, "\x00") {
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
