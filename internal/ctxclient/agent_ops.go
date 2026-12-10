package ctxclient

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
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

	if err := checkFinishArchitectureGate(ctx, absDir); err != nil {
		return nil, err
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
			res.CleanupWarning = "удаление worktree и ветки отложено из-за сбоя синхронизации; повторите `ctx agent finish` после восстановления CTX Hub"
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

func checkFinishArchitectureGate(ctx context.Context, absDir string) error {
	manifestPath := filepath.Join(absDir, openspec.ArchitectureManifestRelPath)
	if _, err := os.Stat(manifestPath); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	rep, err := openspec.CheckArchitecture(ctx, absDir)
	if err != nil {
		return fmt.Errorf("проверка C3-границ архитектуры (%s): %w", openspec.ArchitectureManifestRelPath, err)
	}
	if rep == nil || rep.C3Status == openspec.C3StatusMissing || rep.C3Status == openspec.C3StatusSkippedNonGo {
		return nil
	}
	if !rep.ManifestValid || rep.C3Status == openspec.C3StatusFailed || len(rep.Violations) > 0 {
		lines := make([]string, 0, len(rep.Violations))
		for _, v := range rep.Violations {
			if v.Component != "" && v.ForbiddenImport != "" {
				lines = append(lines, fmt.Sprintf("- [%s] %s -> %s: %s", v.Rule, v.Component, v.ForbiddenImport, v.Message))
			} else {
				lines = append(lines, fmt.Sprintf("- [%s] %s", v.Rule, v.Message))
			}
		}
		if len(lines) == 0 {
			return fmt.Errorf("проверка C3-границ архитектуры (%s) завершилась со статусом %s", openspec.ArchitectureManifestRelPath, rep.C3Status)
		}
		return fmt.Errorf("проверка C3-границ архитектуры (%s) выявила нарушения (%d):\n%s", openspec.ArchitectureManifestRelPath, len(rep.Violations), strings.Join(lines, "\n"))
	}
	return nil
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
		if resolved, rErr := ResolveBaseBranch(ctx, absDir, ""); rErr == nil && resolved != "" {
			if out, _, err := runGit(ctx, absDir, "merge-base", "HEAD", resolved); err == nil && strings.TrimSpace(out) != "" {
				base = strings.TrimSpace(out)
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
	ref, err := ResolveBaseBranch(ctx, wtPath, "")
	if err != nil || ref == "" {
		return 0
	}
	out, _, err := runGit(ctx, wtPath, "rev-list", "--count", "HEAD.."+ref)
	if err == nil {
		if n, parseErr := strconv.Atoi(strings.TrimSpace(out)); parseErr == nil {
			return n
		}
	}
	return 0
}
