package ctxclient

import (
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

type finishPreflightState struct {
	absDir             string
	change             string
	commitRequested    bool
	commitMsg          string
	explicitPaths      []string
	currentBranch      string
	sess               *harness.SessionBinding
	boundTaskID        string
	isActive           bool
	inGitRepo          bool
	preflightDirty     []GitFileStatus
	realPreflightDirty []GitFileStatus
	mergeTarget        *finishMergeTarget
	savedSnap          *ReviewSnapshot
}

func resolveFinishBoundTaskID(absDir, change string, sess *harness.SessionBinding) string {
	if sess != nil {
		if id := strings.TrimSpace(sess.TaskID); id != "" {
			return id
		}
	}
	if rawID, rErr := os.ReadFile(filepath.Join(absDir, "openspec", "changes", change, ".task-id")); rErr == nil {
		return strings.TrimSpace(string(rawID))
	}
	if matches, gErr := filepath.Glob(filepath.Join(absDir, "openspec", "changes", "archive", "*-"+change, ".task-id")); gErr == nil && len(matches) > 0 {
		sort.Strings(matches)
		if rawID, rErr := os.ReadFile(matches[len(matches)-1]); rErr == nil {
			return strings.TrimSpace(string(rawID))
		}
	}
	return ""
}

func prepareFinishPreflight(ctx context.Context, opts FinishChangeOptions) (*finishPreflightState, error) {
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
	boundTaskID := resolveFinishBoundTaskID(absDir, change, sess)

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

	return &finishPreflightState{
		absDir:             absDir,
		change:             change,
		commitRequested:    commitRequested,
		commitMsg:          commitMsg,
		explicitPaths:      explicitPaths,
		currentBranch:      currentBranch,
		sess:               sess,
		boundTaskID:        boundTaskID,
		isActive:           isActive,
		inGitRepo:          inGitRepo,
		preflightDirty:     preflightDirty,
		realPreflightDirty: realPreflightDirty,
		mergeTarget:        mergeTarget,
		savedSnap:          savedSnap,
	}, nil
}
