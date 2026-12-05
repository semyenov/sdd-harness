package ctxclient

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
)

// FinishChangeOptions задает параметры единой финализации изменения OpenSpec.
type FinishChangeOptions struct {
	WorktreeDir string
	ChangeName  string
	Merge       bool
	Cleanup     bool
	NoSync      bool
}

// FinishChangeResult суммирует выполненные этапы финализации изменения.
type FinishChangeResult struct {
	ArchiveDir     string `json:"archive_dir,omitempty"`
	AlreadyArchive bool   `json:"already_archived"`
	BindingCleared bool   `json:"binding_cleared"`
	Merged         bool   `json:"merged"`
	MergedInto     string `json:"merged_into,omitempty"`
	Branch         string `json:"branch,omitempty"`
	SyncTriggered  bool   `json:"sync_triggered"`
	SyncError      string `json:"sync_error,omitempty"`
	CleanedUp      bool   `json:"cleaned_up"`
}

// FinishChange выполняет единый сценарий финализации изменения OpenSpec:
// проверяет отсутствие неразрешенного LOCAL SPEC CHANGED, архивирует и валидирует OpenSpec
// (если изменение еще не заархивировано), а при Merge=true безопасно сливает чистую ветку
// в чистый основной worktree, запускает синхронизацию control-plane и обновление .context/,
// и при Cleanup=true удаляет чистый связанный worktree и слитую ветку.
func FinishChange(ctx context.Context, client *Client, opts FinishChangeOptions) (*FinishChangeResult, error) {
	dir := strings.TrimSpace(opts.WorktreeDir)
	if dir == "" {
		dir = "."
	}
	absDir := canonicalPath(dir)
	change := strings.TrimSpace(opts.ChangeName)
	if change == "" {
		return nil, errors.New("change name is required")
	}

	res := &FinishChangeResult{}
	activeDir := filepath.Join(absDir, "openspec", "changes", change)
	_, statErr := os.Stat(activeDir)
	if statErr == nil {
		// Fail-closed: не архивировать при неразрешенном локальном расхождении спецификации.
		if sess, err := LoadSessionBinding(absDir); err == nil && sess != nil &&
			sess.Phase == contracts.PhaseImplement && sess.SpecID == "" &&
			sess.SpecSlug == change && sess.SpecSHA256 != "" {
			if _, liveSHA, ok := openspec.ChangeSpecBundle(absDir, change); ok && !strings.EqualFold(liveSHA, sess.SpecSHA256) {
				return nil, fmt.Errorf("обнаружено неразрешенное изменение локальной спецификации %q (LOCAL SPEC CHANGED); сначала проверьте и переприкрепите через `ctx agent spec repin %s --dir %s`", change, change, absDir)
			}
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

		if issues := openspec.ValidateAllActive(absDir); len(issues) > 0 {
			return nil, fmt.Errorf("проверка OpenSpec после архивации завершилась с ошибками (%d): %s", len(issues), issues[0].String())
		}
	} else if os.IsNotExist(statErr) && isArchivedLocalOpenSpec(absDir, change) {
		res.AlreadyArchive = true
	} else {
		return nil, fmt.Errorf("изменение OpenSpec %q не найдено в %s", change, absDir)
	}

	if !opts.Merge {
		return res, nil
	}

	branch, err := GitCurrentBranch(ctx, absDir)
	if err != nil || branch == "" || branch == "HEAD" || branch == "DETACHED" {
		return nil, fmt.Errorf("невозможно слить detached HEAD в %s", absDir)
	}
	res.Branch = branch

	// Перед слиянием проверяем чистоту рабочего дерева фичи (игнорируя служебные untracked .context/ и .worktrees/).
	if dirty, err := GitStatus(ctx, absDir); err != nil {
		return nil, err
	} else if realDirty := filterUntrackedHarnessDirs(dirty); len(realDirty) > 0 {
		return nil, fmt.Errorf("в worktree %s есть незакоммиченные файлы (%d); зафиксируйте изменения точным `git add`/`git commit` и повторите `ctx agent finish %s --dir %s --merge`", absDir, len(realDirty), change, absDir)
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
	mainBranch, err := GitCurrentBranch(ctx, mainRoot)
	if err != nil || (mainBranch != "main" && mainBranch != "master") {
		return nil, fmt.Errorf("основной worktree %s находится на ветке %q (ожидалась main или master)", mainRoot, mainBranch)
	}
	if dirtyMain, err := GitStatus(ctx, mainRoot); err != nil {
		return nil, err
	} else if realDirtyMain := filterUntrackedHarnessDirs(dirtyMain); len(realDirtyMain) > 0 {
		return nil, fmt.Errorf("основной worktree %s содержит незакоммиченные изменения (%d); очистите его перед слиянием", mainRoot, len(realDirtyMain))
	}

	if _, stderr, err := runGit(ctx, mainRoot, "merge", "--no-edit", branch); err != nil {
		return nil, fmt.Errorf("git merge %s в %s: %w\n%s", branch, mainBranch, err, strings.TrimSpace(stderr))
	}
	res.Merged = true
	res.MergedInto = mainBranch

	if !opts.NoSync && client != nil && strings.TrimSpace(client.BaseURL) != "" {
		syncCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, syncErr := client.SyncSources(syncCtx, SyncSourcesRequest{})
		cancel()
		if syncErr != nil {
			res.SyncError = syncErr.Error()
		} else {
			res.SyncTriggered = true
			ctxSync, cancelCtx := context.WithTimeout(ctx, 6*time.Second)
			_, _ = SyncWorktreeContext(ctxSync, client, mainRoot, "")
			cancelCtx()
		}
	}

	if opts.Cleanup {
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
		_, _, _ = runGit(ctx, mainRoot, "branch", "-d", branch)
		res.CleanedUp = true
	}
	return res, nil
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
			p := filepath.ToSlash(strings.TrimSpace(f.Path))
			if strings.HasPrefix(p, ".ctx/") || strings.HasPrefix(p, ".context/") || strings.HasPrefix(p, ".pi-go/") ||
				strings.HasPrefix(p, ".codex/") || p == ".agents/hooks.json" || p == ".agents/mcp_config.json" {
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

func filterUntrackedHarnessDirs(items []GitFileStatus) []GitFileStatus {
	out := make([]GitFileStatus, 0, len(items))
	for _, it := range items {
		p := filepath.ToSlash(strings.TrimSpace(it.Path))
		if it.Untracked && (p == ".ctx" || strings.HasPrefix(p, ".ctx/") || p == ".context" || strings.HasPrefix(p, ".context/") || p == ".worktrees" || strings.HasPrefix(p, ".worktrees/")) {
			continue
		}
		out = append(out, it)
	}
	return out
}
